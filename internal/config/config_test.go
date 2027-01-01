package config

import (
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/module"
)

// Test module: a fake "clock" and "volume" mirroring the real archetypes.

type testClockOpts struct {
	Tick     module.Duration `yaml:"tick"`
	AutoTick bool            `yaml:"auto_tick"`
}

type nopModule struct{}

func (nopModule) Init(*module.Ctx[module.None]) error { return nil }
func (nopModule) Render(*module.Writer[module.None])  {}

var registerOnce sync.Once

func registerTestModules(t *testing.T) {
	t.Helper()
	registerOnce.Do(func() {
		module.Register(module.Def{
			Name:    "tclock",
			New:     func() module.Instance { return module.Erase(nopModule{}) },
			Options: func() any { return &testClockOpts{} },
			Placeholders: []module.Placeholder{
				{Name: "time", Kind: module.KindTime},
			},
			Defaults: []byte(`
format: "{time:%H:%M}"
fg: "#101010"
tick: 5s
auto_tick: true
`),
		})
		module.Register(module.Def{
			Name: "tvolume",
			New:  func() module.Instance { return module.Erase(nopModule{}) },
			States: []module.StateDef{
				{Name: "muted"},
			},
			Placeholders: []module.Placeholder{
				{Name: "vol", Kind: module.KindNumber},
			},
			Verbs: []module.VerbDef{
				{Name: "tmenu", Menu: true},
				{Name: "toggle-mute"}, {Name: "volume-up"}, {Name: "volume-down"},
			},
			Defaults: []byte(`
format: "{vol}%"
states:
  muted: { format: "muted" }
on:
  left: toggle-mute
`),
		})
		module.Register(module.Def{
			Name:            "titems",
			New:             func() module.Instance { return module.Erase(nopModule{}) },
			Items:           true,
			States:          []module.StateDef{{Name: "active"}},
			AttachedEffects: []string{"spring"},
			Placeholders:    []module.Placeholder{{Name: "num", Kind: module.KindNumber}},
			Defaults:        []byte(`format: "{num}"`),
		})
		module.Register(module.Static("tsep", "|"))
		module.Register(module.Def{
			Name: "ttext",
			New:  func() module.Instance { return module.Erase(nopModule{}) },
			Placeholders: []module.Placeholder{
				{Name: "title", Kind: module.KindString}, {Name: "on", Kind: module.KindBool}, {Name: "n", Kind: module.KindNumber},
			},
			Defaults: []byte(`format: "{title}"`),
		})
		module.Register(module.Def{
			Name:     "topen",
			New:      func() module.Instance { return module.Erase(nopModule{}) },
			OpenData: true,
			Defaults: []byte(`format: "{anything}"`),
		})
	})
}

func compileString(t *testing.T, src string) (*Bar, Issues) {
	t.Helper()
	registerTestModules(t)
	f, issues := Load([]byte(src), "test.yaml")
	bar, cIssues := Compile(f)
	return bar, append(issues, cIssues...)
}

func mustClean(t *testing.T, src string) *Bar {
	t.Helper()
	bar, issues := compileString(t, src)
	if len(issues) > 0 {
		t.Fatalf("unexpected issues: %v", issues.Err())
	}
	return bar
}

func TestTextRasterize(t *testing.T) {
	const prefix = "right: [tclock]\nbar:\n  text:\n    rasterize: "
	if mode := mustClean(t, "right: [tclock]\n").Settings.Text.Rasterize; mode != RasterLayout {
		t.Errorf("default rasterization = %q, want layout", mode)
	}
	for _, mode := range []RasterMode{RasterOff, RasterComplex, RasterLayout, RasterFull} {
		bar := mustClean(t, prefix+string(mode)+"\n")
		if got := bar.Settings.Text.Rasterize; got != mode {
			t.Errorf("rasterize = %q, want %q", got, mode)
		}
	}
	for _, bad := range []string{"auto", "true", "null", "{layout: true}", "[full]", `"false"`} {
		_, issues := compileString(t, prefix+bad+"\n")
		if len(issues) == 0 || !strings.Contains(issues.Err().Error(), "bar.text.rasterize") {
			t.Errorf("rasterize: %s, want a positioned error, got %v", bad, issues)
		}
	}
}

