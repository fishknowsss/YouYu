package update

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

type checkFailure struct {
	message   string
	temporary bool
}

func (e *checkFailure) Error() string            { return e.message }
func (e *checkFailure) Temporary() bool          { return e.temporary }
func (e *checkFailure) RetryBeforeInstall() bool { return e.temporary && e != errBehind }

func (e *checkFailure) Withdrawn() bool { return e == errWithdrawn }

type responseStatus int

func (responseStatus) Error() string              { return "更新文件暂不可用" }
func (s responseStatus) Temporary() bool          { return s == 404 || s == 408 || s == 429 || s >= 500 }
func (s responseStatus) RetryBeforeInstall() bool { return s == 408 || s >= 500 }

var (
	errWithdrawn        = &checkFailure{"此更新已撤回，请重新检查", false}
	errInvalidURL       = &checkFailure{"更新地址无效", false}
	errBadFeed          = &checkFailure{"更新信息签名无效", false}
	errBehind           = &checkFailure{"更新信息正在同步，请稍后重试", true}
	errCheckTimeout     = &checkFailure{"连接更新服务超时", true}
	errFeedRead         = &checkFailure{"更新信息读取失败", true}
	errTarget           = &checkFailure{"更新站点无法连接", true}
	errEnvironmentProxy = &checkFailure{"当前环境代理不可用，请检查代理设置后重试", true}
	errProxyDial        = &checkFailure{"无法连接更新代理", true}
	errConnect          = &checkFailure{"无法连接更新服务", true}
)

// RejectWithdrawn prevents a replica from reviving a release after an
// authoritative withdrawal. Only GitHub can reinstate that same release.
func (c *Client) RejectWithdrawn(version string) *Client {
	c.withdrawn = version
	return c
}

func (c *Client) Check(ctx context.Context, current string) (*Offer, error) {
	return c.CheckAtLeast(ctx, current, "")
}

