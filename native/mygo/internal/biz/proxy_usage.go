package biz

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	bolt "github.com/metacubex/bbolt"
)

type proxyRecord struct {
	Owner, App, Domain, Node string
	Hour, Up, Down           int64
}
type proxyBatch struct {
	ID   string
	Rows []proxyRecord
	More bool
}

type proxyLedger struct {
	path   string
	mu     sync.Mutex
	db     *bolt.DB
	closed bool
}

var errUsageStorage = errors.New("无法读写代理流量记录，原文件已保留")

func (l *proxyLedger) open(write bool) (*bolt.DB, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil, errUsageStorage
	}
	if l.db != nil {
		return l.db, nil
	}
	st, err := os.Lstat(l.path)
	if os.IsNotExist(err) {
		if !write {
			return nil, nil
		}
	} else if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
		return nil, errUsageStorage
	}
	db, err := bolt.Open(l.path, 0600, &bolt.Options{Timeout: 100 * time.Millisecond})
	if err != nil {
		return nil, errUsageStorage
	}
	l.db = db
	return db, nil
}
func (l *proxyLedger) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	if l.db != nil {
		_ = l.db.Close()
	}
}

var big = binary.BigEndian

func usageKey(ids ...uint32) []byte {
	b := make([]byte, 4*len(ids))
	for i, x := range ids {
		big.PutUint32(b[4*i:], x)
	}
	return b
}
func counts(b []byte) (trafficDay, error) {
	if b == nil {
		return trafficDay{}, nil
	}
	if len(b) != 16 || big.Uint64(b) > math.MaxInt64 || big.Uint64(b[8:]) > math.MaxInt64 {
		return trafficDay{}, errUsageStorage
	}
	return trafficDay{Upload: int64(big.Uint64(b)), Download: int64(big.Uint64(b[8:]))}, nil
}
func increase(b *bolt.Bucket, key []byte, up, down int64) error {
	prior, err := counts(b.Get(key))
	if err != nil || up < 0 || down < 0 || up > math.MaxInt64-prior.Upload || down > math.MaxInt64-prior.Download {
		return errUsageStorage
	}
	raw := make([]byte, 16)
	big.PutUint64(raw, uint64(up+prior.Upload))
	big.PutUint64(raw[8:], uint64(down+prior.Download))
	return b.Put(key, raw)
}

func usageID(index, names *bolt.Bucket, name string) (uint32, error) {
	if b := index.Get([]byte(name)); len(b) == 4 {
		return big.Uint32(b), nil
	}
	num, err := names.NextSequence()
	if err != nil || num > math.MaxUint32 {
		return 0, errUsageStorage
	}
	key := usageKey(uint32(num))
	if err = index.Put([]byte(name), key); err != nil {
		return 0, err
	}
	return uint32(num), names.Put(key, []byte(name))
}

func usageDay(now time.Time) uint32 { return uint32((now.Unix()/3600 + 8) / 24) }

// A single commit covers both the detailed rows and their rollups. Names
// are interned once. No raw URL, process path or source address is stored.
func (l *proxyLedger) commit(batch *proxyBatch) error {
	if batch == nil {
		return nil
	}
	if !journalIDPattern.MatchString(batch.ID) || len(batch.Rows) > 1024 {
		return errUsageStorage
	}
	db, err := l.open(true)
	if err != nil {
		return err
	}
	return db.Update(func(tx *bolt.Tx) error {
		buckets := make(map[string]*bolt.Bucket)
		for _, n := range []string{"meta", "index", "names", "hours", "daily", "apps", "hosts"} {
			b, e := tx.CreateBucketIfNotExists([]byte(n))
			if e != nil {
				return e
			}
			buckets[n] = b
		}
		ack := []byte("ack")
		if string(buckets["meta"].Get(ack)) == batch.ID {
			return nil
		}
		for _, r := range batch.Rows {
			if r.Hour <= 0 || r.Hour > math.MaxUint32-8 || !profileIDPattern.MatchString(r.Owner) || len(r.App) > 256 || len(r.Domain) > 253 || len(r.Node) > 4096 || r.Node == "" {
				return errUsageStorage
			}
			if strings.TrimSpace(r.App) == "" {
				r.App = "未识别应用"
			}
			if r.Domain == "" {
				r.Domain = "未识别域名"
			}
			var ids [4]uint32
			for i, n := range []string{r.Owner, r.App, r.Domain, r.Node} {
				v, e := usageID(buckets["index"], buckets["names"], n)
				if e != nil {
					return e
				}
				ids[i] = v
			}
			owner, app, host, node := ids[0], ids[1], ids[2], ids[3]
			h := uint32(r.Hour) + 8
			day := h / 24
			for _, pair := range []struct {
				table string
				key   []byte
			}{
				{"hours", usageKey(h, owner, app, host, node)},
				{"hosts", usageKey(app, owner, host, node)},
				{"apps", usageKey(owner, app)},
				{"daily", usageKey(owner, day)}, {"daily", usageKey(0, day)},
				{"daily", usageKey(owner, 0)}, {"daily", usageKey(0, 0)},
			} {
				if e := increase(buckets[pair.table], pair.key, r.Up, r.Down); e != nil {
					return e
				}
			}
		}
		return buckets["meta"].Put(ack, []byte(batch.ID))
	})
}