func TestCompileMinimal(t *testing.T) {
	bar := mustClean(t, "right: [tclock]\n")
	if len(bar.Right) != 1 || bar.Right[0].Name != "tclock" {
		t.Fatalf("bad slots: %+v", bar.Right)
	}
	inst := bar.Right[0]
	if inst.Err != nil {
		t.Fatalf("unexpected instance error: %v", inst.Err)
	}
	b := inst.Table.ResolveBlock(nil)
	if b.Format == nil || b.Format.String() != "{time:%H:%M}" {
		t.Errorf("default format not applied: %+v", b.Format)
	}
	o, err := inst.Table.ResolveOptions(nil)
	if err != nil {
		t.Fatal(err)
	}
	if o.(*testClockOpts).Tick.Go() != 5*time.Second {
		t.Errorf("module default options not applied")
	}
}

func TestThemeCascadeAndVars(t *testing.T) {
	bar := mustClean(t, `
theme:
  vars: { accent: "#7aa2f7" }
  defaults:
    fg: "@accent"
    states:
      hover: { bold: true }
right:
  - tclock:
      states:
        hover: { fg: "#ffffff" }
`)
	inst := bar.Right[0]

	base := inst.Table.ResolveBlock(nil)
	if base.Fg == nil || base.Fg.Go() != module.MustColor("#7aa2f7").Go() {
		t.Errorf("theme var + defaults fg not applied: %+v", base.Fg)
	}

	hover := inst.Table.ResolveBlock([]string{HoverState})
	if hover.Bold == nil || !*hover.Bold {
		t.Errorf("theme hover state should cascade")
	}
	if hover.Fg == nil || hover.Fg.Go() != module.MustColor("#ffffff").Go() {
		t.Errorf("entry hover fg should override theme fg")
	}
}

func TestBadOptionReportedOnce(t *testing.T) {
	_, issues := compileString(t, `
right:
  - tclock:
      tick: soon
      states:
        a: { fg: "#000000" }
        b: { fg: "#ffffff" }
        slow: { tick: 1m }
`)
	if len(issues) != 1 || !strings.Contains(issues[0].Path, "tclock") || strings.Contains(issues[0].Path, "states") {
		t.Errorf("want one issue on the entry, got %v", issues.Err())
	}

	_, issues = compileString(t, `
right:
  - tclock:
      states:
        a: { fg: "#000000" }
        slow: { tick: soon }
`)
	if len(issues) != 1 || !strings.HasSuffix(issues[0].Path, "states.slow") {
		t.Errorf("want one issue on the bad state, got %v", issues.Err())
	}
}

func TestStateOptionOverride(t *testing.T) {
	bar := mustClean(t, `
right:
  - tclock:
      tick: 1s
      states:
        slow: { tick: 1m, fg: "#000000" }
`)
	inst := bar.Right[0]

	o, err := inst.Table.ResolveOptions(nil)
	if err != nil {
		t.Fatal(err)
	}
	if o.(*testClockOpts).Tick.Go() != time.Second {
		t.Errorf("base tick: got %v", o.(*testClockOpts).Tick.Go())
	}

	o2, err := inst.Table.ResolveOptions([]string{"slow"})
	if err != nil {
		t.Fatal(err)
	}
	if o2.(*testClockOpts).Tick.Go() != time.Minute {
		t.Errorf("state tick override: got %v", o2.(*testClockOpts).Tick.Go())
	}
	if !o2.(*testClockOpts).AutoTick {
		t.Errorf("unset option keys must keep module defaults through state merge")
	}
	if !inst.Table.OptionStates() {
		t.Errorf("OptionStates should report true")
	}
}

