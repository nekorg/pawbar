// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package bar

import (
	"math"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/draw/layout"
	"go.rockorager.dev/vaxis"
)

func TestPointerStateAsymmetricEaseAndSettle(t *testing.T) {
	var p pointerState
	p.configure(40*time.Millisecond, 80*time.Millisecond, 20*time.Millisecond)

	t0 := time.Now()
	hit := layout.Hit{Side: 0, Index: 1, Region: "a"}
	p.onMouse(vaxis.Mouse{EventType: vaxis.EventMotion}, hit, true, t0)

	// after one hoverInMs half-life (40ms), hover should be ~0.5
	moving := p.step(t0.Add(40 * time.Millisecond))
	if !moving {
		t.Fatal("expected still moving at 1 half-life")
	}
	hv, pr := p.easeFor(0, 1, "a")
	if math.Abs(float64(hv)-0.5) > 0.02 || pr != 0 {
		t.Fatalf("at 40ms: hover=%v press=%v, want ~0.5 / 0", hv, pr)
	}

	// press on the unit eases rapidly (half-life 20ms)
	p.onMouse(vaxis.Mouse{EventType: vaxis.EventPress, Button: vaxis.MouseLeftButton}, hit, true, t0.Add(40*time.Millisecond))
	p.step(t0.Add(60 * time.Millisecond))
	_, pr = p.easeFor(0, 1, "a")
	if math.Abs(float64(pr)-0.5) > 0.02 {
		t.Fatalf("at +20ms press: press=%v, want ~0.5", pr)
	}

	// hover settles to 1.0 and stops ticking (0% idle CPU)
	p.onMouse(vaxis.Mouse{EventType: vaxis.EventRelease, Button: vaxis.MouseLeftButton}, hit, true, t0.Add(60*time.Millisecond))
	still := p.step(t0.Add(2 * time.Second))
	if still {
		t.Fatal("expected settled after 2s")
	}
	hv, pr = p.easeFor(0, 1, "a")
	if hv != 1 || pr != 0 {
		t.Fatalf("settled hover=%v press=%v, want 1 / 0", hv, pr)
	}

	// leave eases out slower (80ms half-life -> ~0.5 at +80ms)
	tLeave := t0.Add(2 * time.Second)
	p.onLeave(tLeave)
	if !p.step(tLeave.Add(80 * time.Millisecond)) {
		t.Fatal("expected moving during hover-out")
	}
	hv, _ = p.easeFor(0, 1, "a")
	if math.Abs(float64(hv)-0.5) > 0.02 {
		t.Fatalf("hover-out at 80ms: hover=%v, want ~0.5", hv)
	}

	// after settling to 0, entry is pruned from map
	if p.step(tLeave.Add(3 * time.Second)) {
		t.Fatal("expected hover-out settled after 3s")
	}
	if len(p.eased) != 0 {
		t.Fatalf("expected pruned map, got %d entries", len(p.eased))
	}
}
