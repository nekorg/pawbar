package core

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/module"
)

// reconfMod is a Reconfigurer: hot reload swaps its options in place.
type reconfMod struct {
	reconfigured atomic.Int32
	failOnConfig atomic.Bool
}

func (m *reconfMod) Init(*module.Ctx[module.None]) error  { return nil }
func (m *reconfMod) Render(w *module.Writer[module.None]) { w.Raw("rc") }

func (m *reconfMod) OnConfig(*module.Ctx[module.None]) error {
	m.reconfigured.Add(1)
	if m.failOnConfig.Load() {
		return errFail
	}
	return nil
}

var (
	errFail       = errTest("onconfig failed")
	reconfModInst *reconfMod
	registerRC    sync.Once
)

type errTest string

func (e errTest) Error() string { return string(e) }

func rcRegister() {
	registerRC.Do(func() {
		module.Define(func() *reconfMod { reconfModInst = &reconfMod{}; return reconfModInst }, module.Def{
			Name: "coretest-rc",
		})
	})
}

func compileBar(t *testing.T, src string) *config.Bar {
	t.Helper()
	f, issues := config.Load([]byte(src), "test.yaml")
	bar, ci := config.Compile(f)
	issues = append(issues, ci...)
	if len(issues) > 0 {
		t.Fatalf("config issues: %v", issues.Err())
	}
	return bar
}

func TestReloadKeepsUnchangedSlot(t *testing.T) {
	e, _ := startTestEngine(t, "right: [coretest]\n")
	waitUpdate(t, e, 2*time.Second)

	old := e.sides[Right][0]
	e.Reload(compileBar(t, "right: [coretest]\n"))
	if e.sides[Right][0] != old {
		t.Fatal("unchanged slot was not kept")
	}
}

func TestReloadRestartsChangedSlot(t *testing.T) {
	e, _ := startTestEngine(t, "right: [coretest]\n")
	waitUpdate(t, e, 2*time.Second)

	old := e.sides[Right][0]
	e.Reload(compileBar(t, "right:\n  - coretest:\n      on:\n        middle: { notify: hi }\n"))
	if e.sides[Right][0] == old {
		t.Fatal("changed slot (no Reconfigurer) was not restarted")
	}
	drainText(t, e, "t1") // fresh instance renders init-only state
}

func TestReloadReconfiguresInPlace(t *testing.T) {
	rcRegister()
	e, _ := startTestEngine(t, "right: [coretest-rc]\n")
	waitUpdate(t, e, 2*time.Second)

	old := e.sides[Right][0]
	inst := reconfModInst
	e.Reload(compileBar(t, "right:\n  - coretest-rc:\n      on:\n        middle: { notify: hi }\n"))
	if e.sides[Right][0] != old {
		t.Fatal("Reconfigurer slot was restarted instead of reconfigured")
	}
	waitFor(t, func() bool { return inst.reconfigured.Load() == 1 }, "OnConfig never ran")
}

func TestReloadSlotCountChange(t *testing.T) {
	rcRegister()
	e, _ := startTestEngine(t, "right: [coretest, coretest-rc]\n")
	waitUpdate(t, e, 2*time.Second)

	e.Reload(compileBar(t, "right: [coretest]\n"))
	if len(e.sides[Right]) != 1 {
		t.Fatalf("expected 1 right slot, got %d", len(e.sides[Right]))
	}
	// The removed runner's late publishes must be dropped, not delivered.
	e.Reload(compileBar(t, "right: [coretest, coretest-rc]\n"))
	if len(e.sides[Right]) != 2 {
		t.Fatalf("expected 2 right slots, got %d", len(e.sides[Right]))
	}
}

func TestReloadFailedOnConfigRequestsRestart(t *testing.T) {
	rcRegister()
	e, _ := startTestEngine(t, "right: [coretest-rc]\n")
	waitUpdate(t, e, 2*time.Second)

	old := e.sides[Right][0]
	reconfModInst.failOnConfig.Store(true)
	e.Reload(compileBar(t, "right:\n  - coretest-rc:\n      on:\n        middle: { notify: hi }\n"))

	select {
	case s := <-e.Restarts():
		e.RestartSlot(s)
	case <-time.After(2 * time.Second):
		t.Fatal("failed OnConfig did not request a restart")
	}
	if e.sides[Right][0] == old {
		t.Fatal("RestartSlot did not replace the runner")
	}
}

func waitFor(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(msg)
}

func TestSnapshotsReseedAfterReload(t *testing.T) {
	e, bar := startTestEngine(t, "right: [coretest]\n")
	waitUpdate(t, e, 2*time.Second)

	// Reload with an identical bar: the runner is kept, pushes nothing.
	e.Reload(bar)

	seen := 0
	e.Snapshots(func(side Side, idx int, levels [][]module.Segment) {
		seen++
		if side != Right || idx != 0 || len(levels) == 0 || len(levels[0]) == 0 {
			t.Fatalf("bad snapshot: side=%v idx=%d levels=%v", side, idx, levels)
		}
	})
	if seen != 1 {
		t.Fatalf("kept runner's snapshot must survive reload, got %d snapshots", seen)
	}
}

func TestReloadMatchesIDsAcrossSides(t *testing.T) {
	e, _ := startTestEngine(t, "left: [coretest]\nright:\n  - coretest: {id: keep}\n  - coretest\n")
	waitUpdate(t, e, 2*time.Second)

	moved, plainL, plainR := e.sides[Right][0], e.sides[Left][0], e.sides[Right][1]
	// the id'd entry moves to the middle and an entry is inserted in front
	// of the un-id'd one on the right: neither may restart
	e.Reload(compileBar(t, "left: [coretest]\nmiddle:\n  - coretest: {id: keep}\nright: [coretest]\n"))
	if e.sides[Middle][0] != moved {
		t.Fatal("id'd runner was not moved to its new side")
	}
	if got := moved.slot(); got != (SlotRef{Middle, 0}) {
		t.Fatalf("moved runner thinks it is at %+v", got)
	}
	if e.sides[Left][0] != plainL || e.sides[Right][0] != plainR {
		t.Fatal("un-id'd runners were not matched among themselves")
	}

	// dropping the id breaks the match: the entry restarts
	e.Reload(compileBar(t, "left: [coretest]\nmiddle: [coretest]\nright: [coretest]\n"))
	if e.sides[Middle][0] == moved {
		t.Fatal("runner kept after its id was removed")
	}
}

func TestDuplicateIDsAreIssues(t *testing.T) {
	f, _ := config.Load([]byte("left:\n  - coretest: {id: a}\n  - group: {id: a, modules: [coretest]}\n"), "")
	if _, ci := config.Compile(f); len(ci) != 1 {
		t.Fatalf("want one duplicate id issue, got %v", ci.Err())
	}
}
