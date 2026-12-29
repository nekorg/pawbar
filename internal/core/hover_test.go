package core

import (
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/module"
	"go.rockorager.dev/vaxis"
)

type itemsMod struct{}

func (itemsMod) Init(*module.Ctx[module.None]) error { return nil }

func (itemsMod) Render(w *module.Writer[module.None]) {
	w.Raw("a", module.Region("a"))
	w.Raw("b", module.Region("b"))
	w.Raw("x")
}

func init() {
	module.Define(func() itemsMod { return itemsMod{} }, module.Def{Name: "coreitems"})
	module.Define(func() itemsMod { return itemsMod{} }, module.Def{Name: "coreboxes", Items: true})
}

var (
	hoverFg = module.MustColor("#00ff00").Go()
	pressFg = module.MustColor("#0000ff").Go()
)

// waitFgs waits for an update whose segments a, b, x carry these fgs
func waitFgs(t *testing.T, e *Engine, want map[string]vaxis.Color) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	var last map[string]vaxis.Color
	for {
		select {
		case u := <-e.Updates():
			got := map[string]vaxis.Color{}
			for _, s := range u.Widest() {
				got[s.Str()] = s.Style.Foreground
			}
			last = got
			ok := true
			for k, v := range want {
				if got[k] != v {
					ok = false
				}
			}
			if ok {
				return
			}
		case <-deadline:
			t.Fatalf("want %v, last update %v", want, last)
		}
	}
}

func TestHoverAndPressPerItem(t *testing.T) {
	e, _ := startTestEngine(t, `
right:
  - coreitems:
      states:
        hover: { fg: "#00ff00" }
        pressed: { fg: "#0000ff" }
`)
	waitUpdate(t, e, 2*time.Second)
	motion := vaxis.Mouse{EventType: vaxis.EventMotion}

	e.Mouse(Right, 0, "a", motion, true)
	waitFgs(t, e, map[string]vaxis.Color{"a": hoverFg, "b": 0, "x": hoverFg})

	e.Mouse(Right, 0, "b", motion, true)
	waitFgs(t, e, map[string]vaxis.Color{"a": 0, "b": hoverFg, "x": hoverFg})

	e.Mouse(Right, 0, "b", vaxis.Mouse{Button: vaxis.MouseLeftButton, EventType: vaxis.EventPress}, true)
	waitFgs(t, e, map[string]vaxis.Color{"a": 0, "b": pressFg, "x": pressFg})

	e.Mouse(Right, 0, "b", vaxis.Mouse{Button: vaxis.MouseLeftButton, EventType: vaxis.EventRelease}, true)
	waitFgs(t, e, map[string]vaxis.Color{"a": 0, "b": hoverFg})

	e.PointerLeft()
	waitFgs(t, e, map[string]vaxis.Color{"a": 0, "b": 0, "x": 0})
}

func TestModuleHoverAndItemHover(t *testing.T) {
	e, _ := startTestEngine(t, `
right:
  - coreboxes:
      states:
        hover: {fg: "#00ff00"}
      item:
        states:
          hover: {fg: "#0000ff"}
`)
	waitUpdate(t, e, 2*time.Second)
	motion := vaxis.Mouse{EventType: vaxis.EventMotion}
	e.Mouse(Right, 0, "a", motion, true)
	waitFgs(t, e, map[string]vaxis.Color{"a": pressFg, "b": hoverFg})
	e.Mouse(Right, 0, "b", motion, true)
	waitFgs(t, e, map[string]vaxis.Color{"a": hoverFg, "b": pressFg})
	e.PointerLeft()
	waitFgs(t, e, map[string]vaxis.Color{"a": 0, "b": 0})
}