func TestStatePriorityOrder(t *testing.T) {
	bar := mustClean(t, `
right:
  - tvolume:
      states:
        muted: { fg: "#111111" }
        hover: { fg: "#222222" }
`)
	inst := bar.Right[0]
	both := inst.Table.ResolveBlock([]string{"muted", HoverState})
	if both.Fg.Go() != module.MustColor("#222222").Go() {
		t.Errorf("hover must outrank condition states")
	}
	muted := inst.Table.ResolveBlock([]string{"muted"})
	if muted.Fg.Go() != module.MustColor("#111111").Go() {
		t.Errorf("muted styling should apply alone")
	}
	if muted.Format.String() != "muted" {
		t.Errorf("def state default format should survive: %q", muted.Format.String())
	}
}

func TestUnknownKeysGetHints(t *testing.T) {
	_, issues := compileString(t, `
right:
  - tclock:
      formt: "{time:%S}"
`)
	if len(issues) == 0 {
		t.Fatal("want an issue for unknown key")
	}
	found := false
	for _, i := range issues {
		if strings.Contains(i.Msg, `"formt"`) && strings.Contains(i.Hint, `"format"`) {
			found = true
			if i.Line == 0 {
				t.Errorf("issue should carry a line number: %+v", i)
			}
		}
	}
	if !found {
		t.Errorf("no did-you-mean for formt: %v", issues)
	}
}

func TestUnknownModule(t *testing.T) {
	bar, issues := compileString(t, "right: [tclok]\n")
	if len(issues) == 0 {
		t.Fatal("want an issue")
	}
	if bar.Right[0].Err == nil {
		t.Fatal("instance must carry its error for the chip")
	}
	if !strings.Contains(issues[0].Hint, "tclock") {
		t.Errorf("want did-you-mean tclock, got %+v", issues[0])
	}
}

// sep, space and gap are gone; a config still using them gets told what to
// write rather than a did-you-mean for whatever happens to be closest.
func TestRemovedModulesPointAtJoin(t *testing.T) {
	_, issues := compileString(t, "right: [sep, space, gap]\n")
	if len(issues) != 3 {
		t.Fatalf("want an issue per entry, got %v", issues.Err())
	}
	for _, i := range issues {
		if !strings.Contains(i.Hint, "join") {
			t.Errorf("hint should point at join, got %+v", i)
		}
	}
}

func TestUnknownVerbAndState(t *testing.T) {
	_, issues := compileString(t, `
right:
  - tvolume:
      on:
        left: togle-mute
        right: { set: mutedd }
`)
	var verbIssue, stateIssue bool
	for _, i := range issues {
		if strings.Contains(i.Msg, `"togle-mute"`) {
			verbIssue = true
		}
		if strings.Contains(i.Msg, `"mutedd"`) {
			stateIssue = true
		}
	}
	if !verbIssue || !stateIssue {
		t.Errorf("want verb+state issues, got %v", issues)
	}
}

func TestShippedBindingOverridden(t *testing.T) {
	bar := mustClean(t, `
right:
  - tvolume:
      on:
        left: volume-up
`)
	on := bar.Right[0].On
	if len(on["left"]) != 1 || on["left"][0].Verb != "volume-up" {
		t.Errorf("entry binding must override the shipped default: %+v", on["left"])
	}
}

func TestDefaultsAreBottomLayer(t *testing.T) {
	bar := mustClean(t, `
theme:
  defaults: { fg: "#222222" }
right:
  - tclock
  - tclock: { fg: "#333333" }
  - tvolume
`)
	if fg := bar.Right[0].Table.ResolveBlock(nil).Fg; fg.Go() != module.MustColor("#222222").Go() {
		t.Errorf("theme must override shipped defaults: %v", fg)
	}
	if fg := bar.Right[1].Table.ResolveBlock(nil).Fg; fg.Go() != module.MustColor("#333333").Go() {
		t.Errorf("entry must override theme: %v", fg)
	}
	if on := bar.Right[2].On; len(on["left"]) != 1 || on["left"][0].Verb != "toggle-mute" {
		t.Errorf("shipped on-binding must apply to bare entries: %+v", on)
	}
	if b := bar.Right[2].Table.ResolveBlock([]string{"muted"}); b.Format.String() != "muted" {
		t.Errorf("shipped state styling must apply: %q", b.Format.String())
	}
}

