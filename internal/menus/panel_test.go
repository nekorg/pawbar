package menus

import (
	"slices"
	"testing"

	"github.com/codelif/outputs"
	"github.com/nekorg/pawbar/internal/menus/wire"
)

// issue #47: a portrait monitor left of two stacked ones
var stacked = []outputs.Monitor{
	{Name: "DP-2", X: 0, Y: 1235, ScaledWidth: 1080, ScaledHeight: 1920, Scale: 1},
	{Name: "HDMI-A-1", X: 1080, Y: 0, ScaledWidth: 2560, ScaledHeight: 1440, Scale: 1},
	{Name: "DP-1", X: 1080, Y: 1440, ScaledWidth: 2560, ScaledHeight: 1440, Scale: 1},
}

func withLayout(t *testing.T, mons []outputs.Monitor) {
	t.Helper()
	setLayout(mons)
	t.Cleanup(func() { setLayout(nil) })
}

func TestParkedPanelsAreOnNoMonitor(t *testing.T) {
	negative := slices.Clone(stacked)
	for i := range negative {
		negative[i].X -= 3000
	}
	wall := []outputs.Monitor{
		{Name: "a", X: 0, ScaledWidth: 1920},
		{Name: "b", X: 1920, ScaledWidth: 1920},
		{Name: "c", X: 3840, ScaledWidth: 5120},
	}
	for name, mons := range map[string][]outputs.Monitor{
		"stacked": stacked, "left of the origin": negative, "wall": wall,
	} {
		withLayout(t, mons)
		for _, mon := range mons {
			at := mon.X + parkX(mon)
			for _, m := range mons {
				if at < m.X+m.ScaledWidth {
					t.Errorf("%s: a panel of %s waits at x=%d, on %s", name, mon.Name, at, m.Name)
				}
			}
		}
	}
}

func TestParkXFollowsTheLayout(t *testing.T) {
	withLayout(t, stacked[:1])
	warmed := stacked[0]
	if got, want := parkX(warmed), 1080+offScreenMargin; got != want {
		t.Fatalf("alone: parkX = %d, want %d", got, want)
	}
	if !setLayout(stacked) {
		t.Fatal("two monitors came on the right and nothing has to move")
	}
	if got, want := parkX(warmed), 3640+offScreenMargin; got != want {
		t.Fatalf("with neighbours: parkX = %d, want %d", got, want)
	}
	if setLayout(stacked) {
		t.Fatal("the same layout again moved something")
	}
}

func TestLayoutChangeReparksIdlePanels(t *testing.T) {
	withLayout(t, nil)
	b, _ := testBroker(t, PoolSettings{Target: 1, Max: 1})
	cs := NewCatchers(nil, func() {})
	defer cs.Close()

	var sp *spare
	waitFor(t, "a warm spare", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		if q := b.idle["DP-1"]; len(q) == 1 {
			sp = q[0]
		}
		return sp != nil
	})
	// the one it gets when it is filed
	if m := <-sp.in; m.Type != wire.MsgHide {
		t.Fatalf("filed spare got %v, want MsgHide", m.Type)
	}

	parked, covering := newCatcher(), newCatcher()
	parked.mon, covering.mon = testMonitors[0], testMonitors[1]
	close(parked.done)
	close(covering.done)
	cs.live = map[string]*catcher{"DP-1": parked, "DP-2": covering}
	cs.modes["DP-2"] = CatcherCoverTop

	SetLayout(b, cs)
	if len(sp.in) != 0 || len(parked.state) != 0 {
		t.Fatal("reparked on the first look at the monitors")
	}

	moved := slices.Clone(testMonitors)
	moved[1].X = 2560
	b.mu.Lock()
	b.monitors = func() ([]outputs.Monitor, error) { return moved, nil }
	b.mu.Unlock()
	SetLayout(b, cs)
	if len(sp.in) != 1 {
		t.Error("the idle spare was not told to park again")
	}
	if len(parked.state) != 1 {
		t.Error("the parked catcher was not told to park again")
	}
	if len(covering.state) != 0 {
		t.Error("a catcher in use was moved")
	}

	// a lent panel has a menu on it
	<-sp.in
	c, err := b.Acquire("DP-1")
	if err != nil {
		t.Fatal(err)
	}
	b.Repark()
	if len(sp.in) != 0 {
		t.Error("a lent panel was told to park")
	}
	c.Release(true)
}
