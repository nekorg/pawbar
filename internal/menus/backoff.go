// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"slices"
	"sync"
	"time"

	"github.com/nekorg/pawbar/internal/logging"
)

// Backoff spaces out panel starts on an output whose panels keep failing,
// kitty refusing them or them dying young. the pool and the catchers share
// one, they fail for the same reasons. a nil Backoff never holds anything
// back.
type Backoff struct {
	base, max, steady time.Duration
	limit             int

	mu    sync.Mutex
	outs  map[string]*outBackoff
	now   func() time.Time
	retry func(wait time.Duration)
}

type outBackoff struct {
	fails   int
	retryAt time.Time
}

// NewBackoff waits base after the first failure, doubling up to max, and
// stops starting panels in the background after limit failures. a panel that
// lives for steady clears the count.
func NewBackoff(base, max time.Duration, limit int, steady time.Duration) *Backoff {
	return &Backoff{base: base, max: max, steady: steady, limit: limit, outs: make(map[string]*outBackoff), now: time.Now}
}

// OnRetry sets what hears that panels are missing, and how long until starting
// them is allowed again. nothing here retries by itself. fn must not block.
func (b *Backoff) OnRetry(fn func(wait time.Duration)) {
	b.mu.Lock()
	b.retry = fn
	b.mu.Unlock()
}

// missing is called with b.mu held.
func (b *Backoff) missing(wait time.Duration) {
	if b.retry != nil {
		b.retry(max(wait, 0))
	}
}

// allow reports whether a background start on output may go ahead.
func (b *Backoff) allow(output string) bool {
	if b == nil {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.outs[output]
	return s == nil || s.fails < b.limit && !b.now().Before(s.retryAt)
}

// failed records a panel on output that would not start or died young.
func (b *Backoff) failed(output string, err error) {
	if b == nil {
		logging.Log.Warn().Msgf("menus: %s: %v", output, err)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.outs[output]
	if s == nil {
		s = &outBackoff{}
		b.outs[output] = s
	}
	now := b.now()
	// the spares and the catcher all fail on the same tick, that is one attempt
	if now.Before(s.retryAt) || s.fails >= b.limit {
		logging.Log.Debug().Msgf("menus: %s: %v", output, err)
		if s.fails < b.limit {
			b.missing(s.retryAt.Sub(now))
		}
		return
	}
	s.fails++
	if s.fails >= b.limit {
		logging.Log.Error().Msgf("menus: %s: giving up on menu panels after %d failures, plug the monitor back in or edit the config to retry: %v", output, s.fails, err)
		return
	}
	wait := min(b.base<<(s.fails-1), b.max)
	s.retryAt = now.Add(wait)
	b.missing(wait)
	if s.fails == 1 {
		logging.Log.Warn().Msgf("menus: %s: %v", output, err)
		return
	}
	logging.Log.Debug().Msgf("menus: %s: %v (failure %d, retrying in %v)", output, err, s.fails, wait)
}

// started records a panel that came up. it lifts the wait, a click got
// through, but the count stays until the panel proves itself, so one that
// dies young puts it straight back.
func (b *Backoff) started(output string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if s := b.outs[output]; s != nil {
		s.retryAt = time.Time{}
		s.fails = min(s.fails, b.limit-1)
	}
}

// ended records a panel on output that went after lived. own is whether it
// went on its own rather than being stopped.
func (b *Backoff) ended(output string, lived time.Duration, own bool) {
	if b == nil {
		return
	}
	if lived >= b.steady {
		b.mu.Lock()
		delete(b.outs, output)
		if own {
			b.missing(0)
		}
		b.mu.Unlock()
		return
	}
	if own {
		b.failed(output, errDiedYoung(lived))
	}
}

// Keep forgets every output not in names: a monitor that comes back starts
// clean.
func (b *Backoff) Keep(names []string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for name := range b.outs {
		if !slices.Contains(names, name) {
			delete(b.outs, name)
		}
	}
}

// Reset forgets every failure, for a config change.
func (b *Backoff) Reset() {
	if b == nil {
		return
	}
	b.mu.Lock()
	clear(b.outs)
	b.missing(0)
	b.mu.Unlock()
}

type errDiedYoung time.Duration

func (e errDiedYoung) Error() string {
	return "a menu panel died " + time.Duration(e).Round(time.Millisecond).String() + " after starting"
}