func TestNullUnbindsShippedBinding(t *testing.T) {
	bar := mustClean(t, `
right:
  - tvolume:
      on:
        left: ~
`)
	if _, bound := bar.Right[0].On["left"]; bound {
		t.Errorf("`left: ~` must remove the shipped binding: %+v", bar.Right[0].On)
	}
}

func TestNullClearsInheritedState(t *testing.T) {
	bar := mustClean(t, `
right:
  - tvolume:
      states:
        muted: ~
`)
	b := bar.Right[0].Table.ResolveBlock([]string{"muted"})
	if b.Format.String() != "{vol}%" {
		t.Errorf("`muted: ~` must drop the shipped state block: %q", b.Format.String())
	}
}

// `~` on one style key takes back what the layers below set for it.
func TestNullClearsStyleKeys(t *testing.T) {
	bar := mustClean(t, `
theme:
  defaults: { fg: "#111111", padding: [0, 2] }
  modules:
    tvolume:
      maps: { icons: { a: b } }
      states: { muted: { fg: "#222222", bold: true } }
right:
  - tvolume
  - tvolume: { fg: ~, padding: ~, maps: ~ }
  - tvolume: { fg: "#333333", states: { muted: { fg: ~, format: ~ } } }
  - group:
      fg: ~
      padding: ~
      modules:
        - tvolume
        - tvolume: { fg: "#444444" }
`)
	block := func(i int, states ...string) module.Block { return bar.Right[i].Table.ResolveBlock(states) }
	if b := block(0); !fgIs(b, "#111111") || b.Padding == nil || len(b.Maps.Names()) != 1 {
		t.Errorf("theme must apply: %+v", b)
	}
	if b := block(1); b.Fg != nil || b.Padding != nil || len(b.Maps.Names()) != 0 {
		t.Errorf("entry `~` must drop the theme's: %+v", b)
	}
	// a state falls back to the module, not to nothing
	if b := block(2, "muted"); !fgIs(b, "#333333") || b.Format.String() != "{vol}%" || b.Bold == nil {
		t.Errorf("state `~`: fg %+v format %q bold %v", b.Fg, b.Format.String(), b.Bold)
	}
	if b := block(3); b.Fg != nil || b.Padding == nil {
		t.Errorf("group `fg: ~` must reach its modules, its padding must not: %+v", b)
	}
	if b := block(4); !fgIs(b, "#444444") {
		t.Errorf("a module's own color wins over the group's `~`: %+v", b.Fg)
	}
}

func TestNullFormatIsMissing(t *testing.T) {
	for _, src := range []string{
		"right: [{tvolume: {format: ~}}]",
		"right: [{tvolume: {defaults: false, format: x, step: ~}}]",
	} {
		if _, issues := compileString(t, src); len(issues) == 0 {
			t.Errorf("%s: want an issue", src)
		}
	}
}

func TestEntryDefaultsFalse(t *testing.T) {
	// Without the shipped layer, format and every option are manual.
	_, issues := compileString(t, `
right:
  - tclock: { defaults: false }
`)
	var wantFormat, wantTick, wantAutoTick bool
	for _, i := range issues {
		if strings.Contains(i.Msg, "needs a `format`") {
			wantFormat = true
		}
		if strings.Contains(i.Msg, `option "tick" must be set`) {
			wantTick = true
		}
		if strings.Contains(i.Msg, `option "auto_tick" must be set`) {
			wantAutoTick = true
		}
	}
	if !wantFormat || !wantTick || !wantAutoTick {
		t.Fatalf("want required format+option issues, got %v", issues)
	}

	bar := mustClean(t, `
right:
  - tclock:
      defaults: false
      format: "{time:%S}"
      tick: 9s
      auto_tick: false
`)
	inst := bar.Right[0]
	if inst.Table.ResolveBlock(nil).Fg != nil {
		t.Errorf("shipped fg must not apply with defaults off")
	}
	o, err := inst.Table.ResolveOptions(nil)
	if err != nil {
		t.Fatal(err)
	}
	if o.(*testClockOpts).Tick.Go() != 9*time.Second || o.(*testClockOpts).AutoTick {
		t.Errorf("manual options must apply verbatim with defaults off: %+v", o)
	}
}

