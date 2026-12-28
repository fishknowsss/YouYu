package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"github.com/fishknowsss/YouYu/native/mygo/internal/update"
)

type permanentCheckError struct{ error }

func (permanentCheckError) Temporary() bool { return false }

func TestUpdateScheduleRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newUpdateSchedule()
		want := func(delay time.Duration, watch bool) {
			t.Helper()
			actual, observing, paused := p.next()
			if actual != delay || observing != watch || paused {
				t.Fatal(actual, observing, paused)
			}
		}
		want(30*time.Second, false)
		for _, d := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour, 3 * time.Hour} {
			p.complete(time.Now(), context.DeadlineExceeded)
			want(d, true)
			time.Sleep(d)
			if !p.claim() || p.claim() {
				t.Fatal("due check not reserved exactly once")
			}
		}
		start := time.Now()
		time.Sleep(time.Second)
		p.networkReady()
		p.complete(start, errors.New("transient"))
		want(2*time.Second, true)
		time.Sleep(2 * time.Second)
		if !p.claim() {
			t.Fatal("missed a recovery during a failed check")
		}
		p.complete(time.Now(), errors.New("transient"))
		p.networkReady()
		want(30*time.Second, true)
		time.Sleep(29 * time.Second)
		p.networkReady()
		want(time.Second, true)
		p.sleep(true)
		time.Sleep(2 * time.Second)
		if _, watch, paused := p.next(); watch || !paused || p.claim() {
			t.Fatal("attempted check while suspended")
		}
		p.sleep(false)
		if !p.claim() {
			t.Fatal("missed overdue check on wake")
		}
		p.complete(time.Now(), nil)
		p.networkReady()
		want(24*time.Hour, false)
		p.complete(time.Now(), permanentCheckError{errors.New("signature")})
		p.networkReady()
		want(24*time.Hour, false)
		p.complete(time.Now(), errWaitingForProxy)
		want(15*time.Minute, false)
		p.networkReady()
		want(2*time.Second, false)
	})
}

func TestManualPreemptsSilentCheck(t *testing.T) {
	resetUpdatesTestState(t)
	productVersion = "2.1.0"
	service.engine = makeIsolatedEngine(t)
	key, offer := makeSignedTestOffer(t, "2.1.2", 4096)
	updatePublicKey = key
	started := make(chan struct{})
	var calls atomic.Int32
	newUpdateClient = func(_, _ string, _ *biz.Service, _ bool) updateClient {
		return &fakeUpdateClient{checkFn: func(ctx context.Context, _ string) (*update.Offer, error) {
			switch calls.Add(1) {
			case 1:
				close(started)
				<-ctx.Done()
				return offer, nil // a late reply after cancellation must not be published
			case 2:
				return nil, nil
			default:
				t.Error("unexpected extra request")
				return nil, nil
			}
		}}
	}
	done := make(chan error, 1)
	go func() { done <- checkOrInstall(t.Context(), false, true) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("no automatic request")
	}
	ctx, stop := context.WithTimeout(t.Context(), 2*time.Second)
	defer stop()
	if err := manageUpdate(ctx, false); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("automatic check still running")
	}
	st := updateState()
	if st.Status != "not-available" || st.Revision != 2 || calls.Load() != 2 || updates.offer != nil {
		t.Fatal(st, calls.Load())
	}
	if delay, watch, _ := updateChecks.next(); delay < 23*time.Hour || watch {
		t.Fatal("successful manual check did not establish daily cadence")
	}
}

type observedCheckClient struct {
	fakeUpdateClient
	withdrawn string
	step      func(string)
	minimum   string
}

func (c *observedCheckClient) WithCheckObserver(step func(string)) *update.Client {
	c.step = step
	return nil
}
func (c *observedCheckClient) CheckAtLeast(ctx context.Context, current, minimum string) (*update.Offer, error) {
	c.minimum = minimum
	c.step("加速源 TLS")
	return c.Check(ctx, current)
}

func TestSilentUpdateFailurePreservesOffer(t *testing.T) {
	resetUpdatesTestState(t)
	productVersion = "2.1.0"
	service.engine = makeIsolatedEngine(t)
	updatePublicKey, updates.offer = makeSignedTestOffer(t, "2.1.2", 4096)
	setUpdate(desktopUpdateState{Status: "available", AvailableVersion: "2.1.2"})
	st := updateState()
	client := &observedCheckClient{}
	client.checkFn = func(context.Context, string) (*update.Offer, error) { return nil, context.DeadlineExceeded }
	newUpdateClient = func(_, _ string, _ *biz.Service, _ bool) updateClient { return client }
	if err := checkOrInstall(t.Context(), false, true); err != nil {
		t.Fatal(err)
	}
	if st != updateState() || updates.offer == nil || client.minimum != "2.1.2" {
		t.Fatal(updateState(), client.minimum)
	}
	if delay, watch, _ := updateChecks.next(); delay <= 0 || delay > time.Minute || !watch {
		t.Fatalf("no retry: %s %t", delay, watch)
	}
}

