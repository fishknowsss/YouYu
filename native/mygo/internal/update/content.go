package update

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

// ContentDelta authenticates both the transfer and the application archive.
// The existing full release signature and TUN grant keep their original scope.
type ContentDelta struct {
	From          string `json:"from"`
	Size          int64  `json:"size"`
	SHA256        string `json:"sha256"`
	ContentSize   int64  `json:"contentSize"`
	ContentSHA256 string `json:"contentSHA256"`
	Algorithm     string `json:"algorithm"`
	Signature     string `json:"signature"`
}

func (r Release) contentBytes(p ContentDelta) []byte {
	return fmt.Appendf(nil, "YouYu Desktop Content v1\n%s\n%s\n%s\n%s\n%d\n%s\n%d\n%s\n%s\n",
		p.From, r.Version, r.Target, r.SHA256, p.Size, p.SHA256, p.ContentSize, p.ContentSHA256, p.Algorithm)
}

func (r Release) ValidContent(key, current string, p ContentDelta) bool {
	if !bundle.DesktopVersion(current) || p.From != current || !bundle.Newer(r.Version, current) ||
		p.Size <= 80 || p.Size > 16<<20 || p.Size*4 > r.Size*3 || !bundle.Digest(p.SHA256) ||
		p.ContentSize < 1024 || p.ContentSize > 264<<20 || p.ContentSize%512 != 0 || !bundle.Digest(p.ContentSHA256) ||
		p.Algorithm != "copy" && p.Algorithm != "add" || !r.Authentic(key, r.Target) {
		return false
	}
	pub, _ := base64.StdEncoding.DecodeString(key)
	sig, err := base64.StdEncoding.DecodeString(p.Signature)
	return err == nil && ed25519.Verify(pub, r.contentBytes(p), sig)
}

func (r Release) contentFor(key, current string) *ContentDelta {
	if len(r.Deltas) > 3 {
		return nil
	}
	var match *ContentDelta
	for _, p := range r.Deltas {
		if p.From != current {
			continue
		}
		if match != nil || !r.ValidContent(key, current, p) {
			return nil
		}
		match = &p
	}
	return match
}
