package update

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

const (
	githubLatest  = "/fishknowsss/YouYu/releases/latest/download/"
	githubVersion = "/fishknowsss/YouYu/releases/download/v"
)

func plainHTTPS(u *url.URL) bool {
	return u != nil && u.Scheme == "https" && u.User == nil && u.Opaque == "" && u.Fragment == "" && u.RawPath == "" && !u.ForceQuery
}

func feedName(name string) bool {
	return name == "latest-"+bundle.Mac+".json" || name == "latest-"+bundle.Windows+".json"
}

func versionedAsset(path string) (version, name string, ok bool) {
	version, name, ok = strings.Cut(path, "/")
	return version, name, ok && bundle.DesktopVersion(version)
}

func officialUpdateURL(u *url.URL) bool {
	if !plainHTTPS(u) || u.RawQuery != "" {
		return false
	}
	var path string
	var ok bool
	switch u.Host {
	case "dl.fishknowsss.com":
		if name, latest := strings.CutPrefix(u.Path, "/latest/"); latest {
			return feedName(name)
		}
		path, ok = strings.CutPrefix(u.Path, "/v")
	case "github.com":
		if name, latest := strings.CutPrefix(u.Path, githubLatest); latest {
			return feedName(name)
		}
		path, ok = strings.CutPrefix(u.Path, githubVersion)
	case "youyu.fishknowsss.com", "fishknowsss.github.io":
		root := "/"
		if u.Host == "fishknowsss.github.io" {
			root = "/YouYu/"
		}
		if name, feed := strings.CutPrefix(u.Path, root+"feeds/"); feed {
			return feedName(name)
		}
		name, found := strings.CutPrefix(u.Path, root+"updates/")
		hash, length, split := strings.Cut(name, "-")
		size, err := strconv.ParseInt(strings.TrimSuffix(length, ".yyd"), 10, 64)
		delta := Delta{SHA256: hash, Size: size}
		return found && split && err == nil && size > 0 && size <= 16<<20 &&
			bundle.Digest(hash) && name == delta.filename()
	}
	if !ok {
		return false
	}
	v, name, valid := versionedAsset(path)
	mac := Release{Version: v, Target: bundle.Mac}
	win := Release{Version: v, Target: bundle.Windows}
	return valid && (name == mac.Filename() || name == win.Filename())
}

// GitHub's signed asset URL is opaque except for the repository ID and UUID.
// It is only valid after the corresponding official GitHub release request.
var githubAsset = regexp.MustCompile(`^/github-production-release-asset/1226371579/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func redirectedFeed(u *url.URL, name string) bool {
	if !plainHTTPS(u) || u.Host != "github.com" || u.RawQuery != "" || !feedName(name) {
		return false
	}
	path, ok := strings.CutPrefix(u.Path, githubVersion)
	_, next, valid := versionedAsset(path)
	return ok && valid && next == name
}

func redirect(req *http.Request, via []*http.Request) error {
	if len(via) == 0 || len(via) > 2 || !plainHTTPS(req.URL) || !officialUpdateURL(via[0].URL) || via[0].URL.Host != "github.com" {
		return errInvalidURL
	}
	name, latest := strings.CutPrefix(via[0].URL.Path, githubLatest)
	if len(via) == 2 && (!latest || !redirectedFeed(via[1].URL, name)) {
		return errInvalidURL
	}
	cdn := req.URL.Host == "release-assets.githubusercontent.com" && githubAsset.MatchString(req.URL.Path)
	if !cdn && !(len(via) == 1 && latest && redirectedFeed(req.URL, name)) {
		return errInvalidURL
	}
	req.Header.Del("Referer")
	return nil
}