func TestBarWideDefaultsFalse(t *testing.T) {
	bar := mustClean(t, `
bar: { defaults: false }
right:
  - tvolume: { format: "{vol}" }
`)
	if len(bar.Right[0].On) != 0 {
		t.Errorf("bar-wide defaults:false must drop shipped bindings: %+v", bar.Right[0].On)
	}
}

func TestActionForms(t *testing.T) {
	bar := mustClean(t, `
right:
  - tvolume:
      on:
        scroll-up: volume-up 5
        right: [{ run: "notify-send 'a b'" }, { notify: "hello" }]
        left: { run: [notify-send, a b] }
        middle: { cycle: [loud] }
      states:
        loud: { fg: "#ff0000" }
`)
	on := bar.Right[0].On
	if a := on["scroll-up"][0]; a.Verb != "volume-up" || len(a.Args) != 1 || a.Args[0] != "5" {
		t.Errorf("verb args: %+v", a)
	}
	if len(on["right"]) != 2 || !slices.Equal(on["right"][0].Run, []string{"sh", "-c", "notify-send 'a b'"}) || on["right"][1].Notify != "hello" {
		t.Errorf("action list: %+v", on["right"])
	}
	if r := on["left"][0].Run; !slices.Equal(r, []string{"notify-send", "a b"}) {
		t.Errorf("run list: %q", r)
	}
	if len(on["middle"][0].Cycle) != 1 {
		t.Errorf("cycle: %+v", on["middle"])
	}
}

func TestBadTopLevelAndButtons(t *testing.T) {
	_, issues := compileString(t, `
lefft: [tsep]
right:
  - tvolume:
      on:
        wheel-up: volume-up
`)
	var topHint, btnHint bool
	for _, i := range issues {
		if strings.Contains(i.Msg, `"lefft"`) && strings.Contains(i.Hint, `"left"`) {
			topHint = true
		}
		if strings.Contains(i.Msg, `"wheel-up"`) && strings.Contains(i.Hint, `"scroll-up"`) {
			btnHint = true
		}
	}
	if !topHint || !btnHint {
		t.Errorf("want hints for both typos, got %v", issues)
	}
}

func TestEntryHashStability(t *testing.T) {
	src := `
right:
  - tclock: { tick: 3s }
  - tclock: { tick: 4s }
  - tsep
`
	registerTestModules(t)
	f1, _ := Load([]byte(src), "a.yaml")
	f2, _ := Load([]byte(src), "b.yaml")
	if entryHash(f1.Right[0]) != entryHash(f2.Right[0]) {
		t.Errorf("same entry must hash equal across parses")
	}
	if entryHash(f1.Right[0]) == entryHash(f1.Right[1]) {
		t.Errorf("different options must hash differently")
	}
	if entryHash(f1.Right[2]) == entryHash(f1.Right[0]) {
		t.Errorf("bare entry vs options entry must differ")
	}
}

func TestEmptySectionsAreLegal(t *testing.T) {
	bar := mustClean(t, `
bar:
theme:
left:
middle:
right:
  - tclock:
      states:
      on:
`)
	if len(bar.Right) != 1 || bar.Right[0].Err != nil {
		t.Fatalf("null sections must parse as empty: %+v", bar.Right)
	}
}

func TestExampleConfigIsClean(t *testing.T) {
	// The shipped example must always parse; module names in it exist
	// only once real modules are registered, so only structural issues
	// count here.
	registerTestModules(t)
	data, err := os.ReadFile("../../docs/examples/pawbar.yaml")
	if err != nil {
		t.Fatal(err)
	}
	f, issues := Load(data, "docs/examples/pawbar.yaml")
	if len(issues) > 0 {
		t.Fatalf("example config has structural issues: %v", issues.Err())
	}
	if len(f.Left) == 0 || len(f.Right) == 0 {
		t.Fatalf("example config should populate sides")
	}
}

