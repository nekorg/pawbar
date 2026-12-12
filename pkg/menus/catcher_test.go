package menus

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/codelif/outputs"
	"github.com/nekorg/katnip"
)

func testCatchers(t *testing.T, recycle time.Duration, spawn func(outputs.Monitor) (*katnip.Panel, error)) *Catchers {
	t.Helper()
	cs := NewCatchers(nil, func() {})
	cs.open = spawn
	// a stand-in catcher only waits to be stopped
	cs.drive = func(c *catcher, _ *katnip.Panel, _ catcherHooks) { <-c.quit }
	cs.monitors = func() ([]outputs.Monitor, error) { return testMonitors, nil }
	cs.SetRecycle(recycle)
	t.Cleanup(cs.Close)
	cs.SetOutputs([]string{"DP-1", "DP-2"})
	return cs
}

// snapshot is the live catchers, once every one is up
func (cs *Catchers) snapshot(t *testing.T) map[string]*catcher {
	t.Helper()
	var live map[string]*catcher
	waitFor(t, "catchers up", func() bool {
		cs.mu.Lock()
		defer cs.mu.Unlock()
		live = map[string]*catcher{}
		for name, c := range cs.live {
			select {
			case <-c.ready:
				live[name] = c
			default:
				return false
			}
		}
		return len(live) == 2 && len(cs.retiring) == 0
	})
	return live
}

func TestCatchersRecycleOnceMenusStayClosed(t *testing.T) {
	f := newFakeSpawner()
	cs := testCatchers(t, 50*time.Millisecond, f.panel)
	before := cs.snapshot(t)

	cs.Show(true)
	cs.Show(false)
	waitFor(t, "replacements", func() bool { return f.total() == 4 })
	after := cs.snapshot(t)
	for name, old := range before {
		if after[name] == old {
			t.Fatalf("%s kept its catcher", name)
		}
		<-old.done
	}
	// nothing covered the outputs since, so nothing to recycle
	time.Sleep(150 * time.Millisecond)
	if f.total() != 4 {
		t.Fatalf("recycled again: %d spawns", f.total())
	}
}

func TestCatchersStayWhileMenusKeepComing(t *testing.T) {
	f := newFakeSpawner()
	cs := testCatchers(t, 100*time.Millisecond, f.panel)
	cs.snapshot(t)
	for range 4 {
		cs.Show(true)
		cs.Show(false)
		time.Sleep(40 * time.Millisecond)
	}
	cs.Show(true)
	time.Sleep(200 * time.Millisecond)
	if f.total() != 2 {
		t.Fatalf("%d spawns, want the first 2 only", f.total())
	}
}

func TestCatchersNeverShownOrNotRecyclingStay(t *testing.T) {
	for _, recycle := range []time.Duration{0, 30 * time.Millisecond} {
		f := newFakeSpawner()
		cs := testCatchers(t, recycle, f.panel)
		cs.snapshot(t)
		if recycle == 0 {
			cs.Show(true)
		}
		cs.Show(false)
		time.Sleep(150 * time.Millisecond)
		if f.total() != 2 {
			t.Fatalf("recycle %v: %d spawns", recycle, f.total())
		}
	}
}

func TestCatchersKeepTheOldOneWhenTheNewOneFails(t *testing.T) {
	f := newFakeSpawner()
	var n atomic.Int32
	cs := testCatchers(t, 30*time.Millisecond, func(m outputs.Monitor) (*katnip.Panel, error) {
		if n.Add(1) > 2 {
			return nil, errors.New("no kitty")
		}
		return f.panel(m)
	})
	before := cs.snapshot(t)
	cs.Show(true)
	cs.Show(false)
	waitFor(t, "failed replacements", func() bool { return n.Load() == 4 })
	after := cs.snapshot(t)
	for name, old := range before {
		if after[name] != old {
			t.Fatalf("%s lost its catcher", name)
		}
	}
}

func TestCatchersStripDoesNotTriggerRecycle(t *testing.T) {
	f := newFakeSpawner()
	cs := testCatchers(t, 40*time.Millisecond, f.panel)
	cs.snapshot(t)

	cs.SetMode("DP-1", CatcherStrip)
	cs.SetMode("DP-1", CatcherParkedOverlay)
	cs.SetMode("DP-1", CatcherStrip)
	time.Sleep(150 * time.Millisecond)
	if f.total() != 2 {
		t.Fatalf("strip transitions recycled catchers: %d spawns", f.total())
	}

	// cover-overlay does grow the persist texture and recycles once back to strip
	cs.SetMode("DP-1", CatcherCoverOverlay)
	cs.SetMode("DP-1", CatcherStrip)
	waitFor(t, "recycle after overlay cover", func() bool { return f.total() == 4 })
}
