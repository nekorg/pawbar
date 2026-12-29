package module

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

type defOpts struct {
	Step int `yaml:"step"`
}

type defData struct {
	Name  string    `ph:"name" doc:"the name"`
	Pct   int       `ph:"pct" doc:"a percentage"`
	Ratio float64   `ph:"ratio"`
	On    bool      `ph:"on"`
	At    time.Time `ph:"at"`
	Skip  string
}

var defBusy = State("busy", "doing things")

type defMod struct {
	ctx    *Ctx[defOpts]
	pushed int
	hovers []string
	stops  int
}

func (m *defMod) Init(ctx *Ctx[defOpts]) error { m.ctx = ctx; return nil }
func (m *defMod) Render(w *Writer[defData]) {
	w.Text(defData{Name: "x", Pct: m.pushed})
}
func (m *defMod) OnMouse(*Ctx[defOpts], Mouse) {}
func (m *defMod) OnHover(_ *Ctx[defOpts], in bool, region string) {
	m.hovers = append(m.hovers, region)
}
func (m *defMod) Stop(*Ctx[defOpts]) { m.stops++ }

type stateHost struct {
	fakeHost
	set map[string]bool
}

func (h *stateHost) SetState(name string, on bool) { h.set[name] = on }

var defInst *defMod

func init() {
	Define(func() *defMod { defInst = &defMod{}; return defInst }, Def{
		Name:   "deftest",
		States: []StateDef{defBusy},
	}, Verb("push", "push it", func(m *defMod, a VerbArgs) error {
		m.pushed += m.ctx.Options().Step
		defBusy.Set(m.ctx, true)
		return nil
	}))
}

func TestDefineFillsMetadata(t *testing.T) {
	def, ok := Lookup("deftest")
	if !ok {
		t.Fatal("deftest not registered")
	}
	if !def.HandlesMouse {
		t.Error("HandlesMouse not derived from OnMouse")
	}
	if _, ok := def.Options().(*defOpts); !ok {
		t.Errorf("Options() = %T, want *defOpts", def.Options())
	}
	want := []Placeholder{
		{Name: "name", Doc: "the name", Kind: KindString},
		{Name: "pct", Doc: "a percentage", Kind: KindNumber},
		{Name: "ratio", Kind: KindNumber},
		{Name: "on", Kind: KindBool},
		{Name: "at", Kind: KindTime},
	}
	if !reflect.DeepEqual(def.Placeholders, want) {
		t.Errorf("placeholders = %+v\nwant %+v", def.Placeholders, want)
	}
	if len(def.Verbs) != 1 || !reflect.DeepEqual(def.Verbs[0], VerbDef{Name: "push", Doc: "push it"}) {
		t.Errorf("verbs = %+v", def.Verbs)
	}
}

func TestDefineInstanceWiring(t *testing.T) {
	def, _ := Lookup("deftest")
	inst := def.New()
	h := &stateHost{set: map[string]bool{}}
	ctx := NewCtxCore(h, &defOpts{Step: 5})
	if err := inst.Init(ctx); err != nil {
		t.Fatal(err)
	}
	m := defInst

	verb, ok := ctx.Verb("push")
	if !ok {
		t.Fatal("verb push not bound")
	}
	if err := verb(VerbArgs{}); err != nil {
		t.Fatal(err)
	}
	if m.pushed != 5 || !h.set["busy"] {
		t.Errorf("verb: pushed=%d busy=%v", m.pushed, h.set["busy"])
	}

	hooks := inst.Hooks()
	if hooks.Mouse == nil || hooks.Hover == nil || hooks.Stop == nil {
		t.Fatalf("hooks missing: %+v", hooks)
	}
	if hooks.State != nil || hooks.Config != nil {
		t.Error("State/Config hooks set for a module without them")
	}
	hooks.Hover(ctx, true, "r1")
	if len(m.hovers) != 1 || m.hovers[0] != "r1" {
		t.Errorf("hovers = %v", m.hovers)
	}

	var order []string
	ctx.OnTeardown(func() { order = append(order, "a") })
	ctx.OnTeardown(func() { order = append(order, "b") })
	hooks.Stop(ctx)
	ctx.Teardown()
	if m.stops != 1 || strings.Join(order, "") != "ba" {
		t.Errorf("stops=%d teardown order=%v", m.stops, order)
	}
}

func TestStateSetPanicsWhenUndeclared(t *testing.T) {
	ctx := NewCtxCore(&stateHost{set: map[string]bool{}}, nil)
	ctx.Declare([]StateDef{defBusy})
	defer func() {
		if recover() == nil {
			t.Error("undeclared state did not panic")
		}
	}()
	State("other", "").Set(ctx, true)
}

func TestPlaceholdersFromData(t *testing.T) {
	at := time.Unix(10, 0)
	got := placeholders(defData{Name: "n", Pct: 3, Ratio: 0.5, On: true, At: at, Skip: "no"})
	want := P{"name": "n", "pct": 3, "ratio": 0.5, "on": true, "at": at}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if placeholders(None{}) != nil || placeholders(P{"a": 1})["a"] != 1 {
		t.Error("None or P not passed through")
	}
}

func TestPlaceholderDefsRejectsBadTypes(t *testing.T) {
	type unexported struct {
		x string `ph:"x"`
	}
	type badKind struct {
		X []string `ph:"x"`
	}
	type dup struct {
		A string `ph:"a"`
		B string `ph:"a"`
	}
	for name, typ := range map[string]reflect.Type{
		"unexported": reflect.TypeFor[unexported](),
		"kind":       reflect.TypeFor[badKind](),
		"dup":        reflect.TypeFor[dup](),
		"non-struct": reflect.TypeFor[int](),
	} {
		if _, err := placeholderDefs(typ); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
