package bar

import (
	"slices"
	"testing"
	"time"
)

func TestClicks(t *testing.T) {
	a := clickTarget{slot: true, idx: 1}
	b := clickTarget{slot: true, idx: 2}
	ms := func(n int) time.Time { return time.Unix(0, 0).Add(time.Duration(n) * time.Millisecond) }
	type step struct {
		at    int
		kind  string // press, release, tick
		count int
		on    clickTarget
		off   bool // release over nothing
		binds clickBinds
		want  []string
	}
	none := clickBinds{}
	dbl := clickBinds{double: true}
	tri := clickBinds{triple: true}
	both := clickBinds{double: true, triple: true}
	cases := []struct {
		name  string
		steps []step
	}{
		{"single fires on release", []step{
			{at: 0, kind: "press", count: 1, on: a, binds: none},
			{at: 80, kind: "release", on: a, want: []string{"left"}},
		}},
		{"no counting terminal", []step{
			{at: 0, kind: "press", on: a, binds: both},
			{at: 80, kind: "release", on: a, want: []string{"left"}},
		}},
		{"drag off cancels", []step{
			{at: 0, kind: "press", count: 1, on: a, binds: none},
			{at: 80, kind: "release", on: b},
		}},
		{"release over nothing cancels", []step{
			{at: 0, kind: "press", count: 1, on: a, binds: none},
			{at: 80, kind: "release", on: a, off: true},
		}},
		{"single waits for the interval from its press", []step{
			{at: 0, kind: "press", count: 1, on: a, binds: dbl},
			{at: 80, kind: "release", on: a},
			{at: 399, kind: "tick"},
			{at: 400, kind: "tick", want: []string{"left"}},
		}},
		{"long press fires on release", []step{
			{at: 0, kind: "press", count: 1, on: a, binds: dbl},
			{at: 700, kind: "release", on: a, want: []string{"left"}},
		}},
		{"double fires on second press, single never", []step{
			{at: 0, kind: "press", count: 1, on: a, binds: dbl},
			{at: 80, kind: "release", on: a},
			{at: 200, kind: "press", count: 2, on: a, binds: dbl, want: []string{"double-left"}},
			{at: 260, kind: "release", on: a},
			{at: 1000, kind: "tick"},
		}},
		{"triple bound: double waits, triple replaces it", []step{
			{at: 0, kind: "press", count: 1, on: a, binds: both},
			{at: 60, kind: "release", on: a},
			{at: 150, kind: "press", count: 2, on: a, binds: both},
			{at: 210, kind: "release", on: a},
			{at: 300, kind: "press", count: 3, on: a, binds: both, want: []string{"triple-left"}},
			{at: 360, kind: "release", on: a},
			{at: 2000, kind: "tick"},
		}},
		{"triple bound: double fires after its interval", []step{
			{at: 0, kind: "press", count: 1, on: a, binds: both},
			{at: 60, kind: "release", on: a},
			{at: 150, kind: "press", count: 2, on: a, binds: both},
			{at: 210, kind: "release", on: a},
			{at: 549, kind: "tick"},
			{at: 550, kind: "tick", want: []string{"double-left"}},
		}},
		{"only triple bound: a double does nothing", []step{
			{at: 0, kind: "press", count: 1, on: a, binds: tri},
			{at: 60, kind: "release", on: a},
			{at: 150, kind: "press", count: 2, on: a, binds: tri},
			{at: 210, kind: "release", on: a},
			{at: 2000, kind: "tick"},
		}},
		{"press elsewhere flushes the waiting single", []step{
			{at: 0, kind: "press", count: 1, on: a, binds: dbl},
			{at: 60, kind: "release", on: a},
			{at: 150, kind: "press", count: 1, on: b, binds: none, want: []string{"left"}},
			{at: 200, kind: "release", on: b, want: []string{"left"}},
		}},
		{"double click without double bindings is two singles", []step{
			{at: 0, kind: "press", count: 1, on: a, binds: none},
			{at: 60, kind: "release", on: a, want: []string{"left"}},
			{at: 150, kind: "press", count: 2, on: a, binds: none},
			{at: 200, kind: "release", on: a, want: []string{"left"}},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := clicks{interval: 400 * time.Millisecond}
			for i, s := range tc.steps {
				var got []clickFire
				switch s.kind {
				case "press":
					got = c.press("left", s.count, s.on, s.binds, 0, 0, ms(s.at))
				case "release":
					got = c.release("left", s.on, !s.off, ms(s.at))
				case "tick":
					got = c.due(ms(s.at))
				}
				var keys []string
				for _, f := range got {
					keys = append(keys, f.key)
				}
				if !slices.Equal(keys, s.want) {
					t.Fatalf("step %d (%s at %dms): fired %v, want %v", i, s.kind, s.at, keys, s.want)
				}
			}
		})
	}
}
