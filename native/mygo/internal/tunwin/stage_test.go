package tunwin

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type singlePassReader struct {
	data []byte
	pos  int
	eof  bool
}

func (r *singlePassReader) Read(p []byte) (int, error) {
	if r.eof {
		return 0, errors.New("unexpected second read")
	}
	if r.pos >= len(r.data) {
		r.eof = true
		return 0, io.EOF
	}
	n := copy(p, r.data[r.pos:])
	r.pos += n
	return n, nil
}

func (r *singlePassReader) Close() error { return nil }

type trackWriteCloser struct {
	buf      bytes.Buffer
	closed   bool
	writeErr error
	closeErr error
}

func (w *trackWriteCloser) Write(p []byte) (int, error) {
	if w.writeErr != nil {
		return 0, w.writeErr
	}
	return w.buf.Write(p)
}

func (w *trackWriteCloser) Close() error {
	w.closed = true
	return w.closeErr
}

func TestPrivateACLSDDLIsStrictSYBAOnly(t *testing.T) {
	for name, sddl := range map[string]string{
		"dir":  privateWorkDirSDDL,
		"file": privateFileSDDL,
	} {
		if !strings.HasPrefix(sddl, "D:P(") {
			t.Fatalf("%s SDDL must use protected DACL D:P: %s", name, sddl)
		}
		if !strings.Contains(sddl, ";SY)") || !strings.Contains(sddl, ";BA)") {
			t.Fatalf("%s SDDL must grant SY and BA: %s", name, sddl)
		}
		for _, forbidden := range []string{";WD)", ";AU)", ";BU)", ";IU)", ";DU)", ";S-1-5-32-545)"} {
			if strings.Contains(sddl, forbidden) {
				t.Fatalf("%s SDDL grants forbidden principal %s: %s", name, forbidden, sddl)
			}
		}
	}
	if !strings.Contains(privateWorkDirSDDL, "OICI") {
		t.Fatalf("dir SDDL must propagate inheritance to children: %s", privateWorkDirSDDL)
	}
}

func TestStageVerifiedCoreSinglePassAndFailureCleanup(t *testing.T) {
	root := t.TempDir()
	srcPath := filepath.Join(root, "resources", "mihomo.exe")
	destDir := filepath.Join(root, "private")
	payload := []byte("verified-mihomo-binary-payload")
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])

	// Valid single-pass stream copy closes write handle and stages exact bytes.
	var writer *trackWriteCloser
	removed := ""
	gotPath, err := stageVerifiedCoreWith(srcPath, destDir, digest, coreStageOps{
		rejectReparseDir: func(string) error { return nil },
		openSource: func(p string) (io.ReadCloser, error) {
			if p != srcPath {
				t.Fatalf("unexpected source path %s", p)
			}
			return &singlePassReader{data: payload}, nil
		},
		createDest: func(p string) (io.WriteCloser, error) {
			if p != filepath.Join(destDir, "mihomo.exe") {
				t.Fatalf("unexpected dest path %s", p)
			}
			writer = &trackWriteCloser{}
			return writer, nil
		},
		removeFile: func(p string) error {
			removed = p
			return nil
		},
	})
	if err != nil {
		t.Fatalf("valid stage failed: %v", err)
	}
	if gotPath != filepath.Join(destDir, "mihomo.exe") {
		t.Fatalf("unexpected staged path: %s", gotPath)
	}
	if writer == nil || !writer.closed {
		t.Fatal("destination write handle was not closed before execution")
	}
	if !bytes.Equal(writer.buf.Bytes(), payload) {
		t.Fatal("staged payload mismatch")
	}
	if removed != "" {
		t.Fatalf("unexpected removal on success: %s", removed)
	}

	// Tampered digest must reject and remove the partial/unverified file.
	removed = ""
	writer = nil
	badDigest := strings.Repeat("a", 64)
	if _, err := stageVerifiedCoreWith(srcPath, destDir, badDigest, coreStageOps{
		rejectReparseDir: func(string) error { return nil },
		openSource:       func(string) (io.ReadCloser, error) { return &singlePassReader{data: payload}, nil },
		createDest: func(string) (io.WriteCloser, error) {
			writer = &trackWriteCloser{}
			return writer, nil
		},
		removeFile: func(p string) error {
			removed = p
			return nil
		},
	}); !errors.Is(err, errCoreVerify) {
		t.Fatalf("expected errCoreVerify on tampered digest, got %v", err)
	}
	if writer == nil || !writer.closed || removed != filepath.Join(destDir, "mihomo.exe") {
		t.Fatalf("failed verification did not close & remove staged binary: writer=%v removed=%q", writer, removed)
	}

	// Close failure on destination must also remove staged file and fail.
	removed = ""
	if _, err := stageVerifiedCoreWith(srcPath, destDir, digest, coreStageOps{
		rejectReparseDir: func(string) error { return nil },
		openSource:       func(string) (io.ReadCloser, error) { return &singlePassReader{data: payload}, nil },
		createDest: func(string) (io.WriteCloser, error) {
			return &trackWriteCloser{closeErr: errors.New("flush failed")}, nil
		},
		removeFile: func(p string) error {
			removed = p
			return nil
		},
	}); !errors.Is(err, errCoreVerify) || removed == "" {
		t.Fatalf("close error must fail and remove staged file: err=%v removed=%q", err, removed)
	}

	// Oversized or empty payloads must fail.
	var discard bytes.Buffer
	if _, err := streamVerifyAndStage(bytes.NewReader(nil), &discard, digest, maxCoreSize); !errors.Is(err, errCoreVerify) {
		t.Fatalf("empty core accepted: %v", err)
	}
	if _, err := streamVerifyAndStage(bytes.NewReader(payload), &discard, digest, int64(len(payload)-1)); !errors.Is(err, errCoreVerify) {
		t.Fatalf("oversized core accepted: %v", err)
	}
	if _, err := streamVerifyAndStage(bytes.NewReader(payload), &discard, strings.ToUpper(digest), maxCoreSize); !errors.Is(err, errCoreVerify) {
		t.Fatalf("uppercase digest accepted: %v", err)
	}
}