func TestPriorityCascades(t *testing.T) {
	bar, issues := compileString(t, `
right:
  - tclock
  - tclock: { priority: -2 }
`)
	if len(issues) > 0 {
		t.Fatalf("unexpected issues: %v", issues.Err())
	}
	if got := bar.Right[0].Priority; got != 0 {
		t.Errorf("unset priority should default to 0, got %d", got)
	}
	if got := bar.Right[1].Priority; got != -2 {
		t.Errorf("entry priority: got %d want -2", got)
	}
}

// A scalar entry value is shorthand for the format, which is what keeps
// entries like `- clock: "{time}"` to one line.
func TestScalarEntryIsFormatShorthand(t *testing.T) {
	bar, issues := compileString(t, `
right:
  - tclock: "{time:%H:%M}"
  - tclock: ""
  - tclock:
`)
	if len(issues) > 0 {
		t.Fatalf("unexpected issues: %v", issues.Err())
	}
	want := []string{"{time:%H:%M}", "", "{time:%H:%M}"} // the last is shipped
	for i, w := range want {
		f := bar.Right[i].Table.ResolveBlock(nil).Format
		if f == nil {
			t.Fatalf("entry %d: no format resolved", i)
		}
		if got := f.String(); got != w {
			t.Errorf("entry %d: got %q want %q", i, got, w)
		}
	}
	// A bare `- name:` is still the shipped default, not an empty format.
	if bar.Right[1].Hash == bar.Right[2].Hash {
		t.Error(`- tclock: "" and - tclock: should not hash alike`)
	}
}

// A yaml list of formats compiles into a ladder the layout can step down.
func TestFormatListCompiles(t *testing.T) {
	bar, issues := compileString(t, `
right:
  - tclock:
      format:
        - "{time:%H:%M:%S}"
        - "{time:%H:%M}"
`)
	if len(issues) > 0 {
		t.Fatalf("unexpected issues: %v", issues.Err())
	}
	f := bar.Right[0].Table.ResolveBlock(nil).Format
	if f == nil {
		t.Fatal("no format resolved")
	}
	if got := f.Levels(); got != 2 {
		t.Fatalf("got %d levels want 2", got)
	}
	// The tick has to keep up with the most detailed level on the ladder.
	if got := f.TimeGranularity(); got != time.Second {
		t.Errorf("granularity: got %v want %v", got, time.Second)
	}
}

