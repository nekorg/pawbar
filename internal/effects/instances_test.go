package effects

import (
	"testing"
	"time"
)

func TestInstancesKeepSlotsAcrossFrames(t *testing.T) {
	set := stateSet()
	c := NewInstances(set)
	var s slots
	s.reset(16)
	now := time.Unix(100, 0)
	a, made, ok := c.Get("", "m")
	if !ok || !made || a.Start.IsZero() {
		t.Fatalf("first get: made %v ok %v start %v", made, ok, a.Start)
	}
	base, _ := s.fill(a.Params.Snapshot(), make([]byte, 3*stateBytes), now, true)
	for range 3 {
		b, made, _ := c.Get("", "m")
		if b != a || made {
			t.Fatal("same key made a new instance")
		}
		if got, _ := s.fill(b.Params.Snapshot(), make([]byte, 3*stateBytes), now, true); got != base {
			t.Fatalf("slots moved from %d to %d between frames", base, got)
		}
	}
	other, made, _ := c.Get("g1", "m")
	if other == a || !made {
		t.Fatal("another key shared the instance")
	}
	if got, _ := s.fill(other.Params.Snapshot(), make([]byte, 3*stateBytes), now, true); got == base {
		t.Fatal("another key shared the slots")
	}
	if _, _, ok := c.Get("", "nope"); ok {
		t.Fatal("unknown effect came back")
	}
	if _, _, ok := NewInstances(nil).Get("", "m"); ok {
		t.Fatal("nil set made an instance")
	}
}
