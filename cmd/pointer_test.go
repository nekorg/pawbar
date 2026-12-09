// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/tui"
	"go.rockorager.dev/vaxis"
)

func TestPointerStateHoverPressAndSince(t *testing.T) {
	var p pointerState
	t0 := time.Unix(100, 0)
	h0 := tui.Hit{Side: 2, Index: 1}
	h1 := tui.Hit{Side: 2, Index: 2}

	// untouched non-trigger effect counts from handle creation (triggerStart)
	st, since := p.stateFor(2, 1, "", t0, false, t0.Add(2*time.Second))
	if st != 0 || since != 2*time.Second {
		t.Fatalf("initial: state=%d since=%v", st, since)
	}

	// hover enters h0 at t0+3s: sets Hover and resets non-trigger since
	t1 := t0.Add(3 * time.Second)
	if !p.onMouse(vaxis.Mouse{EventType: vaxis.EventMotion}, h0, true, t1) {
		t.Fatal("hover enter did not report change")
	}
	if p.onMouse(vaxis.Mouse{EventType: vaxis.EventMotion}, h0, true, t1.Add(time.Second)) {
		t.Fatal("same-slot motion reported change")
	}
	st, since = p.stateFor(2, 1, "", t0, false, t1.Add(500*time.Millisecond))
	if st != effects.Hover || since != 500*time.Millisecond {
		t.Fatalf("hovered: state=%d since=%v", st, since)
	}

	// scroll wheel does not set Press
	t2 := t1.Add(time.Second)
	if p.onMouse(vaxis.Mouse{EventType: vaxis.EventPress, Button: vaxis.MouseWheelUp}, h0, true, t2) {
		t.Fatal("scroll should not change state")
	}

	// left press sets Press and resets since
	t3 := t2.Add(time.Second)
	if !p.onMouse(vaxis.Mouse{EventType: vaxis.EventPress, Button: vaxis.MouseLeftButton}, h0, true, t3) {
		t.Fatal("left press did not report change")
	}
	st, since = p.stateFor(2, 1, "", t0, false, t3.Add(200*time.Millisecond))
	if st != effects.Hover|effects.Press || since != 200*time.Millisecond {
		t.Fatalf("pressed: state=%d since=%v", st, since)
	}

	// trigger effects always count from Trigger(), ignoring hover/press timestamps
	trigAt := t3.Add(50 * time.Millisecond)
	st, since = p.stateFor(2, 1, "", trigAt, true, t3.Add(200*time.Millisecond))
	if st != effects.Hover|effects.Press || since != 150*time.Millisecond {
		t.Fatalf("trigger: state=%d since=%v", st, since)
	}

	// a newer Trigger() on a non-trigger effect also resets since
	st, since = p.stateFor(2, 1, "", trigAt, false, t3.Add(200*time.Millisecond))
	if since != 150*time.Millisecond {
		t.Fatalf("non-trigger after Trigger(): since=%v, want 150ms", since)
	}

	// moving to another slot cancels Press on h0 and hovers h1
	t4 := t3.Add(time.Second)
	if !p.onMouse(vaxis.Mouse{EventType: vaxis.EventMotion}, h1, true, t4) {
		t.Fatal("move to h1 did not report change")
	}
	st0, since0 := p.stateFor(2, 1, "", t0, false, t4.Add(100*time.Millisecond))
	st1, since1 := p.stateFor(2, 2, "", t0, false, t4.Add(100*time.Millisecond))
	if st0 != 0 || since0 != 100*time.Millisecond || st1 != effects.Hover || since1 != 100*time.Millisecond {
		t.Fatalf("after move: h0=(%d,%v) h1=(%d,%v)", st0, since0, st1, since1)
	}

	// press on h1 then release clears Press while keeping Hover
	t5 := t4.Add(time.Second)
	p.onMouse(vaxis.Mouse{EventType: vaxis.EventPress, Button: vaxis.MouseRightButton}, h1, true, t5)
	t6 := t5.Add(300 * time.Millisecond)
	if !p.onMouse(vaxis.Mouse{EventType: vaxis.EventRelease, Button: vaxis.MouseRightButton}, h1, true, t6) {
		t.Fatal("release did not report change")
	}
	st1, since1 = p.stateFor(2, 2, "", t0, false, t6.Add(50*time.Millisecond))
	if st1 != effects.Hover || since1 != 50*time.Millisecond {
		t.Fatalf("after release: state=%d since=%v", st1, since1)
	}

	// leaving bar clears hover and press
	t7 := t6.Add(time.Second)
	p.onMouse(vaxis.Mouse{EventType: vaxis.EventPress, Button: vaxis.MouseMiddleButton}, h1, true, t7)
	t8 := t7.Add(100 * time.Millisecond)
	if !p.onLeave(t8) {
		t.Fatal("onLeave did not report change")
	}
	if p.onLeave(t8.Add(time.Second)) {
		t.Fatal("second onLeave reported change")
	}
	st1, since1 = p.stateFor(2, 2, "", t0, false, t8.Add(25*time.Millisecond))
	if st1 != 0 || since1 != 25*time.Millisecond {
		t.Fatalf("after leave: state=%d since=%v", st1, since1)
	}
}

func TestPointerStateTracksRegionsIndependently(t *testing.T) {
	var p pointerState
	t0 := time.Unix(200, 0)
	r0 := tui.Hit{Side: 2, Index: 0, Region: "0"}
	r1 := tui.Hit{Side: 2, Index: 0, Region: "1"}

	if !p.onMouse(vaxis.Mouse{EventType: vaxis.EventPress, Button: vaxis.MouseLeftButton}, r0, true, t0) {
		t.Fatal("press on region 0 did not report change")
	}
	st0, _ := p.stateFor(2, 0, "0", t0, false, t0.Add(10*time.Millisecond))
	st1, _ := p.stateFor(2, 0, "1", t0, false, t0.Add(10*time.Millisecond))
	if st0 != effects.Hover|effects.Press || st1 != 0 {
		t.Fatalf("press r0: r0=%d r1=%d", st0, st1)
	}

	// moving from region 0 to region 1 drops Hover+Press on 0 and hovers 1
	t1 := t0.Add(50 * time.Millisecond)
	if !p.onMouse(vaxis.Mouse{EventType: vaxis.EventMotion}, r1, true, t1) {
		t.Fatal("move to region 1 did not report change")
	}
	st0, _ = p.stateFor(2, 0, "0", t0, false, t1.Add(10*time.Millisecond))
	st1, _ = p.stateFor(2, 0, "1", t0, false, t1.Add(10*time.Millisecond))
	if st0 != 0 || st1 != effects.Hover {
		t.Fatalf("after region switch: r0=%d r1=%d", st0, st1)
	}
}
