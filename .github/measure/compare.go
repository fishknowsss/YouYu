package update

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Experimental check restricted to a single path. Each new attempt uses the
// official client and its redirect, signing and platform checks.
func measuredCheck(parent context.Context, c *Client, current string, fresh *http.Client) (*Offer, error) {
	if err := c.routeError(); err != nil {
		return nil, err
	}
	if c.direct != nil || c.proxyOnly || fresh == nil {
		return c.Check(parent, current)
	}
	ctx, cancel := context.WithTimeout(parent, c.checkTimeout)
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	name := "latest-" + c.target + ".json"
	routes := c.checkRoutes(downloadMirror+"/latest/"+name, releases+"/latest/download/"+name)
	routes[0].budget = 12 * time.Second
	type result struct {
		offer *Offer
		err   error
	}
	ch := make(chan result, 2)
	wg.Go(func() { o, e := c.checkPair(ctx, current, routes); ch <- result{o, e} })
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	pending := 1
	retry := timer.C
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case r := <-ch:
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if r.err == nil {
				return r.offer, nil
			}
			pending--
			if pending == 0 {
				if retry == nil || r.err.Error() == "更新信息签名无效" {
					return nil, r.err
				}
				timer.Reset(250 * time.Millisecond)
			}
		case <-retry:
			retry = nil
			pending++
			wg.Go(func() {
				attempt, finish := context.WithTimeout(ctx, 8*time.Second)
				defer finish()
				o, e := c.checkOnce(attempt, fresh, routes[0].url, current)
				ch <- result{o, e}
			})
		}
	}
}

type measuredFault struct {
	scenario        string
	body            []byte
	primary, origin atomic.Int32
	live            http.RoundTripper
}

func (f *measuredFault) RoundTrip(q *http.Request) (*http.Response, error) {
	wait := func(d time.Duration) error {
		select {
		case <-q.Context().Done():
			return q.Context().Err()
		case <-time.After(d):
			return nil
		}
	}
	if q.URL.Host == "github.com" {
		f.origin.Add(1)
		if f.scenario == "slow" || f.scenario == "stall" {
			if e := wait(8 * time.Second); e != nil {
				return nil, e
			}
		}
		return nil, errors.New("lab: GitHub unavailable")
	}
	if q.URL.Host != "dl.fishknowsss.com" {
		return nil, errors.New("unexpected url")
	}
	n := f.primary.Add(1)
	if n == 1 && f.scenario == "reset" {
		return nil, io.ErrUnexpectedEOF
	}
	if f.scenario == "offline" {
		return nil, errors.New("lab: no network")
	}
	if f.scenario == "slow" {
		if e := wait(5600 * time.Millisecond); e != nil {
			return nil, e
		}
	}
	if n == 1 && f.scenario == "stall" {
		if e := wait(18 * time.Second); e != nil {
			return nil, e
		}
	}
	if f.live != nil {
		return f.live.RoundTrip(q)
	}
	b := f.body
	if f.scenario == "bad-signature" {
		b = []byte("{}")
	}
	return &http.Response{Request: q, StatusCode: 200, Body: io.NopCloser(bytes.NewReader(b)), Header: make(http.Header)}, nil
}
func TestRecoveryMatrix(t *testing.T) {
	if os.Getenv("MEASURE_FEED") != "1" {
		t.Skip("isolated lab")
	}
	_, target := measureConfig(t)
	key, r := signedTestRelease(t, target, "2.4.12", "test")
	b, _ := json.Marshal(r)
	for _, scenario := range []string{"normal", "slow", "stall", "reset", "offline", "bad-signature", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			for _, mode := range []string{"shipped", "longer", "one-extra"} {
				f := &measuredFault{body: b, scenario: scenario}
				client := New(key, target)
				client.http.Transport = f
				ctx, stop := context.WithCancel(t.Context())
				if scenario == "cancel" {
					stop()
				}
				var o *Offer
				var err error
				start := time.Now()
				if mode == "one-extra" {
					o, err = measuredCheck(ctx, client, "2.4.11", &http.Client{Transport: f, CheckRedirect: redirect})
				} else {
					if mode == "longer" {
						client.mirrorCheckTimeout = 12 * time.Second
					}
					o, err = client.Check(ctx, "2.4.11")
				}
				stop()
				client.Close()
				valid := o != nil && err == nil && o.Release().Signature == r.Signature
				fmt.Printf("MATRIX %s %s %s %v %d %d %d\n", target, scenario, mode, valid, time.Since(start).Milliseconds(), f.primary.Load(), f.origin.Load())
				expect := scenario == "normal" || scenario == "slow" && mode != "shipped" || (scenario == "stall" || scenario == "reset") && mode == "one-extra"
				if expect != valid || !expect && err == nil || scenario == "normal" && (f.primary.Load() != 1 || f.origin.Load() != 0) || scenario == "cancel" && !errors.Is(err, context.Canceled) {
					t.Errorf("unexpected outcome: %s %v", mode, err)
				}
			}
		})
	}
}
func TestActualSecondConnection(t *testing.T) {
	if os.Getenv("MEASURE_FEED") != "1" {
		t.Skip("isolated lab")
	}
	key, target := measureConfig(t)
	for _, mode := range []string{"shipped", "one-extra"} {
		c := New(key, target)
		transport := newTransport(nil)
		f := &measuredFault{scenario: "stall", live: measurePath{transport, "new-edge-" + mode}}
		c.http.Transport = f
		start := time.Now()
		var offer *Offer
		var err error
		if mode == "shipped" {
			offer, err = c.Check(t.Context(), "2.4.11")
		} else {
			offer, err = measuredCheck(t.Context(), c, "2.4.11", &http.Client{Transport: f, CheckRedirect: redirect})
		}
		c.Close()
		transport.CloseIdleConnections()
		valid := err == nil && offer != nil && offer.Release().Version == "2.4.12" && offer.Release().Authentic(key, target)
		fmt.Printf("HYBRID %s %s verified=%v elapsed=%d edge=%d github=%d err=%v\n", target, mode, valid, time.Since(start).Milliseconds(), f.primary.Load(), f.origin.Load(), err)
		if valid != (mode == "one-extra") {
			t.Fatal("unexpected", err)
		}
	}
}
