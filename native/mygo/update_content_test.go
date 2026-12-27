package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"github.com/fishknowsss/YouYu/native/mygo/internal/update"
)

func signedContentFixture(r update.Release, from, digest string, size int64, key ed25519.PrivateKey) update.ContentDelta {
	p := update.ContentDelta{
		Algorithm: "add", From: from, Size: 512, SHA256: fmt.Sprintf("%x", sha256.Sum256(make([]byte, 512))),
		ContentSize: size, ContentSHA256: digest,
	}
	message := fmt.Appendf(nil, "YouYu Desktop Content v1\n%s\n%s\n%s\n%s\n%d\n%s\n%d\n%s\n%s\n",
		p.From, r.Version, r.Target, r.SHA256, p.Size, p.SHA256, p.ContentSize, p.ContentSHA256, p.Algorithm)
	p.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, message))
	return p
}

func TestUpdateWorkerAuthenticatesSelectedFile(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	key := base64.StdEncoding.EncodeToString(public)
	const version, current = "2.4.13", "2.4.10"
	for _, target := range []string{bundle.Mac, bundle.Windows} {
		r := update.Release{Target: target, Version: version, Size: 4096, SHA256: strings.Repeat("1", 64)}
		r.URL = "https://github.com/fishknowsss/YouYu/releases/download/v" + version + "/" + r.Filename()
		message := fmt.Appendf(nil, "YouYu Desktop Update v2\n%s\n%s\n%s\n%d\n%s\n", version, target, r.URL, r.Size, r.SHA256)
		r.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(private, message))
		p := signedContentFixture(r, current, strings.Repeat("2", 64), 8192, private)
		r.Deltas = []update.ContentDelta{signedContentFixture(r, "2.4.12", p.ContentSHA256, p.ContentSize, private), p}
		full, content, err := verifyWorkerMetadata(workerMetadata(r, nil), target, current, key)
		if err != nil || full.SHA256 != r.SHA256 || content != nil || len(full.Deltas) != 0 {
			t.Fatal("full fallback misidentified", err)
		}
		raw := workerMetadata(r, &p)
		_, content, err = verifyWorkerMetadata(raw, target, current, key)
		if err != nil || content == nil || content.From != current || content.Size != p.ContentSize || content.SHA256 != p.ContentSHA256 {
			t.Fatal("signed content rejected", err)
		}
		for _, invalid := range []string{
			workerMetadata(r, &r.Deltas[0]),
			strings.Replace(raw, p.ContentSHA256, r.SHA256, 1),
			strings.Replace(raw, r.Signature, p.Signature, 1),
			strings.Replace(raw, p.Signature, r.Signature, 1),
			strings.Replace(raw, "8192", "9216", 1),
		} {
			if _, _, err := verifyWorkerMetadata(invalid, target, current, key); err == nil {
				t.Fatal("accepted altered descriptor")
			}
		}
		if _, _, err := verifyWorkerMetadata(raw, "unsupported", current, key); err == nil {
			t.Fatal("wrong platform")
		}
		if _, _, err := verifyWorkerMetadata(raw, target, version, key); err == nil {
			t.Fatal("accepted replay")
		}
	}
}
