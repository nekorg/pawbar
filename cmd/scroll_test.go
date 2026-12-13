package cmd

import (
	"testing"
	"time"

	"go.rockorager.dev/vaxis"
)

func TestScrolls(t *testing.T) {
	a := clickTarget{slot: true, idx: 1}
	px := func(dy int, ph vaxis.ScrollPhase) vaxis.Scroll {
		return vaxis.Scroll{DY: dy, Unit: vaxis.ScrollUnitPixel, Source: vaxis.ScrollSourceFinger, Phase: ph}
	}
	s := scrolls{smooth: true, step: 60}

	// 60 logical px at scale 2 is 120 kitty px: a step, in fifths
	var steps float64
	whole := 0
	for range 5 {
		for _, o := range s.feed(px(24, vaxis.ScrollPhaseChanged), a, 2) {
			if o.btn != "scroll-down" {
				t.Fatalf("btn %q", o.btn)
			}
			steps += o.steps
			whole += o.whole
		}
	}
	if steps < 0.999 || steps > 1.001 || whole != 1 {
		t.Fatalf("steps %v whole %d, want 1 and 1", steps, whole)
	}

	// turning around drops what built up the other way
	s.feed(px(60, vaxis.ScrollPhaseChanged), a, 2)
	out := s.feed(px(-72, vaxis.ScrollPhaseChanged), a, 2)
	if len(out) != 1 || out[0].btn != "scroll-up" || out[0].whole != 0 {
		t.Fatalf("after turning: %+v", out)
	}

	// a new gesture starts from nothing
	s.feed(px(-100, vaxis.ScrollPhaseChanged), a, 2)
	if out := s.feed(px(-30, vaxis.ScrollPhaseBegan), a, 2); out[0].whole != 0 {
		t.Fatalf("new gesture kept the old part: %+v", out)
	}

	// momentum is dropped unless asked for
	m := px(500, vaxis.ScrollPhaseChanged)
	m.Momentum = true
	if out := s.feed(m, a, 2); out != nil {
		t.Fatalf("momentum got through: %+v", out)
	}

	// a wheel click is a step, smooth off hands out no fractions
	s = scrolls{smooth: false, step: 60}
	out = s.feed(vaxis.Scroll{DY: -120, Unit: vaxis.ScrollUnitWheel}, a, 2)
	if len(out) != 1 || out[0] != (scrollOut{btn: "scroll-up", whole: 1}) {
		t.Fatalf("wheel: %+v", out)
	}
	if out := s.feed(vaxis.Scroll{DX: 30, Unit: vaxis.ScrollUnitWheel}, a, 1); out != nil {
		t.Fatalf("a quarter click with smooth off: %+v", out)
	}
}

func TestScrollAcceleration(t *testing.T) {
	a := clickTarget{slot: true, idx: 1}
	// a swipe of 8 reports 8ms apart, d px each at scale 1
	swipe := func(s *scrolls, d int) float64 {
		var total float64
		for i := range 8 {
			ph := vaxis.ScrollPhaseChanged
			if i == 0 {
				ph = vaxis.ScrollPhaseBegan
			}
			ev := vaxis.Scroll{DY: d, Unit: vaxis.ScrollUnitPixel, Source: vaxis.ScrollSourceFinger, Phase: ph, Time: time.Duration(i*8) * time.Millisecond}
			for _, o := range s.feed(ev, a, 1) {
				total += o.steps
			}
		}
		return total
	}
	flat := scrolls{smooth: true, step: 60}
	acc := scrolls{smooth: true, step: 60, accel: 1}

	// 2px per 8ms is 250px/s: barely touched
	if f, g := swipe(&flat, 2), swipe(&acc, 2); g/f > 1.15 {
		t.Fatalf("slow swipe gained %.2fx", g/f)
	}
	// 16px per 8ms is 2000px/s: 1 + 2^1.5, after the first report
	if f, g := swipe(&flat, 16), swipe(&acc, 16); g/f < 3 {
		t.Fatalf("fast swipe gained only %.2fx", g/f)
	}
	// wheels are never accelerated
	w := vaxis.Scroll{DY: 120, Unit: vaxis.ScrollUnitWheel, Source: vaxis.ScrollSourceWheel}
	for i := range 5 {
		w.Time = time.Duration(i) * time.Millisecond
		if out := acc.feed(w, a, 1); out[0].steps != 1 {
			t.Fatalf("wheel accelerated: %+v", out)
		}
	}
}
