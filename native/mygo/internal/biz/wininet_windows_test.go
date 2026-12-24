package biz

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"
)

const testPACURL = "https://previous.invalid/hidden.pac?private=example"

func testAutomaticProxy(t *testing.T, flags uint32) (*windowsPlatformAdapter, registry.Key, *proxyValue) {
	t.Helper()
	p, key := testWindowsPlatform(t)
	m := &proxyValue{Text: pacDigest(testPACURL)}
	p.inet = &winINETOptions{
		policy: func() error { return nil },
		read:   func() (proxyValue, error) { return *m, nil },
		set: func(auto uint32) error {
			// WinINET hides the script from HKCU when disabled but retains its URL.
			m.Number = auto
			if auto&proxyScript != 0 {
				return key.SetStringValue("AutoConfigURL", testPACURL)
			}
			if err := key.DeleteValue("AutoConfigURL"); !errors.Is(err, registry.ErrNotExist) {
				return err
			}
			return nil
		},
		verify: func(target map[string]proxyValue) error {
			server, _, err := key.GetStringValue("ProxyServer")
			if err != nil || server != target["ProxyServer"].Text || m.Number != 0 {
				return errors.New("wrong effective proxy")
			}
			return nil
		},
	}
	if err := p.inet.set(flags); err != nil {
		t.Fatal(err)
	}
	return p, key, m
}

func TestWindowsAutomaticProxyRoundtrip(t *testing.T) {
	for _, initial := range []uint32{0, proxyDiscover, proxyScript, proxyAutomatic} {
		p, _, mode := testAutomaticProxy(t, initial)
		ctx := t.Context()
		before, err := p.proxyFingerprint(ctx)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "owner.json")
		if err = p.EnableSystemProxy(ctx, path, 50432); err != nil || mode.Number != 0 {
			t.Fatal(initial, err)
		}
		if data, err := os.ReadFile(path); err != nil || bytes.Contains(data, []byte(testPACURL)) {
			t.Fatal("private script leaked", err)
		}
		if err = p.verifyOwnedProxy(ctx, path, 50432); err != nil {
			t.Fatal(err)
		}
		// Use only the on-disk transaction to recover after an interrupted session.
		resumed := *p
		if err = resumed.RestoreSystemProxy(ctx, path); err != nil {
			t.Fatal(err)
		}
		if actual, err := resumed.proxyFingerprint(ctx); err != nil || actual != before || mode.Number != initial {
			t.Fatal("failed to restore auto discovery or script", initial, err)
		}
	}
}

func TestWindowsAutomaticProxyRollback(t *testing.T) {
	for _, at := range []string{"policy", "before", "after", "readback", "effective"} {
		t.Run(at, func(t *testing.T) {
			p, _, _ := testAutomaticProxy(t, proxyAutomatic)
			ctx := t.Context()
			before, err := p.proxyFingerprint(ctx)
			if err != nil {
				t.Fatal(err)
			}
			fault := errors.New("failed")
			if at == "policy" {
				p.inet.policy = func() error { return fault }
			}
			if at == "effective" {
				p.inet.verify = func(map[string]proxyValue) error { return fault }
			}
			set := p.inet.set
			p.inet.set = func(flags uint32) error {
				if flags == 0 {
					switch at {
					case "before":
						return fault
					case "after":
						return errors.Join(set(flags), fault)
					case "readback":
						return nil
					}
				}
				return set(flags)
			}
			s := &Service{platform: p, proxyRec: filepath.Join(t.TempDir(), "owner.json")}
			if err := s.enableSystemProxy(ctx, 50432, true); err == nil {
				t.Fatal("reported a working connection")
			}
			if actual, err := p.proxyFingerprint(ctx); err != nil || actual != before || s.hasProxyOwnershipRecord() || s.recoveryNeeded {
				t.Fatal("incomplete compensation", err)
			}
		})
	}
}

