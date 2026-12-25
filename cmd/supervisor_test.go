package cmd

import (
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/rs/zerolog"
)

// fakeSupervisor drives the reconcile loop without a compositor or kitty:
// listOutputs reports whatever the test plugged in, and startPanel records
// spawns instead of executing anything.
type fakeSupervisor struct {
	*supervisor
	connected []string
	listErr   error
	startErr  error
	spawned   []string
}

func newFake(t *testing.T, sel config.OutputSel, connected ...string) *fakeSupervisor {
	t.Helper()
	f := &fakeSupervisor{
		// the fake has no kitty, so no host and no desk either
		supervisor: newSupervisor(zerolog.New(io.Discard), sel, nil, &config.File{}, nil),
		connected:  connected,
	}
	f.listOutputs = func() ([]string, error) {
		if f.listErr != nil {
			return nil, f.listErr
		}
		return f.connected, nil
	}
	f.startPanel = func(name string) (*barPanel, error) {
		if f.startErr != nil {
			return nil, f.startErr
		}
		f.spawned = append(f.spawned, name)
		return &barPanel{startedAt: time.Now(), done: make(chan struct{})}, nil
	}
	return f
}

func (f *fakeSupervisor) runningNames() []string {
	names := make([]string, 0, len(f.running))
	for name := range f.running {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// crash simulates a panel dying on its own.
func (f *fakeSupervisor) crash(output string) {
	bp := f.running[output]
	if bp == nil {
		return
	}
	close(bp.done)
	f.handleExit(panelExit{output: output, bp: bp, err: errors.New("boom")})
}

func equal(a, b []string) bool { return slices.Equal(a, b) }

func TestReconcileOnePanelPerSelectedOutput(t *testing.T) {
	f := newFake(t, config.OutputSel{All: true}, "eDP-1", "HDMI-A-1")
	f.reconcile()
	if got := f.runningNames(); !equal(got, []string{"HDMI-A-1", "eDP-1"}) {
		t.Fatalf("running = %v, want a bar on each monitor", got)
	}

	// Reconciling again must not stack a second bar on either.
	f.reconcile()
	if len(f.spawned) != 2 {
		t.Errorf("spawned = %v, want one spawn per output", f.spawned)
	}
}

func TestReconcileHonoursSelection(t *testing.T) {
	f := newFake(t, config.OutputSel{Names: []string{"eDP-1"}}, "eDP-1", "HDMI-A-1")
	f.reconcile()
	if got := f.runningNames(); !equal(got, []string{"eDP-1"}) {
		t.Fatalf("running = %v, want only the selected output", got)
	}

	// Widening the selection covers the other monitor without touching
	// the bar that was already up.
	f.sel = config.OutputSel{All: true}
	f.reconcile()
	if got := f.runningNames(); !equal(got, []string{"HDMI-A-1", "eDP-1"}) {
		t.Fatalf("running = %v, want both", got)
	}
	if got := f.spawned; !equal(got, []string{"eDP-1", "HDMI-A-1"}) {
		t.Errorf("spawned = %v, want the first bar left alone", got)
	}

	// Narrowing it again stops the bar that lost its place.
	f.sel = config.OutputSel{Names: []string{"eDP-1"}}
	f.reconcile()
	if got := f.runningNames(); !equal(got, []string{"eDP-1"}) {
		t.Fatalf("running = %v, want the deselected bar stopped", got)
	}
}

func TestUnplugAndReplug(t *testing.T) {
	f := newFake(t, config.OutputSel{All: true}, "eDP-1", "HDMI-A-1")
	f.reconcile()

	f.connected = []string{"eDP-1"}
	f.reconcile()
	if got := f.runningNames(); !equal(got, []string{"eDP-1"}) {
		t.Fatalf("running = %v, want the unplugged monitor's bar gone", got)
	}
	// The disconnected panel's exit must not be counted against it.
	if f.fails["HDMI-A-1"] != 0 {
		t.Errorf("fails = %d, want the unplug not to count as a failure", f.fails["HDMI-A-1"])
	}

	f.connected = []string{"eDP-1", "HDMI-A-1"}
	f.reconcile()
	if got := f.runningNames(); !equal(got, []string{"HDMI-A-1", "eDP-1"}) {
		t.Fatalf("running = %v, want the bar back when the monitor returns", got)
	}
}

func TestStoppedPanelExitIsNotAFailure(t *testing.T) {
	f := newFake(t, config.OutputSel{All: true}, "eDP-1", "HDMI-A-1")
	f.reconcile()
	bp := f.running["HDMI-A-1"]

	f.connected = []string{"eDP-1"}
	f.reconcile()
	// The exit event arrives after the supervisor already stopped it.
	f.handleExit(panelExit{output: "HDMI-A-1", bp: bp, err: nil})

	if f.fails["HDMI-A-1"] != 0 || len(f.retryAt) != 0 {
		t.Errorf("a supervisor-initiated stop was counted as a failure: fails=%v retryAt=%v", f.fails, f.retryAt)
	}
}

func TestCrashRespawnsAfterBackoff(t *testing.T) {
	f := newFake(t, config.OutputSel{All: true}, "eDP-1")
	f.reconcile()
	f.crash("eDP-1")

	f.reconcile()
	if len(f.running) != 0 {
		t.Fatalf("respawned inside the backoff window")
	}
	f.retryAt["eDP-1"] = time.Now().Add(-time.Second)
	f.reconcile()
	if got := f.runningNames(); !equal(got, []string{"eDP-1"}) {
		t.Fatalf("running = %v, want the bar back after the backoff", got)
	}
}

func TestCrashLoopGivesUp(t *testing.T) {
	f := newFake(t, config.OutputSel{All: true}, "eDP-1")
	for range maxFails + 2 {
		f.reconcile()
		f.crash("eDP-1")
		f.retryAt["eDP-1"] = time.Now().Add(-time.Second)
	}
	if len(f.spawned) > maxFails {
		t.Fatalf("spawned %d times, want at most %d before giving up", len(f.spawned), maxFails)
	}

	// A monitor coming back is a fresh start.
	f.connected = nil
	f.reconcile()
	f.connected = []string{"eDP-1"}
	f.reconcile()
	if got := f.runningNames(); !equal(got, []string{"eDP-1"}) {
		t.Fatalf("running = %v, want hotplug to reset the give-up state", got)
	}
}

func TestFallbackToUnpinnedBarWithoutMonitorList(t *testing.T) {
	f := newFake(t, config.OutputSel{All: true}, "eDP-1")
	f.listErr = errors.New("no wayland")

	for range fallbackAfter - 1 {
		f.reconcile()
		if len(f.running) != 0 {
			t.Fatalf("fell back after a single failed query")
		}
	}
	f.reconcile()
	if got := f.runningNames(); !equal(got, []string{unpinned}) {
		t.Fatalf("running = %v, want one unpinned bar", got)
	}

	// Once monitors can be listed again, the pinned bars take over.
	f.listErr = nil
	f.reconcile()
	if got := f.runningNames(); !equal(got, []string{"eDP-1"}) {
		t.Fatalf("running = %v, want the pinned bar to replace the fallback", got)
	}
}

func TestStartFailureBacksOff(t *testing.T) {
	f := newFake(t, config.OutputSel{All: true}, "eDP-1")
	f.startErr = errors.New("kitty missing")
	f.reconcile()
	if len(f.running) != 0 {
		t.Fatalf("a failed start must not register a panel")
	}
	if f.fails["eDP-1"] != 1 || f.retryAt["eDP-1"].IsZero() {
		t.Errorf("failed start not backed off: fails=%v retryAt=%v", f.fails, f.retryAt)
	}
}

func TestOutputFlagSelection(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{nil, "<nil>"},
		{[]string{"--output", "eDP-1"}, "[eDP-1]"},
		{[]string{"--output", "eDP-1,HDMI-A-1"}, "[eDP-1, HDMI-A-1]"},
		{[]string{"--output", "eDP-1", "--output", "HDMI-A-1"}, "[eDP-1, HDMI-A-1]"},
		{[]string{"--output", "all"}, "all"},
		{[]string{"--output", "none"}, "none"},
		{[]string{"run", "--output=eDP-1"}, "[eDP-1]"},
	}
	for _, c := range cases {
		var cl cli
		if _, err := newParser(&cl, io.Discard, io.Discard).Parse(c.args); err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		got := "<nil>"
		if sel := outputList(cl.Run.Output).sel(); sel != nil {
			got = sel.String()
		}
		if got != c.want {
			t.Errorf("--output %v = %s, want %s", c.args, got, c.want)
		}
	}
}

func TestExitWithoutMonitors(t *testing.T) {
	f := newFake(t, config.OutputSel{All: true})
	f.exitWithoutMonitors = true
	f.reconcile()
	if !f.quit {
		t.Fatal("no monitors and --exit-without-monitors, want the run to end")
	}
}

func TestWaitsForMonitorsByDefault(t *testing.T) {
	f := newFake(t, config.OutputSel{All: true})
	f.reconcile()
	if f.quit {
		t.Fatal("no monitors, want pawbar to wait for one to appear")
	}
}

// A deselected output is not a missing monitor: the config asked for no bars
// and can ask for one again on the next reload.
func TestExitWithoutMonitorsIgnoresDeselection(t *testing.T) {
	f := newFake(t, config.OutputSel{}, "eDP-1")
	f.exitWithoutMonitors = true
	f.reconcile()
	if f.quit {
		t.Fatal("outputs: none with a monitor connected, want pawbar to keep running")
	}
}

// Neither is a compositor pawbar cannot reach: that path falls back to an
// unpinned bar rather than giving up.
func TestExitWithoutMonitorsIgnoresAFailedQuery(t *testing.T) {
	f := newFake(t, config.OutputSel{All: true})
	f.exitWithoutMonitors = true
	f.listErr = errors.New("no compositor")
	for range fallbackAfter + 1 {
		f.reconcile()
	}
	if f.quit {
		t.Fatal("a failed monitor query is not an empty monitor list")
	}
	if got := f.runningNames(); !equal(got, []string{unpinned}) {
		t.Fatalf("running = %v, want the unpinned fallback bar", got)
	}
}

func TestNextPollOnlyWhenSomethingIsDue(t *testing.T) {
	f := newFake(t, config.OutputSel{All: true}, "eDP-1", "HDMI-A-1")
	f.reconcile()
	if d, ok := f.nextPoll(true); ok {
		t.Fatalf("polling in %v with every bar up and hotplug watched", d)
	}
	if d, ok := f.nextPoll(false); !ok || d != pollInterval {
		t.Fatalf("nextPoll unwatched = %v %v, want the poll", d, ok)
	}

	f.crash("eDP-1")
	if d, ok := f.nextPoll(true); !ok || d <= 0 || d > respawnBase {
		t.Fatalf("nextPoll after a crash = %v %v, want the respawn", d, ok)
	}
	f.retryAt["eDP-1"] = time.Now().Add(-time.Second)
	if d, ok := f.nextPoll(true); !ok || d <= 0 {
		t.Fatalf("nextPoll for an overdue respawn = %v %v", d, ok)
	}
	f.reconcile()
	if d, ok := f.nextPoll(true); ok {
		t.Fatalf("polling in %v after the bar came back", d)
	}

	f.fails["eDP-1"] = maxFails - 1
	f.crash("eDP-1")
	if d, ok := f.nextPoll(true); ok {
		t.Fatalf("polling in %v for a bar that was given up on", d)
	}

	f.listErr = errors.New("no display")
	f.reconcile()
	if d, ok := f.nextPoll(true); !ok || d != pollInterval {
		t.Fatalf("nextPoll after a failed query = %v %v, want the poll", d, ok)
	}
}
