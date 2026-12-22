package tunwin

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io"
	"path/filepath"
	"strings"
)

const (
	// Protected DACL granting full access exclusively to SYSTEM (SY) and Builtin Administrators (BA).
	privateWorkDirSDDL = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"
	privateFileSDDL    = "D:P(A;;FA;;;SY)(A;;FA;;;BA)"
	maxCoreSize        = 128 << 20

	// Mirror Windows TOKEN_ELEVATION_TYPE values for cross-platform unit testing.
	tokenElevationTypeDefault uint32 = 1
	tokenElevationTypeFull    uint32 = 2
	tokenElevationTypeLimited uint32 = 3
)

var errCoreVerify = errors.New("内核校验失败")
var errStandardAccountTUN = errors.New("当前 Windows 账户不是管理员，无法在同一账户下授权 TUN；请改用系统代理模式，或使用管理员账户登录后重试")

func checkElevationEligibility(elevated bool, elevationType uint32, queryErr error) error {
	if elevated {
		return nil
	}
	if queryErr == nil && elevationType == tokenElevationTypeDefault {
		return errStandardAccountTUN
	}
	return nil
}

func validCoreDigest(digest string) bool {
	if len(digest) != 64 || strings.ToLower(digest) != digest {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

// streamVerifyAndStage copies src to dst and computes SHA-256 in a single pass.
func streamVerifyAndStage(src io.Reader, dst io.Writer, expectedDigest string, maxSize int64) (int64, error) {
	if src == nil || dst == nil || maxSize <= 0 || !validCoreDigest(expectedDigest) {
		return 0, errCoreVerify
	}
	expectedBytes, err := hex.DecodeString(expectedDigest)
	if err != nil {
		return 0, errCoreVerify
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h), io.LimitReader(src, maxSize+1))
	if err != nil || n == 0 || n > maxSize {
		return 0, errCoreVerify
	}
	sum := h.Sum(nil)
	if subtle.ConstantTimeCompare(sum, expectedBytes) != 1 {
		return 0, errCoreVerify
	}
	return n, nil
}

type coreStageOps struct {
	rejectReparseDir func(dir string) error
	openSource       func(path string) (io.ReadCloser, error)
	createDest       func(path string) (io.WriteCloser, error)
	removeFile       func(path string) error
}

func stageVerifiedCoreWith(srcPath, destDir, digest string, ops coreStageOps) (string, error) {
	if !validCoreDigest(digest) || !filepath.IsAbs(srcPath) || !filepath.IsAbs(destDir) {
		return "", errCoreVerify
	}
	if ops.rejectReparseDir == nil || ops.openSource == nil || ops.createDest == nil || ops.removeFile == nil {
		return "", errCoreVerify
	}
	if err := ops.rejectReparseDir(filepath.Dir(srcPath)); err != nil {
		return "", errCoreVerify
	}
	if err := ops.rejectReparseDir(destDir); err != nil {
		return "", errCoreVerify
	}
	src, err := ops.openSource(srcPath)
	if err != nil {
		return "", errCoreVerify
	}
	defer src.Close()

	destPath := filepath.Join(destDir, "mihomo.exe")
	dst, err := ops.createDest(destPath)
	if err != nil {
		return "", errCoreVerify
	}
	_, copyErr := streamVerifyAndStage(src, dst, digest, maxCoreSize)
	closeErr := dst.Close()
	if copyErr != nil || closeErr != nil {
		_ = ops.removeFile(destPath)
		return "", errCoreVerify
	}
	return destPath, nil
}