func ownerID(tx *bolt.Tx, id string) (uint32, bool) {
	if id == "" {
		return 0, true
	}
	b := tx.Bucket([]byte("index"))
	if b == nil {
		return 0, false
	}
	raw := b.Get([]byte(id))
	if len(raw) != 4 {
		return 0, false
	}
	return big.Uint32(raw), true
}

func (l *proxyLedger) annotate(now time.Time, id string, total *PersistentTrafficStats, scope *PersistentTrafficStats) {
	if l == nil {
		return
	}
	db, err := l.open(false)
	if db == nil && id == "" && err == nil {
		return
	}
	total.Proxy = &ProxyTotals{}
	if scope != nil {
		scope.Proxy = &ProxyTotals{}
	}
	if err != nil || db == nil {
		return
	}
	_ = db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("daily"))
		if b == nil {
			return nil
		}
		today := usageDay(now)
		read := func(owner uint32, p *ProxyTotals) {
			t, _ := counts(b.Get(usageKey(owner, 0)))
			p.TotalUpload, p.TotalDownload = t.Upload, t.Download
			t, _ = counts(b.Get(usageKey(owner, today)))
			p.TodayUpload, p.TodayDownload = t.Upload, t.Download
			k, _ := b.Cursor().Seek(usageKey(owner, 1))
			if len(k) != 8 || big.Uint32(k) != owner || big.Uint32(k[4:]) >= today {
				return
			}
			p.AverageDays = min(7, int(today-big.Uint32(k[4:])))
			for i := 1; i <= p.AverageDays; i++ {
				d, _ := counts(b.Get(usageKey(owner, today-uint32(i))))
				p.AverageUpload += d.Upload
				p.AverageDownload += d.Download
			}
			p.AverageUpload /= int64(p.AverageDays)
			p.AverageDownload /= int64(p.AverageDays)
		}
		read(0, total.Proxy)
		if scope != nil && id != "" {
			if owner, ok := ownerID(tx, id); ok {
				read(owner, scope.Proxy)
			}
		}
		return nil
	})
}