func TestFullscreenRevealConfig(t *testing.T) {
	cases := []struct {
		name      string
		yaml      string
		wantOn    bool
		wantDelay time.Duration
		wantHide  time.Duration
		wantIssue bool
	}{
		{
			name:      "default off",
			yaml:      "right: [clock]\n",
			wantOn:    false,
			wantDelay: DefaultFullscreenRevealDelay,
			wantHide:  DefaultFullscreenRevealHideDelay,
		},
		{
			name:      "bool true",
			yaml:      "bar:\n  fullscreen_reveal: true\n",
			wantOn:    true,
			wantDelay: DefaultFullscreenRevealDelay,
			wantHide:  DefaultFullscreenRevealHideDelay,
		},
		{
			name:      "bool false",
			yaml:      "bar:\n  fullscreen_reveal: false\n",
			wantOn:    false,
			wantDelay: DefaultFullscreenRevealDelay,
			wantHide:  DefaultFullscreenRevealHideDelay,
		},
		{
			name:      "mapping implies enabled and allows zero",
			yaml:      "bar:\n  fullscreen_reveal:\n    delay: 0s\n    hide_delay: 400ms\n",
			wantOn:    true,
			wantDelay: 0,
			wantHide:  400 * time.Millisecond,
		},
		{
			name:      "mapping enabled false",
			yaml:      "bar:\n  fullscreen_reveal:\n    enabled: false\n    delay: 100ms\n",
			wantOn:    false,
			wantDelay: 100 * time.Millisecond,
			wantHide:  DefaultFullscreenRevealHideDelay,
		},
		{
			name:      "negative delay",
			yaml:      "bar:\n  fullscreen_reveal:\n    delay: -10ms\n",
			wantOn:    true,
			wantDelay: -10 * time.Millisecond,
			wantHide:  DefaultFullscreenRevealHideDelay,
			wantIssue: true,
		},
		{
			name:      "unknown key",
			yaml:      "bar:\n  fullscreen_reveal:\n    bogus: 10ms\n",
			wantOn:    true,
			wantDelay: DefaultFullscreenRevealDelay,
			wantHide:  DefaultFullscreenRevealHideDelay,
			wantIssue: true,
		},
		{
			name:      "bad type",
			yaml:      "bar:\n  fullscreen_reveal: [1, 2]\n",
			wantOn:    false,
			wantDelay: DefaultFullscreenRevealDelay,
			wantHide:  DefaultFullscreenRevealHideDelay,
			wantIssue: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, issues := Load([]byte(tc.yaml), "test.yaml")
			if (len(issues) > 0) != tc.wantIssue {
				t.Fatalf("issues=%v wantIssue=%v", issues.Err(), tc.wantIssue)
			}
			got := f.Bar.FullscreenReveal
			if got.On != tc.wantOn || got.Val.Delay.Go() != tc.wantDelay || got.Val.HideDelay.Go() != tc.wantHide {
				t.Fatalf("got %+v, want on=%v delay=%v hide=%v", got, tc.wantOn, tc.wantDelay, tc.wantHide)
			}
			if !tc.wantIssue {
				if got.Val.Duration.Go() != DefaultFullscreenRevealDuration {
					t.Fatalf("default duration = %v, want %v", got.Val.Duration, DefaultFullscreenRevealDuration)
				}
				if got.Val.Effect.Name != DefaultFullscreenRevealEffect {
					t.Fatalf("default effect = %q, want %q", got.Val.Effect.Name, DefaultFullscreenRevealEffect)
				}
			}
		})
	}

	t.Run("effect aliases, params, none, and duration", func(t *testing.T) {
		f, issues := Load([]byte("bar:\n  fullscreen_reveal:\n    duration: 180ms\n    effect: drop\n"), "test.yaml")
		if len(issues) > 0 {
			t.Fatalf("unexpected issues: %v", issues.Err())
		}
		if f.Bar.FullscreenReveal.Val.Duration.Go() != 180*time.Millisecond || f.Bar.FullscreenReveal.Val.Effect.Name != "reveal.drop" {
			t.Fatalf("got %+v", f.Bar.FullscreenReveal)
		}

		f, issues = Load([]byte("bar:\n  fullscreen_reveal:\n    effect:\n      drop:\n        tint: \"#ff8800\"\n        spread: 0.5\n"), "test.yaml")
		if len(issues) > 0 {
			t.Fatalf("unexpected issues: %v", issues.Err())
		}
		ef := f.Bar.FullscreenReveal.Val.Effect
		if ef.Name != "reveal.drop" || ef.Params["tint"].Color != "#ff8800" || len(ef.Params["spread"].Nums) != 1 || ef.Params["spread"].Nums[0] != 0.5 {
			t.Fatalf("got effect %+v", ef)
		}

		for _, off := range []string{"none", "false", "~"} {
			f, issues = Load([]byte("bar:\n  fullscreen_reveal:\n    effect: "+off+"\n"), "test.yaml")
			if len(issues) > 0 {
				t.Fatalf("effect %s: unexpected issues: %v", off, issues.Err())
			}
			if f.Bar.FullscreenReveal.Val.Effect.Name != "" {
				t.Fatalf("effect %s: got %q, want empty", off, f.Bar.FullscreenReveal.Val.Effect.Name)
			}
		}

		_, issues = Load([]byte("bar:\n  fullscreen_reveal:\n    duration: -5ms\n"), "test.yaml")
		if len(issues) == 0 {
			t.Fatal("expected issue on negative duration")
		}
		_, issues = Load([]byte("bar:\n  fullscreen_reveal:\n    effect: BadName\n"), "test.yaml")
		if len(issues) == 0 {
			t.Fatal("expected issue on bad effect name")
		}
	})
}