func TestStageVerifiedCoreRejectsJunctionAndRelativePaths(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "resources")
	srcPath := filepath.Join(srcDir, "mihomo.exe")
	destDir := filepath.Join(root, "private")
	digest := strings.Repeat("b", 64)

	// Relative paths rejected before any filesystem operation.
	if _, err := stageVerifiedCoreWith("resources/mihomo.exe", destDir, digest, coreStageOps{
		rejectReparseDir: func(string) error { t.Fatal("should not reach reparse check"); return nil },
		openSource:       func(string) (io.ReadCloser, error) { t.Fatal("should not open"); return nil, nil },
		createDest:       func(string) (io.WriteCloser, error) { t.Fatal("should not create"); return nil, nil },
		removeFile:       func(string) error { return nil },
	}); !errors.Is(err, errCoreVerify) {
		t.Fatalf("relative src accepted: %v", err)
	}

	// Junction at source resources dir rejected before opening source or creating dest.
	if _, err := stageVerifiedCoreWith(srcPath, destDir, digest, coreStageOps{
		rejectReparseDir: func(dir string) error {
			if dir == srcDir {
				return errors.New("reparse point")
			}
			return nil
		},
		openSource: func(string) (io.ReadCloser, error) { t.Fatal("opened source under junction"); return nil, nil },
		createDest: func(string) (io.WriteCloser, error) { t.Fatal("created dest under junction"); return nil, nil },
		removeFile: func(string) error { return nil },
	}); !errors.Is(err, errCoreVerify) {
		t.Fatalf("source junction accepted: %v", err)
	}

	// Junction at destination private work dir rejected before opening source or creating dest.
	if _, err := stageVerifiedCoreWith(srcPath, destDir, digest, coreStageOps{
		rejectReparseDir: func(dir string) error {
			if dir == destDir {
				return errors.New("reparse point")
			}
			return nil
		},
		openSource: func(string) (io.ReadCloser, error) { t.Fatal("opened source with junction dest"); return nil, nil },
		createDest: func(string) (io.WriteCloser, error) { t.Fatal("created dest under junction"); return nil, nil },
		removeFile: func(string) error { return nil },
	}); !errors.Is(err, errCoreVerify) {
		t.Fatalf("dest junction accepted: %v", err)
	}

	// Real symlink check on Unix/capable platforms using filesystem ops.
	realSrcDir := filepath.Join(root, "real-res")
	if err := os.MkdirAll(realSrcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realSrcDir, "mihomo.exe"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(root, "link-res")
	if err := os.Symlink(realSrcDir, linkDir); err == nil {
		rejectSymlink := func(dir string) error {
			fi, err := os.Lstat(dir)
			if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
				return errCoreVerify
			}
			return nil
		}
		if _, err := stageVerifiedCoreWith(filepath.Join(linkDir, "mihomo.exe"), destDir, digest, coreStageOps{
			rejectReparseDir: rejectSymlink,
			openSource:       func(string) (io.ReadCloser, error) { t.Fatal("followed symlink dir"); return nil, nil },
			createDest:       func(string) (io.WriteCloser, error) { t.Fatal("created dest after symlink dir"); return nil, nil },
			removeFile:       func(string) error { return nil },
		}); !errors.Is(err, errCoreVerify) {
			t.Fatalf("symlink dir accepted: %v", err)
		}
	}
}

func TestCheckElevationEligibility(t *testing.T) {
	cases := []struct {
		name      string
		elevated  bool
		etype     uint32
		queryErr  error
		wantError bool
	}{
		{name: "already elevated full", elevated: true, etype: tokenElevationTypeFull, wantError: false},
		{name: "already elevated UAC disabled default", elevated: true, etype: tokenElevationTypeDefault, wantError: false},
		{name: "split token admin limited", elevated: false, etype: tokenElevationTypeLimited, wantError: false},
		{name: "standard non-admin account default", elevated: false, etype: tokenElevationTypeDefault, wantError: true},
		{name: "query failure falls back safely", elevated: false, etype: tokenElevationTypeDefault, queryErr: errors.New("denied"), wantError: false},
	}
	for _, tc := range cases {
		err := checkElevationEligibility(tc.elevated, tc.etype, tc.queryErr)
		if (err != nil) != tc.wantError {
			t.Errorf("%s: got err=%v, wantError=%v", tc.name, err, tc.wantError)
		}
		if tc.wantError && !errors.Is(err, errStandardAccountTUN) {
			t.Errorf("%s: expected errStandardAccountTUN, got %v", tc.name, err)
		}
	}
}