// CheckAtLeast rejects even correctly signed copies which predate a known release.
// The caller still compares the signed identity and selected patch before installing.
func (c *Client) CheckAtLeast(ctx context.Context, current, minimum string) (*Offer, error) {
	if err := c.routeError(); err != nil {
		return nil, err
	}
	if !bundle.ValidVersion(current) || c.target != bundle.Windows && c.target != bundle.Mac ||
		minimum != "" && !bundle.ValidVersion(minimum) || c.withdrawn != "" && !bundle.ValidVersion(c.withdrawn) {
		return nil, errors.New("当前版本无效")
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if c.withdrawn != "" && (minimum == "" || bundle.Newer(c.withdrawn, minimum)) {
		minimum = c.withdrawn
	}
	timeout := c.checkTimeout
	if timeout <= 0 {
		timeout = defaultCheckTotalTimeout
	}
	total, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var first error
	client, path := c.http, "默认"
	if c.proxyOnly {
		path = "仅代理"
	}
	if c.direct != nil && !c.proxyOnly {
		// Both preferred sources and their independent replicas stay on the
		// connected proxy until this path fails or uses its share of the budget.
		deadline, _ := total.Deadline()
		preferred, stop := context.WithTimeout(total, min(time.Until(deadline)/2, c.proxyCheckTimeout))
		offer, err := c.checkPath(preferred, c.http, "代理", current, minimum)
		stop()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err == nil || err == errWithdrawn {
			return offer, err
		}
		first = err
		client, path = c.direct, "直连"
	}
	offer, err := c.checkPath(total, client, path, current, minimum)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err == nil {
		return offer, nil
	}
	return nil, checkReason(first, err)
}

// Keep a signature failure visible even if a later connection just timed out.
func checkReason(previous, next error) error {
	if errors.Is(previous, context.DeadlineExceeded) {
		previous = errCheckTimeout
	}
	if errors.Is(next, context.DeadlineExceeded) {
		next = errCheckTimeout
	}
	for _, reason := range []error{errWithdrawn, errBadFeed, errInvalidURL, errBehind, responseStatus(410), responseStatus(404), errEnvironmentProxy, errCheckTimeout, errFeedRead, errTarget} {
		if previous == reason || next == reason {
			return reason
		}
	}
	return next
}

type feedRoute struct {
	source, addr              string
	authority, replica, retry bool
	budget                    time.Duration
}

func (c *Client) feedRoutes() [5]feedRoute {
	name := "latest-" + c.target + ".json"
	mirror := downloadMirror + "/latest/" + name
	return [...]feedRoute{
		{source: "加速", addr: mirror, budget: c.mirrorCheckTimeout},
		{source: "GitHub", authority: true, addr: releases + "/latest/download/" + name},
		{source: "官网", addr: "https://youyu.fishknowsss.com/feeds/" + name, replica: true},
		{source: "加速重连", addr: mirror, retry: true, budget: c.mirrorCheckTimeout},
		{source: "Pages", addr: "https://fishknowsss.github.io/YouYu/feeds/" + name, replica: true},
	}
}

type checkResult struct {
	route  feedRoute
	offer  *Offer
	err    error
	stage  checkPhase
	timing string
}

// Servers can be slow at the same time. Stagger attempts without abandoning
// a working connection or giving every source a new 20 second deadline.
func (c *Client) checkPath(parent context.Context, client *http.Client, path, current, minimum string) (*Offer, error) {
	routes := c.feedRoutes()
	results := make(chan checkResult, len(routes))
	ctx, cancel := context.WithCancel(parent)
	var wg sync.WaitGroup
	defer func() {
		cancel()
		wg.Wait()
		if c.observeCheck != nil && parent.Err() != nil {
			close(results)
			for result := range results {
				c.observeCheck(result.describe(path))
			}
		}
	}()
	start := func(route feedRoute) {
		wg.Go(func() { results <- c.attempt(ctx, client, route, current, minimum) })
	}
	start(routes[0])
	next := 1
	if minimum != "" {
		// Revalidate with the publisher even if the edge still has an older
		// cached description. No extra request for a healthy routine check.
		start(routes[1])
		next++
	}
	pending := next
	timer := time.NewTimer(c.fallbackDelay)
	defer timer.Stop()
	delay := timer.C
	var lastErr error
	var best *checkResult
	var settle <-chan time.Time
	retry := true
	failedDials := 0
	for {
		if ctx.Err() != nil {
			return nil, checkReason(lastErr, ctx.Err())
		}
		select {
		case <-ctx.Done():
			return nil, checkReason(lastErr, ctx.Err())
		case <-settle:
			return best.offer, nil
		case <-delay:
			if routes[next].retry && !retry {
				next++
			}
			start(routes[next])
			pending++
			next++
			delay = nil
			if next < len(routes) {
				wait := c.fallbackDelay
				if routes[next].retry {
					wait /= 2
				}
				timer.Reset(wait)
				delay = timer.C
			}
		case result := <-results:
			pending--
			if c.observeCheck != nil {
				c.observeCheck(result.describe(path))
			}
			if result.err == errWithdrawn {
				return nil, errWithdrawn
			}
			if result.err == nil {
				if result.route.authority {
					return result.offer, nil
				}
				if best == nil || newerOffer(result.offer, best.offer) {
					best = &result
				}
				if !result.route.replica && minimum == "" {
					return best.offer, nil
				}
				// Give a slower primary a chance to correct a stale copy, without
				// launching more requests once a valid response is available.
				if settle == nil {
					deadline, _ := ctx.Deadline()
					wait := min(c.fallbackDelay, 800*time.Millisecond)
					if minimum == current {
						wait = 2 * time.Second
					}
					settle = time.After(min(wait, time.Until(deadline)/2))
				}
				delay = nil
			} else {
				lastErr = checkReason(lastErr, result.err)
				if result.route.addr == routes[0].addr {
					retry = canRedial(result.err)
				}
				if result.err == errProxyDial {
					failedDials++
				}
			}
			if pending != 0 {
				continue
			}
			if best != nil {
				return best.offer, nil
			}
			// A local proxy outage affects all hosts. A remote dial failure
			// (including controller 502) must still try independent origins.
			if next >= len(routes) || next == 2 && failedDials == 2 {
				return nil, lastErr
			}
			timer.Reset(0)
			delay = timer.C
		}
	}
}

func canRedial(err error) bool {
	var e interface{ RetryBeforeInstall() bool }
	return err != errEnvironmentProxy && err != errProxyDial && (errors.Is(err, context.DeadlineExceeded) || errors.As(err, &e) && e.RetryBeforeInstall())
}

func newerOffer(a, b *Offer) bool {
	return a != nil && (b == nil || bundle.Newer(a.release.Version, b.release.Version))
}

func (c *Client) attempt(ctx context.Context, client *http.Client, route feedRoute, current, minimum string) checkResult {
	if route.retry {
		if tr, ok := client.Transport.(*http.Transport); ok {
			fresh := *client
			fresh.Transport = tr.Clone()
			client = &fresh
			defer client.CloseIdleConnections()
		}
	}
	if route.budget > 0 {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, route.budget)
		defer stop()
	}
	if !route.authority && !bundle.Newer(minimum, current) {
		minimum = current
	}
	var t checkTrace
	if c.observeCheck != nil {
		ctx = t.context(ctx)
	}
	r := checkResult{route: route}
	r.offer, r.err = c.readFeed(ctx, client, route.addr, current, minimum)
	if ctx.Err() != nil {
		r.offer, r.err = nil, ctx.Err()
	} else if route.authority && r.err == errBehind && bundle.Newer(minimum, current) {
		r.err = errWithdrawn
	} else if !route.authority && r.err == nil && c.withdrawn != "" && (r.offer == nil || !bundle.Newer(r.offer.release.Version, c.withdrawn)) {
		r.offer, r.err = nil, errBehind
	}
	if c.observeCheck != nil {
		r.stage, r.timing = t.finish()
	}
	return r
}