type retryableConfirmation struct{ error }

func (retryableConfirmation) RetryBeforeInstall() bool { return true }

func TestUpdateConfirmationRetry(t *testing.T) {
	resetUpdatesTestState(t)
	productVersion = "2.1.0"
	_, offer := makeSignedTestOffer(t, "2.1.2", 4096)
	for _, scenario := range []string{"recovered", "timeout", "cancel", "withdrawn", "signature", "persistent"} {
		t.Run(scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				calls := 0
				client := &observedCheckClient{}
				client.checkFn = func(attempt context.Context, current string) (*update.Offer, error) {
					calls++
					if current != productVersion || client.minimum != "2.1.2" {
						t.Fatal("lost release floor")
					}
					if calls == 1 {
						switch scenario {
						case "cancel":
							time.AfterFunc(time.Second, cancel)
						case "withdrawn":
							return nil, nil
						case "signature":
							return nil, permanentCheckError{errors.New("bad signature")}
						}
						return nil, retryableConfirmation{errors.New("timeout")}
					}
					switch scenario {
					case "timeout":
						<-attempt.Done()
						return nil, attempt.Err()
					case "persistent":
						return nil, retryableConfirmation{errors.New("still offline")}
					default:
						return offer, nil
					}
				}
				start := time.Now()
				got, err := confirmUpdateVersion(ctx, client, "2.1.2", nil)
				if (got == offer && err == nil) != (scenario == "recovered") {
					t.Fatal(got, err)
				}
				want := 2
				if scenario == "cancel" || scenario == "withdrawn" || scenario == "signature" {
					want = 1
				}
				if calls != want || time.Since(start) > 10*time.Second || scenario == "cancel" && !errors.Is(err, context.Canceled) {
					t.Fatal(calls, err, time.Since(start))
				}
			})
		})
	}
}

type authoritativeWithdrawal struct{ error }

func (authoritativeWithdrawal) Withdrawn() bool { return true }
func (authoritativeWithdrawal) Temporary() bool { return false }

func (c *observedCheckClient) RejectWithdrawn(v string) *update.Client { c.withdrawn = v; return nil }

func TestBackgroundWithdrawalClearsVisibleOffer(t *testing.T) {
	resetUpdatesTestState(t)
	productVersion = "2.1.0"
	service.engine = makeIsolatedEngine(t)
	key, offer := makeSignedTestOffer(t, "2.1.2", 4096)
	updatePublicKey, updates.offer = key, offer
	setUpdate(desktopUpdateState{Status: "available", AvailableVersion: "2.1.2"})
	client := &observedCheckClient{}
	client.checkFn = func(context.Context, string) (*update.Offer, error) {
		return nil, authoritativeWithdrawal{errors.New("withdrawn")}
	}
	newUpdateClient = func(_, _ string, _ *biz.Service, _ bool) updateClient { return client }
	if err := checkOrInstall(t.Context(), false, true); err != nil {
		t.Fatal(err)
	}
	st := updateState()
	if st.Status != "not-available" || st.AvailableVersion != "" || updates.offer != nil || updates.withdrawn != "2.1.2" {
		t.Fatal(st)
	}
	if err := manageUpdate(t.Context(), true); err == nil {
		t.Fatal("started withdrawn update")
	}
	client.checkFn = func(context.Context, string) (*update.Offer, error) {
		if client.withdrawn != "2.1.2" || client.minimum != "2.1.2" {
			t.Fatal("missing withdrawal guard")
		}
		return offer, nil
	}
	if err := manageUpdate(t.Context(), false); err != nil || updates.withdrawn != "" || updates.offer == nil {
		t.Fatal("authorized recovery", err)
	}
}

func TestUpdateTimerReleasesAndRecovers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newUpdateSchedule()
		stopped := make(chan struct{})
		defer close(stopped)
		var calls atomic.Int32
		var watching atomic.Bool
		go p.run(stopped, watching.Store, func() {
			switch calls.Add(1) {
			case 1:
				p.sleep(true)
			case 2:
				p.complete(time.Now(), errors.New("offline"))
			default:
				p.complete(time.Now(), nil)
			}
		})
		synctest.Wait()
		time.Sleep(30 * time.Second)
		synctest.Wait()
		if calls.Load() != 1 || watching.Load() {
			t.Fatal(calls.Load(), watching.Load())
		}
		p.sleep(false)
		synctest.Wait()
		if calls.Load() != 2 || !watching.Load() {
			t.Fatal("did not retry on wake", calls.Load(), watching.Load())
		}
		p.networkReady()
		p.networkReady()
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if calls.Load() != 3 || watching.Load() {
			t.Fatal("failed to coalesce recovery or release listener", calls.Load(), watching.Load())
		}
		p.networkReady()
		time.Sleep(23 * time.Hour)
		synctest.Wait()
		if calls.Load() != 3 {
			t.Fatal("early daily check")
		}
		time.Sleep(time.Hour)
		synctest.Wait()
		if calls.Load() != 4 {
			t.Fatal("missed daily check")
		}
	})
}
