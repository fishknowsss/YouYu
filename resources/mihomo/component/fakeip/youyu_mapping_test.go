package fakeip

import (
	"net/netip"
	"path/filepath"
	"testing"

	"github.com/metacubex/bbolt"
	"github.com/metacubex/mihomo/component/profile/cachefile"
)

func TestYouYuPersistentPairs(t *testing.T) {
	for _, prefix := range []string{"198.18.0.0/29", "fd00::/125"} {
		t.Run(prefix, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "cache.db")
			open := func() (*Pool, *bbolt.DB) {
				db, err := bbolt.Open(path, 0600, nil)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = db.Close() })
				p, err := New(Options{IPNet: netip.MustParsePrefix(prefix), Size: 16})
				if err != nil {
					t.Fatal(err)
				}
				p.store = newCachefileStore(&cachefile.CacheFile{DB: db}, p.ipnet)
				p.restoreState()
				return p, db
			}
			p, db := open()
			first := p.Lookup("first.example")
			second := p.Lookup("second.example")
			if first != p.first || second != first.Next() {
				t.Fatal("allocation")
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			if p.Lookup("no-write.example").IsValid() {
				t.Fatal("returned an uncommitted address")
			}
			p, _ = open()
			if p.Lookup("FIRST.example") != first || p.Lookup("third.example") != second.Next() {
				t.Fatal("cursor was not committed with mapping")
			}
			if p.Lookup("fourth.example") != first {
				t.Fatal("did not wrap")
			}
			if _, ok := p.store.GetByHost("first.example"); ok {
				t.Fatal("stale reverse mapping")
			}
			if got, ok := p.LookBack(first); !ok || got != "fourth.example" {
				t.Fatal("lost mapping")
			}
			if err := p.FlushFakeIP(); err != nil || p.Exist(first) || p.Lookup("next.example") != first {
				t.Fatal("flush did not reset pool", err)
			}
		})
	}
}