func TestWindowsAutomaticProxyRetryAndManualChanges(t *testing.T) {
	for _, change := range []string{"retry", "new dormant script", "manual server", "manual auto discovery", "manual bypass"} {
		t.Run(change, func(t *testing.T) {
			p, key, mode := testAutomaticProxy(t, proxyScript)
			path := filepath.Join(t.TempDir(), "owner.json")
			ctx := t.Context()
			if err := p.EnableSystemProxy(ctx, path, 50432); err != nil {
				t.Fatal(err)
			}
			set := p.inet.set
			p.inet.set = func(uint32) error { return nil }
			if err := p.RestoreSystemProxy(ctx, path); err == nil {
				t.Fatal("accepted missing restore")
			}
			if rec, err := readProxyJournal(path); err != nil || rec.Automatic == nil {
				t.Fatal("lost recovery record", err)
			}
			if _, _, err := key.GetStringValue("ProxyOverride"); !errors.Is(err, registry.ErrNotExist) {
				t.Fatal("blocked independent bypass restore", err)
			}
			p.inet.set = set
			switch change {
			case "new dormant script":
				mode.Text = pacDigest("https://manual.invalid/new.pac")
			case "manual server":
				if err := key.SetStringValue("ProxyServer", "manual.invalid:3128"); err != nil {
					t.Fatal(err)
				}
			case "manual auto discovery":
				mode.Number = proxyDiscover
			case "manual bypass":
				if err := key.SetStringValue("ProxyOverride", "manual.invalid"); err != nil {
					t.Fatal(err)
				}
			}
			if change != "retry" && p.verifyOwnedProxy(ctx, path, 50432) == nil {
				t.Fatal("failed to detect manual change")
			}
			owner := *mode
			if change == "retry" || change == "manual bypass" {
				owner.Number = proxyScript
			}
			if err := p.RestoreSystemProxy(ctx, path); err != nil || owner != *mode {
				t.Fatal("incorrect auto mode after retry", err)
			}
			if change == "manual bypass" {
				if s, _, err := key.GetStringValue("ProxyOverride"); err != nil || s != "manual.invalid" {
					t.Fatal("lost manual bypass", err)
				}
			}
			if change == "manual server" {
				if s, _, err := key.GetStringValue("ProxyServer"); err != nil || s != "manual.invalid:3128" {
					t.Fatal("lost manual server", err)
				}
			}
		})
	}
}

func TestWindowsRestoreV3WithNativeMode(t *testing.T) {
	for _, change := range []string{"unchanged", "edited", "discovery", "dormant script"} {
		p, key, mode := testAutomaticProxy(t, 0)
		mode.Text = pacDigest("")
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), "owner.json")
		legacy := *p
		legacy.inet = nil
		if err := legacy.EnableSystemProxy(ctx, path, 50432); err != nil {
			t.Fatal(err)
		}
		rec, err := readProxyJournal(path)
		if err != nil {
			t.Fatal(err)
		}
		rec.Version = 3
		if err = rec.save(path); err != nil {
			t.Fatal(err)
		}
		switch change {
		case "edited":
			if err = key.SetStringValue("ProxyOverride", "manual.invalid"); err != nil {
				t.Fatal(err)
			}
		case "discovery":
			mode.Number = proxyDiscover
		case "dormant script":
			mode.Text = pacDigest(testPACURL)
		}
		if err = p.RestoreSystemProxy(ctx, path); err != nil {
			t.Fatal(err)
		}
		if _, err = p.proxyFingerprint(ctx); (err == nil) != (change == "unchanged") {
			t.Fatal("v3 restart decision", change, err)
		}
		if err = p.EnableSystemProxy(ctx, path, 50432); err != nil {
			t.Fatal("explicit connection blocked", change, err)
		}
		if err = p.RestoreSystemProxy(ctx, path); err != nil {
			t.Fatal(err)
		}
	}
}
