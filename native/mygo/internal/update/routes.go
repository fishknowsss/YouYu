package update

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"
)

// A route selects one of the two signed-asset sources and a transport.
// Zero is the normal first source over the user's current connection.
type downloadRoute uint8

const (
	otherSource downloadRoute = 1
	otherPath   downloadRoute = 2
)

func (r downloadRoute) client(c *Client) *http.Client {
	if r&otherPath != 0 {
		return c.direct
	}
	return c.http
}

type routeHint struct {
	route        downloadRoute
	expires      time.Time
	generation   uint64
	dual, strict bool
}

// RouteHistory is process-local. Never store a URL, user identity or node name.
// Patches and installers have different hosts and need separate observations.
type RouteHistory struct {
	mu                  sync.Mutex
	patches, installers routeHint
}

func (c *Client) WithHistory(h *RouteHistory, generation uint64) *Client {
	c.history, c.generation = h, generation
	return c
}

func (c *Client) hint(urls [2]string) *routeHint {
	if strings.HasSuffix(urls[0], ".yyd") {
		return &c.history.patches
	}
	return &c.history.installers
}

func (c *Client) preferred(urls [2]string) downloadRoute {
	if c.history == nil {
		return 0
	}
	c.history.mu.Lock()
	defer c.history.mu.Unlock()
	h := c.hint(urls)
	if h.generation != c.generation || h.dual != (c.direct != nil) || h.strict != c.proxyOnly || !time.Now().Before(h.expires) {
		return 0
	}
	return h.route
}

func (c *Client) remember(urls [2]string, route downloadRoute) {
	if c.history == nil {
		return
	}
	c.history.mu.Lock()
	defer c.history.mu.Unlock()
	h := c.hint(urls)
	if h.generation > c.generation {
		return
	}
	*h = routeHint{route: route, generation: c.generation, dual: c.direct != nil, strict: c.proxyOnly, expires: time.Now().Add(5 * time.Minute)}
}

// Compare one challenger at a time. A stalled source that already returned
// bytes gets a same-path alternate first. For sustained slow transfers try
// the same host on the other path so a slow exit doesn't affect both samples.
func (c *Client) challenger(active downloadRoute, budget *probeBudget, stalledAfterData bool, remaining int64) downloadRoute {
	if c.direct == nil || remaining < sampleBytes {
		return active ^ otherSource
	}
	if budget.attempts == 1 && stalledAfterData {
		budget.sourceFirst = true
	}
	first, second := otherPath, otherSource
	if budget.sourceFirst {
		first, second = second, first
	}
	switch budget.misses % 3 {
	case 0:
		return active ^ first
	case 1:
		return active ^ second
	default:
		return active ^ otherPath ^ otherSource
	}
}

func (c *Client) fetch(ctx context.Context, d *downloadSink, urls [2]string) error {
	r := d.release
	initial := d.written
	budget := probeBudget{left: min(maxProbeWaste, max(3*sampleBytes, r.Size/10))}
	selected := c.preferred(urls)
	var failed [4]bool
	var retryRange downloadRoute
	var ignored bool
	attempts := 3
	if c.direct != nil {
		attempts = 6
	}
	var err error
	for attempt := 0; attempt < attempts; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		before := d.written
		var source downloadRoute
		// Even if the proxy ignores Range, the same URL may support it
		// over a different path. Allow a restart only as the last resort.
		preserve := attempt == 0 || c.direct != nil && attempt < 3
		source, err = c.receive(ctx, d, urls, selected, &budget, preserve)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			if d.written-initial >= sampleBytes {
				c.remember(urls, source)
			}
			return nil
		}
		if err == errWrite || err == errTryFull {
			return err
		}
		if err == errDamaged || d.written >= r.Size {
			if d.reset() != nil {
				return errWrite
			}
			// A bad prefix can invalidate a good suffix. Retry a clean copy.
			if before > 0 || source != selected {
				selected = source
				continue
			}
		}
		if err == errRangeIgnored {
			retryRange, ignored = source, true
		}
		failed[source] = d.written <= before
		if source != selected && failed[source] {
			failed[selected] = true
		}
		// Prefer a different source after a hard failure. A reachable route
		// which produced a partial response may be retried at the new offset.
		found := false
		for _, change := range [...]downloadRoute{otherSource, otherPath, otherPath | otherSource, 0} {
			candidate := source ^ change
			if !failed[candidate] && candidate.client(c) != nil {
				selected, found = candidate, true
				break
			}
		}
		if !found {
			if !ignored {
				break
			}
			selected, ignored = retryRange, false
		}
	}
	return err
}
