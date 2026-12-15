// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/codelif/outputs"
	"github.com/nekorg/katnip"
)

// fakeClock is read from the pool's goroutines while the test moves it
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func testBackoff(limit int) (*Backoff, *fakeClock) {
	clk := &fakeClock{t: time.Unix(1000, 0)}
	b := NewBackoff(time.Second, 4*time.Second, limit, time.Minute)
	b.now = clk.now
	return b, clk
}

var errRefused = errors.New("refused")

func TestBackoffWaitsLonger(t *testing.T) {
	b, clk := testBackoff(10)
	for _, wait := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 4 * time.Second} {
		b.failed("DP-1", errRefused)
		if b.allow("DP-1") {
			t.Fatalf("allowed right after a failure, wait %v", wait)
		}
		clk.add(wait - time.Millisecond)
		if b.allow("DP-1") {
			t.Fatalf("allowed before %v", wait)
		}
		clk.add(time.Millisecond)
		if !b.allow("DP-1") {
			t.Fatalf("still held after %v", wait)
		}
	}
	if !b.allow("DP-2") {
		t.Fatal("another output is held")
	}
}

func TestBackoffOneTickCountsOnce(t *testing.T) {
	b, clk := testBackoff(10)
	for range 3 {
		b.failed("DP-1", errRefused)
	}
	clk.add(time.Second)
	if !b.allow("DP-1") {
		t.Fatal("three failures in one go waited past the first step")
	}
}

func TestBackoffGivesUpUntilAPanelComesUp(t *testing.T) {
	b, clk := testBackoff(3)
	for range 3 {
		b.failed("DP-1", errRefused)
		clk.add(time.Hour)
	}
	if b.allow("DP-1") {
		t.Fatal("still starting panels after the limit")
	}
	// a click got one up: background starts resume, one more early death ends it
	b.started("DP-1")
	if !b.allow("DP-1") {
		t.Fatal("held after a panel came up")
	}
	b.ended("DP-1", time.Second, true)
	if b.allow("DP-1") {
		t.Fatal("a young death after giving up did not give up again")
	}
}

func TestBackoffEnded(t *testing.T) {
	b, _ := testBackoff(10)
	b.ended("DP-1", time.Second, false)
	if !b.allow("DP-1") {
		t.Fatal("a panel pawbar stopped counted as a failure")
	}
	b.ended("DP-1", time.Second, true)
	if b.allow("DP-1") {
		t.Fatal("a panel dying young did not count")
	}
	b.ended("DP-1", time.Minute, true)
	if !b.allow("DP-1") {
		t.Fatal("a panel that ran steady did not clear the count")
	}
}

func TestBackoffKeepAndReset(t *testing.T) {
	b, _ := testBackoff(10)
	b.failed("DP-1", errRefused)
	b.failed("DP-2", errRefused)
	b.Keep([]string{"DP-2"})
	if !b.allow("DP-1") || b.allow("DP-2") {
		t.Fatal("Keep forgot the wrong output")
	}
	b.Reset()
	if !b.allow("DP-2") {
		t.Fatal("Reset kept a failure")
	}
	var nilB *Backoff
	if !nilB.allow("DP-1") {
		t.Fatal("a nil Backoff held a start back")
	}
}

func TestPoolBacksOffAFailingKitty(t *testing.T) {
	var starts atomic.Int32
	b := NewPool(nil, PoolSettings{Target: 2, Max: 2})
	b.start = func(outputs.Monitor, string, uint64) (*spare, error) {
		starts.Add(1)
		return nil, errRefused
	}
	b.monitors = func() ([]outputs.Monitor, error) { return testMonitors[:1], nil }
	bo, clk := testBackoff(10)
	b.SetBackoff(bo)
	t.Cleanup(b.Close)

	b.SetOutputs([]string{"DP-1"})
	waitFor(t, "first warm", func() bool { return starts.Load() > 0 })
	first := starts.Load()
	for range 5 {
		b.SetOutputs([]string{"DP-1"})
		time.Sleep(2 * settleDelay)
	}
	if n := starts.Load(); n != first {
		t.Fatalf("warmed %d more times while backed off", n-first)
	}
	clk.add(time.Second)
	b.SetOutputs([]string{"DP-1"})
	waitFor(t, "retry once the wait is over", func() bool { return starts.Load() > first })
	if _, err := b.Acquire("DP-1"); err == nil {
		t.Fatal("acquired a panel from a kitty that refuses them")
	}
}

func TestCatchersBackOffAFailingKitty(t *testing.T) {
	var opens atomic.Int32
	cs := NewCatchers(nil, func() {})
	cs.open = func(outputs.Monitor) (*katnip.Panel, error) {
		opens.Add(1)
		return nil, errRefused
	}
	cs.drive = func(c *catcher, _ *katnip.Panel, _ catcherHooks) { <-c.quit }
	cs.monitors = func() ([]outputs.Monitor, error) { return testMonitors[:1], nil }
	bo, clk := testBackoff(10)
	cs.SetBackoff(bo)
	t.Cleanup(cs.Close)

	ticks := func() {
		for range 5 {
			cs.SetOutputs([]string{"DP-1"})
			time.Sleep(20 * time.Millisecond)
		}
	}
	ticks()
	if n := opens.Load(); n != 1 {
		t.Fatalf("opened %d catchers while backed off, want 1", n)
	}
	clk.add(time.Second)
	ticks()
	if n := opens.Load(); n != 2 {
		t.Fatalf("opened %d catchers after the wait, want 2", n)
	}
}
