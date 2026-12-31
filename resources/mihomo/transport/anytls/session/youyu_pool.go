// SPDX-License-Identifier: GPL-3.0-only
package session

import (
	"container/list"
	"context"
	"io"
	"math"
	"time"

	"github.com/metacubex/mihomo/log"
)

type freshSessionKey struct{}

// A delay probe must establish its own upstream connection even when an
// existing session can still serve streams.
func WithFreshSession(ctx context.Context) context.Context {
	return context.WithValue(ctx, freshSessionKey{}, true)
}

type pendingDial struct {
	ctx    context.Context
	cancel context.CancelFunc
	ready  *Session
}

func (c *Client) acquire(ctx context.Context, fresh bool) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var entry *list.Element
	var w pendingDial
	if !fresh {
		c.idleSessionLock.Lock()
		if s := c.getIdleSessionLocked(); s != nil {
			c.idleSessionLock.Unlock()
			log.Debugln("[AnyTLS] reused idle session")
			return s, nil
		}
		entry = c.pending.PushBack(&w)
	}
	dial, cancel := context.WithCancel(ctx)
	if !fresh {
		w.ctx, w.cancel = dial, cancel
		c.idleSessionLock.Unlock()
	}
	stop := context.AfterFunc(c.die, cancel)
	s, err := c.createSession(dial)
	stop()
	cancel()
	if !fresh {
		c.idleSessionLock.Lock()
		c.pending.Remove(entry)
		c.idleSessionLock.Unlock()
	}
	if w.ready != nil {
		if s == nil && ctx.Err() == nil && c.die.Err() == nil {
			log.Debugln("[AnyTLS] reused returned session")
			return w.ready, nil
		}
		c.recycle(w.ready)
	}
	if s != nil && (c.die.Err() != nil || ctx.Err() != nil) {
		s.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, io.ErrClosedPipe
	}
	return s, err
}

// Reserve the returned session for exactly one pending dial. Only its
// private dial context is canceled, never the caller or a live stream.
func (c *Client) recycle(s *Session) {
	c.idleSessionLock.Lock()
	defer c.idleSessionLock.Unlock()
	if s.IsClosed() || c.die.Err() != nil {
		return
	}
	for c.pending.Len() > 0 {
		w := c.pending.Remove(c.pending.Front()).(*pendingDial)
		if w.ctx.Err() == nil {
			w.ready = s
			w.cancel()
			return
		}
	}
	s.idleSince = time.Now()
	c.idleSession.Insert(math.MaxUint64-s.seq, s)
}
