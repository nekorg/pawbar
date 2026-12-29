package core

import (
	"image"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/rs/zerolog"
	"go.rockorager.dev/vaxis"
)

type menuMod struct{ ctx *module.Ctx[module.None] }

func (m *menuMod) Init(ctx *module.Ctx[module.None]) error { m.ctx = ctx; return nil }
func (*menuMod) Render(w *module.Writer[module.None])      { w.Raw("m") }

type ran struct {
	verb string
	args module.VerbArgs
}

var menuRan = make(chan ran, 16)

func init() {
	note := func(verb string) func(*menuMod, module.VerbArgs) error {
		return func(_ *menuMod, a module.VerbArgs) error { menuRan <- ran{verb, a}; return nil }
	}
	module.Define(func() *menuMod { return &menuMod{} }, module.Def{Name: "coremenu"},
		module.Verb("menu", "", note("menu"), module.Menu),
		module.Verb("other", "", note("other"), module.Menu),
		module.Verb("poke", "", note("poke")))
}

// fakeMenus is the bar's menu state as the engine sees it
type fakeMenus struct {
	owner any
	stays bool
	over  any
}

func hoverEngine(t *testing.T, src string) (*Engine, *fakeMenus) {
	t.Helper()
	f, issues := config.Load([]byte(src), "test.yaml")
	bar, ci := config.Compile(f)
	if issues = append(issues, ci...); len(issues) > 0 {
		t.Fatal(issues.Err())
	}
	fm := &fakeMenus{}
	e := New(bar, zerolog.Nop(), Env{
		MenuUp:    func() (any, bool) { return fm.owner, fm.stays },
		PointerOn: func(o any) { fm.over = o },
	})
	e.Start()
	t.Cleanup(e.Stop)
	return e, fm
}

func wantRan(t *testing.T, verb string) module.VerbArgs {
	t.Helper()
	select {
	case r := <-menuRan:
		if r.verb != verb {
			t.Fatalf("ran %s, want %s", r.verb, verb)
		}
		return r.args
	case <-time.After(2 * time.Second):
		t.Fatalf("%s never ran", verb)
		return module.VerbArgs{}
	}
}

func wantIdle(t *testing.T) {
	t.Helper()
	select {
	case r := <-menuRan:
		t.Fatalf("%s ran", r.verb)
	case <-time.After(30 * time.Millisecond):
	}
}

func onto(e *Engine, idx, x int) {
	e.Mouse(Right, idx, "", vaxis.Mouse{EventType: vaxis.EventMotion, XPixel: x, YPixel: 5}, true)
}

func TestHoverMenuWaits(t *testing.T) {
	e, fm := hoverEngine(t, `
right:
  - coremenu: { on: { hover: [poke, menu] } }
  - coremenu: { on: { hover: { verb: menu, delay: 1s } } }
`)
	start := time.Now()
	onto(e, 0, 40)
	if a := wantRan(t, "poke"); !a.Hover {
		t.Error("poke does not know it was hovered")
	}
	wantIdle(t)
	e.PointerAt(55, 6)
	e.RunHovers(start.Add(hoverMenuDelay / 2))
	wantIdle(t)
	e.RunHovers(time.Now().Add(hoverMenuDelay))
	if a := wantRan(t, "menu"); !a.Hover || a.XPixel != 55 || a.YPixel != 6 {
		t.Errorf("opened with %+v, want it where the pointer rests", a)
	}
	if _, ok := e.HoverDue(); ok {
		t.Error("still waiting")
	}
	if fm.over != any(e.runnerAt(Right, 0)) {
		t.Error("the menus do not know where the pointer is")
	}

	onto(e, 1, 80)
	if due, _ := e.HoverDue(); time.Until(due) < 900*time.Millisecond {
		t.Errorf("due in %v, want the delay from the config", time.Until(due))
	}
	e.PointerLeft()
	if _, ok := e.HoverDue(); ok || fm.over != nil {
		t.Error("leaving has to call it off")
	}

	// a hovered menu is up: the next one does not wait
	fm.owner = e.runnerAt(Right, 0)
	onto(e, 1, 80)
	wantRan(t, "menu")
}

func TestClickCallsOffTheHoverMenu(t *testing.T) {
	e, _ := hoverEngine(t, "right: [{coremenu: {on: {hover: menu, left: poke}}}]")
	onto(e, 0, 40)
	e.Mouse(Right, 0, "", vaxis.Mouse{Button: vaxis.MouseLeftButton, EventType: vaxis.EventPress}, true)
	if _, ok := e.HoverDue(); ok {
		t.Error("the menu is still coming")
	}
}

func TestSwitchPicksTheMenu(t *testing.T) {
	const mods = `
right:
  - coremenu: { on: { right: other, left: menu } }
  - coremenu: { on: { left: menu, right: other } }
  - coremenu: { on: { left: poke, middle: [poke, menu] } }
  - coremenu: { on: { left: poke } }
`
	e, fm := hoverEngine(t, "bar: { menus: { switch_on_hover: true } }"+mods)
	e.Click(Right, 0, "", "right", 1, 1)
	if a := wantRan(t, "other"); a.Hover {
		t.Error("a click is not a hover")
	}
	fm.owner, fm.stays = e.runnerAt(Right, 0), true
	onto(e, 0, 10)
	wantIdle(t)
	onto(e, 1, 20)
	wantRan(t, "other")
	onto(e, 2, 30)
	wantRan(t, "menu")
	onto(e, 3, 40)
	wantIdle(t)

	e, fm = hoverEngine(t, mods)
	fm.owner, fm.stays = e.runnerAt(Right, 0), true
	onto(e, 1, 20)
	wantIdle(t)
}

func TestMenusKnowTheModuleAndTheAlign(t *testing.T) {
	e, _ := hoverEngine(t, "right: [{coremenu: {on: {left: {verb: menu, align: bar end}, hover: menu}}}]")
	box := image.Rect(30, 0, 90, 20)
	e.env.Box = func(side Side, idx int, region string) image.Rectangle {
		if side != Right || idx != 0 || region != "r" {
			t.Errorf("asked for %v %d %q", side, idx, region)
		}
		return box
	}
	e.Click(Right, 0, "r", "left", 40, 5)
	if at := wantRan(t, "menu").Anchor(); at.Module != box || at.Align.String() != "bar end" {
		t.Errorf("clicked: %+v", at)
	}
	e.Mouse(Right, 0, "r", vaxis.Mouse{EventType: vaxis.EventMotion, XPixel: 40, YPixel: 5}, true)
	e.RunHovers(time.Now().Add(time.Second))
	if at := wantRan(t, "menu").Anchor(); at.Module != box || at.Align != (menu.Align{}) {
		t.Errorf("hovered: %+v", at)
	}
}