func dateLabel(day uint32) string { return time.Unix(int64(day)*86400, 0).UTC().Format(time.DateOnly) }
func addPoint[K comparable](m map[K]trafficDay, k K, v trafficDay) {
	old := m[k]
	old.Upload += v.Upload
	old.Download += v.Download
	m[k] = old
}
func rankUsage(a, b UsagePoint) int {
	x, y := uint64(a.Upload)+uint64(a.Download), uint64(b.Upload)+uint64(b.Download)
	if x > y {
		return -1
	}
	if x < y {
		return 1
	}
	if a.Label == b.Label {
		return strings.Compare(a.Node, b.Node)
	}
	return strings.Compare(a.Label, b.Label)
}
func (l *proxyLedger) query(ctx context.Context, q UsageQuery, id string, now time.Time) (ProxyUsage, error) {
	result := ProxyUsage{Today: BeijingDateKey(now), SubscriptionID: id, Timeline: []UsagePoint{}, Apps: []UsagePoint{}, Destinations: []UsagePoint{}}
	db, err := l.open(false)
	if err != nil || db == nil {
		return result, err
	}
	err = db.View(func(tx *bolt.Tx) error {
		owner, ok := ownerID(tx, id)
		daily := tx.Bucket([]byte("daily"))
		if !ok || daily == nil {
			return nil
		}
		names := tx.Bucket([]byte("names"))
		label := func(key uint32) string { return string(names.Get(usageKey(key))) }
		k, _ := daily.Cursor().Seek(usageKey(owner, 1))
		if len(k) != 8 || big.Uint32(k) != owner {
			return nil
		}
		result.First = dateLabel(big.Uint32(k[4:]))
		today := usageDay(now)
		start, end := today-6, today
		single := false
		switch q.Period {
		case "all":
			start = big.Uint32(k[4:])
		case "month":
			start = today - 29
		case "week":
		default:
			d, e := time.Parse(time.DateOnly, q.Period)
			if e != nil || d.Year() < 1970 || d.Year() > 9999 {
				return errWindowArgs
			}
			start = uint32(d.Unix() / 86400)
			end = start
			single = q.Until == ""
			if !single {
				last, e := time.Parse(time.DateOnly, q.Until)
				if e != nil || last.Before(d) || last.Sub(d) > 366*24*time.Hour {
					return errWindowArgs
				}
				end = uint32(last.Unix() / 86400)
			}
		}
		points := map[uint32]trafficDay{}
		apps := map[uint32]trafficDay{}
		type target struct{ host, node uint32 }
		hosts := map[target]trafficDay{}
		if q.Period == "all" {
			dc := daily.Cursor()
			for k, v := dc.Seek(usageKey(owner, start)); len(k) == 8 && big.Uint32(k) == owner; k, v = dc.Next() {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				d, err := counts(v)
				if err != nil {
					return err
				}
				day := big.Uint32(k[4:])
				if day <= today {
					points[day] = d
				}
			}
			ac := tx.Bucket([]byte("apps")).Cursor()
			for k, v := ac.First(); k != nil; k, v = ac.Next() {
				if len(k) != 8 {
					return errUsageStorage
				}
				if owner != 0 && owner != big.Uint32(k) {
					continue
				}
				d, err := counts(v)
				if err != nil {
					return err
				}
				addPoint(apps, big.Uint32(k[4:]), d)
			}
		}
		readHours := func(app uint32) error {
			c := tx.Bucket([]byte("hours")).Cursor()
			for k, v := c.Seek(usageKey(start * 24)); k != nil; k, v = c.Next() {
				if len(k) != 20 {
					return errUsageStorage
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				h := big.Uint32(k)
				if h/24 > end {
					break
				}
				if owner != 0 && big.Uint32(k[4:]) != owner {
					continue
				}
				d, err := counts(v)
				if err != nil {
					return err
				}
				if app == 0 {
					if single {
						addPoint(points, h%24, d)
					} else {
						addPoint(points, h/24, d)
					}
				}
				if q.Hour != nil && int(h%24) != *q.Hour {
					continue
				}
				aid := big.Uint32(k[8:])
				if app == 0 {
					addPoint(apps, aid, d)
				} else if app == aid {
					addPoint(hosts, target{big.Uint32(k[12:]), big.Uint32(k[16:])}, d)
				}
			}
			return nil
		}
		if q.Period != "all" {
			if e := readHours(0); e != nil {
				return e
			}
		}
		if single {
			for i := uint32(0); i < 24; i++ {
				d := points[i]
				result.Timeline = append(result.Timeline, UsagePoint{Label: fmt.Sprintf("%02d", i), Upload: d.Upload, Download: d.Download})
			}
		} else {
			for i := start; i <= end; i++ {
				d := points[i]
				result.Timeline = append(result.Timeline, UsagePoint{Label: dateLabel(i), Upload: d.Upload, Download: d.Download})
			}
		}
		var selected uint32
		for aid, d := range apps {
			name := label(aid)
			if name == q.App {
				selected = aid
			}
			result.Apps = append(result.Apps, UsagePoint{Label: name, Upload: d.Upload, Download: d.Download})
		}
		slices.SortFunc(result.Apps, rankUsage)
		if len(result.Apps) == 0 {
			return nil
		}
		if selected == 0 {
			selected, _ = ownerID(tx, result.Apps[0].Label)
		}
		result.SelectedApp = label(selected)
		if q.Period == "all" {
			c := tx.Bucket([]byte("hosts")).Cursor()
			for k, v := c.Seek(usageKey(selected)); len(k) == 16 && big.Uint32(k) == selected; k, v = c.Next() {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if owner != 0 && big.Uint32(k[4:]) != owner {
					continue
				}
				d, err := counts(v)
				if err != nil {
					return err
				}
				addPoint(hosts, target{big.Uint32(k[8:]), big.Uint32(k[12:])}, d)
			}
		} else if e := readHours(selected); e != nil {
			return e
		}
		for key, d := range hosts {
			result.Destinations = append(result.Destinations, UsagePoint{Label: label(key.host), Node: label(key.node), Upload: d.Upload, Download: d.Download})
		}
		slices.SortFunc(result.Destinations, rankUsage)
		n := len(result.Destinations)
		result.DestinationCount = n
		result.Destinations = slices.Clone(result.Destinations[min(q.Offset, n):min(q.Offset+50, n)])
		return nil
	})
	return result, err
}
