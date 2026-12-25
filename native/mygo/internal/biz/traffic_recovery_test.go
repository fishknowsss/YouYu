package biz

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func localLedger(dir string) *TrafficStore {
	return &TrafficStore{filePath: filepath.Join(dir, "local-usage.json"), localOnly: true}
}

func readLedgerFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func damageLedger(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestLocalLedgerRecovery(t *testing.T) {
	for _, kind := range []string{"corrupt", "missing", "missing with delta", "corrupt with delta"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			s := localLedger(dir)
			if err := s.loadLocal(); err != nil {
				t.Fatal(err)
			}
			at := time.Date(2026, 12, 15, 23, 57, 0, 0, beijingZone)
			large := strings.HasSuffix(kind, "delta")
			if large {
				historicalTraffic(t, s, at)
			}
			if err := s.AddTraffic(20, 30, "current", 1000, at); err != nil {
				t.Fatal(err)
			}
			if err := s.AddTraffic(17, 19, "current", 500, at.Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
			wantUp, wantDown := s.cached.TotalUpload, s.cached.TotalDownload
			path := s.filePath
			original := readLedgerFile(t, path)
			backup := path + ".bak"
			if !bytes.Equal(original, readLedgerFile(t, backup)) {
				t.Fatal("not the current durable checkpoint")
			}
			broken := []byte("{truncated")
			missing := strings.HasPrefix(kind, "missing")
			if missing {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			} else {
				damageLedger(t, path, broken)
			}
			for i := range 2 {
				recovered := localLedger(dir)
				if err := recovered.loadLocal(); err != nil {
					t.Fatal("valid backup unusable", err)
				}
				f := recovered.cached
				if f.TotalUpload != wantUp || f.TotalDownload != wantDown || f.NodeUsage["current"].DurationMs != 1500 || f.NodeUsage["current"].Upload != 37 || f.PendingUpload != 0 {
					t.Fatalf("reopen %d lost or repeated bytes: %d/%d want %d/%d", i, f.TotalUpload, f.TotalDownload, wantUp, wantDown)
				}
				if !bytes.Equal(original, readLedgerFile(t, path)) {
					t.Fatal("recovery mutated the base underneath a delta")
				}
				if !missing {
					files, _ := filepath.Glob(path + ".damaged-*")
					if len(files) != 1 || !bytes.Equal(broken, readLedgerFile(t, files[0])) {
						t.Fatal("damaged original not retained")
					}
				}
				s = recovered
			}
			var consumed []byte
			if large {
				consumed = readLedgerFile(t, s.samplePath())
			}
			if err := s.Flush(); err != nil {
				t.Fatal(err)
			}
			if large {
				damageLedger(t, s.samplePath(), consumed)
			} // interruption between checkpoint and delta removal
			damageLedger(t, path, broken)
			s = localLedger(dir)
			if err := s.loadLocal(); err != nil || s.cached.TotalUpload != wantUp || s.cached.TotalDownload != wantDown || s.cached.NodeUsage["current"].DurationMs != 1500 {
				t.Fatal("merged delta charged twice on recovery", err)
			}
			if err := s.AddTraffic(3, 7, "next", 90, at.Add(4*time.Minute)); err != nil {
				t.Fatal(err)
			}
			if err := s.Flush(); err != nil {
				t.Fatal(err)
			}
			s = localLedger(dir)
			if err := s.loadLocal(); err != nil || s.cached.TotalUpload != wantUp+3 || s.cached.TotalDownload != wantDown+7 || s.cached.Daily["2026-12-16"].Upload != 3 {
				t.Fatal("recovered ledger cannot continue", err)
			}
		})
	}
}