func TestHoverDelay(t *testing.T) {
	bar, issues := compileString(t, `
bar: { menus: { switch_on_hover: true } }
left:
  - tvolume: { on: { hover: { verb: toggle-mute, delay: 400ms } } }
`)
	if len(issues) != 0 {
		t.Fatal(issues.Err())
	}
	if d := bar.Left[0].On["hover"][0].Delay; d == nil || d.Go() != 400*time.Millisecond {
		t.Errorf("delay = %v", d)
	}
	if !bar.Settings.Menus.SwitchOnHover {
		t.Error("switch_on_hover is off")
	}
	for _, src := range []string{
		"left: [{tvolume: {on: {left: {verb: toggle-mute, delay: 1s}}}}]",
		"left: [{tvolume: {on: {hover: {verb: toggle-mute, delay: -1s}}}}]",
		"left: [{group: {on: {hover: {run: true, delay: 1s}}, modules: [tclock]}}]",
	} {
		if _, issues := compileString(t, src); len(issues) != 1 || !strings.Contains(issues.Err().Error(), "delay") {
			t.Errorf("%s: %v", src, issues.Err())
		}
	}
}

func TestMenuMargin(t *testing.T) {
	px := func(v int) module.Length { return module.Length{Value: v, Px: true} }
	for src, want := range map[string]MenuMargin{
		"left: []":                                {px(12), px(12)},
		"bar: { menus: { margin: 0 } }":           {},
		"bar: { menus: { margin: \"8px\" } }":     {px(8), px(8)},
		"bar: { menus: { margin: { menu: 2 } } }": {module.Length{Value: 2}, px(12)},
		"bar: { menus: { margin: { menu: 0 } } }\noutputs: { DP-1: { bar: { menus: { margin: { tooltip: 4px } } } } }": {module.Length{}, px(4)},
	} {
		bar, issues := compileFor(t, src, "DP-1")
		if len(issues) > 0 {
			t.Fatal(issues.Err())
		}
		if got := bar.Settings.Menus.Margin; got != want {
			t.Errorf("%s: %+v, want %+v", src, got, want)
		}
	}
	for _, src := range []string{
		"bar: { menus: { margin: -4px } }",
		"bar: { menus: { margin: [1, 2] } }",
		"bar: { menus: { margin: { top: 4px } } }",
	} {
		if _, issues := compileString(t, src); len(issues) != 1 {
			t.Errorf("%s: want one issue, got %v", src, issues.Err())
		}
	}
}

func TestMenuAlign(t *testing.T) {
	str := func(a MenuAlign) string { return a.Click.String() + ", " + a.Hover.String() }
	for src, want := range map[string]string{
		"left: []":                              "pointer start, module center",
		"bar: { menus: { align: module end } }": "module end, module end",
		"bar: { menus: { align: { hover: bar center } } }":                                                                      "pointer start, bar center",
		"bar: { menus: { align: { click: bar start } } }\noutputs: { DP-1: { bar: { menus: { align: { hover: bar end } } } } }": "bar start, bar end",
	} {
		bar, issues := compileFor(t, src, "DP-1")
		if len(issues) > 0 {
			t.Fatal(issues.Err())
		}
		if got := str(bar.Settings.Menus.Align); got != want {
			t.Errorf("%s: %s, want %s", src, got, want)
		}
	}
	bar := mustClean(t, "left: [{tvolume: {on: {right: {verb: tmenu, align: bar end}}}}]")
	if a := bar.Left[0].On["right"][0].Align.String(); a != "bar end" {
		t.Errorf("binding align = %q", a)
	}
	for _, src := range []string{
		"bar: { menus: { align: center } }",
		"bar: { menus: { align: center module } }",
		"bar: { menus: { align: ~ } }",
		"bar: { menus: { align: { press: bar end } } }",
		"left: [{tvolume: {on: {right: {verb: tmenu, align: left}}}}]",
		"left: [{tvolume: {on: {right: {verb: toggle-mute, align: bar end}}}}]",
		"left: [{tvolume: {on: {right: {run: x, align: bar end}}}}]",
		"left: [{group: {on: {left: {run: x, align: bar end}}, modules: [tclock]}}]",
	} {
		if _, issues := compileString(t, src); len(issues) != 1 {
			t.Errorf("%s: want one issue, got %v", src, issues.Err())
		}
	}
}