func TestLocalLedgerCreatesIndependentBackups(t *testing.T) {
	dir := t.TempDir()
	s := localLedger(dir)
	if err := s.loadLocal(); err != nil || s.cached.TotalUpload != 0 {
		t.Fatal("first use", err)
	}
	for range 2 {
		if err := s.AddTraffic(1, 2, "a", 3, time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := s.Flush(); err != nil {
			t.Fatal(err)
		}
		backup := s.filePath + ".bak"
		a, err := os.Stat(s.filePath)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.Stat(backup)
		if err != nil {
			t.Fatal("no durable mirror", err)
		}
		if os.SameFile(a, b) || !bytes.Equal(readLedgerFile(t, s.filePath), readLedgerFile(t, backup)) {
			t.Fatal("incomplete or linked backup")
		}
	}
}

func TestLocalLedgerRejectsUnsafeRecovery(t *testing.T) {
	for _, kind := range []string{"wrong delta", "orphan delta", "unreadable backup", "future", "account", "missing totals", "damaged only", "imported missing", "lost both copies", "small base with orphan delta"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			s := localLedger(dir)
			path := s.filePath
			base := normalizeLedger(&trafficFile{TotalUpload: 101, TotalDownload: 203, SampleID: newUUID()})
			write := func(file string, v any) {
				t.Helper()
				if err := writeJSONAtomic(file, v); err != nil {
					t.Fatal(err)
				}
			}
			switch kind {
			case "wrong delta":
				write(path+".bak", base)
				damageLedger(t, path, []byte("{broken"))
				write(s.samplePath(), journalEntry{ID: newUUID(), Upload: 20, RecordedAt: time.Now()})
			case "orphan delta":
				write(s.samplePath(), journalEntry{ID: newUUID(), Upload: 20, RecordedAt: time.Now()})
			case "unreadable backup":
				damageLedger(t, path+".bak", []byte("{broken"))
			case "future":
				write(path+".bak", base)
				damageLedger(t, path, []byte(`{"version":5}`))
			case "account":
				base.DeviceSeed = "account-only"
				write(path+".bak", base)
			case "missing totals":
				damageLedger(t, path+".bak", []byte(`{"version":4}`))
			case "damaged only":
				damageLedger(t, path, []byte("{broken"))
			case "lost both copies":
				if err := s.loadLocal(); err != nil {
					t.Fatal(err)
				}
				if err := s.AddTraffic(11, 13, "a", 100, time.Now()); err != nil {
					t.Fatal(err)
				}
				if err := s.Flush(); err != nil {
					t.Fatal(err)
				}
				for _, name := range []string{path, path + ".bak"} {
					if err := os.Rename(name, name+".held"); err != nil {
						t.Fatal(err)
					}
				}
			case "small base with orphan delta":
				base.SampleID = ""
				write(path, base)
				write(s.samplePath(), journalEntry{ID: newUUID(), Upload: 20, RecordedAt: time.Now()})
			case "imported missing":
				write(filepath.Join(dir, "migration.json"), migrationRecord{Version: 1, Source: []string{"traffic.json.bak"}})
			}
			before := map[string][]byte{}
			for _, file := range []string{path, path + ".bak", s.samplePath()} {
				before[file], _ = os.ReadFile(file)
			}
			err := s.loadLocal()
			if err == nil || (!errors.Is(err, errNewerProfile) && !strings.Contains(err.Error(), "还原")) {
				t.Fatalf("unsafe recovery or no guidance: %v", err)
			}
			for file, original := range before {
				data, e := os.ReadFile(file)
				if (original == nil && !os.IsNotExist(e)) || !bytes.Equal(original, data) {
					t.Fatal("unsafe recovery changed evidence", filepath.Base(file))
				}
			}
		})
	}
}

func TestLocalLedgerInterruptedMirror(t *testing.T) {
	for _, restart := range []bool{false, true} {
		dir := t.TempDir()
		s := localLedger(dir)
		if err := s.loadLocal(); err != nil {
			t.Fatal(err)
		}
		at := time.Now()
		historicalTraffic(t, s, at)
		if err := s.AddTraffic(3, 5, "A", 7, at); err != nil {
			t.Fatal(err)
		}
		if err := s.AddTraffic(4, 6, "A", 8, at.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		mirror := s.filePath + ".bak"
		if err := os.Rename(mirror, mirror+".held"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(mirror, 0700); err != nil {
			t.Fatal(err)
		}
		if err := s.AddTraffic(13, 17, "B", 19, at.Add(time.Minute)); err == nil {
			t.Fatal("mirror error hidden")
		}
		readLedgerFile(t, s.samplePath())
		if err := os.Remove(mirror); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(mirror+".held", mirror); err != nil {
			t.Fatal(err)
		}
		if restart {
			s = localLedger(dir)
			if err := s.loadLocal(); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.AddTraffic(1, 3, "B", 5, at); err != nil {
			t.Fatal(err)
		}
		if err := s.Flush(); err != nil {
			t.Fatal(err)
		}
		damageLedger(t, s.filePath, []byte("{damaged"))
		s = localLedger(dir)
		if err := s.loadLocal(); err != nil {
			t.Fatal(err)
		}
		f := s.cached
		if f.TotalUpload != 400*512+21 || f.TotalDownload != 400*4096+31 || f.NodeUsage["A"].Upload != 7 || f.NodeUsage["B"].DurationMs != 24 {
			t.Fatal("checkpoint retry changed totals")
		}
	}
}

func TestLiveLocalUsageRecovery(t *testing.T) {
	s, f := localDelivery(t)
	if err := s.traffic.AddTraffic(37, 49, "chosen", 1000, time.Now()); err != nil {
		t.Fatal(err)
	}
	path := s.traffic.filePath
	for _, missing := range []bool{false, true} {
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		if missing {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		} else {
			damageLedger(t, path, []byte("{truncated"))
		}
		s = reopenDelivery(t, s)
		snap := callSnapshot(t, s, "getSnapshot", "[]")
		if !s.traffic.localRestored || snap.Traffic.TotalUpload != 37 || snap.Traffic.TotalDownload != 49 {
			t.Fatal("incorrect offline traffic after reopening")
		}
	}
	callSnapshot(t, s, "start", "[]")
	f.checkLocal(t, s)
}
