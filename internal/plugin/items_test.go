// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/module"
)

const itemsManifest = `
name: demo
command: ./run.sh
protocol: 1
items: true
events: [hover, mouse]
effects: [meter, demo.wave]
placeholders:
  left: time left
states:
  running: it runs
verbs:
  menu: { doc: a menu, menu: true }
`

const waveSlang = `#language slang 2026
import pawbar_v1;
struct Params { [Range(0, 1)] float speed; float4 tint; };
float4
draw(float4 color, Ctx c, Params p) { return color; }
`

func loadItems(t *testing.T, manifest, script string) (*Manifest, error) {
	t.Helper()
	dir := write(t, manifest, script)
	if err := os.Mkdir(filepath.Join(dir, "effects"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "effects", "wave.slang"), []byte(waveSlang), 0o644); err != nil {
		t.Fatal(err)
	}
	return Load(dir)
}

func TestItems(t *testing.T) {
	m, err := loadItems(t, itemsManifest, listen)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	pic := base64.StdEncoding.EncodeToString(b.Bytes())

	msg, warn, err := m.parseLine([]byte(`{"type":"render","items":[
		{"id":"web","data":{"left":"a"},"states":["running"],"effects":{"demo.wave":{"speed":0.5,"tint":"#ff0000"},"meter":{"level":1}}},
		{"id":"db","icon":{"png":"` + pic + `","cells":3}}]}`))
	if err != nil || len(warn) > 0 {
		t.Fatalf("%v, warnings %q", err, warn)
	}
	web, db := msg.render.Items[0], msg.render.Items[1]
	if web.ID != "web" || web.Data["left"] != "a" || !slices.Equal(web.States, []string{"running"}) {
		t.Errorf("web = %+v", web)
	}
	if len(web.Effects) != 2 || web.Effects[0].String() != "meter(level=1)" || web.Effects[1].String() != "demo.wave(speed=0.5 tint=#ff0000)" {
		t.Errorf("effects = %v", web.Effects)
	}
	if db.Data != nil || db.Icon == nil || db.Icon.Cells != 3 || !strings.HasPrefix(db.Icon.key, "png:") {
		t.Errorf("db = %+v", db)
	}

	for line, want := range map[string]string{
		`{"type":"render","items":[{"data":{"left":"a"}}]}`:                                     "has no id",
		`{"type":"render","items":[{"id":"a","data":{"left":1}},{"id":"a","data":{"left":1}}]}`: "two items",
		`{"type":"render","data":{"left":"a"}}`:                                                 "goes in each of the items",
		`{"type":"render","items":[{"id":"a","icon":{}}]}`:                                      "needs a name, a path or a png",
		`{"type":"render","items":[{"id":"a","icon":{"png":"aGk="}}]}`:                          "not a png",
		`{"type":"render","items":[{"id":"a","icon":{"name":"x"},"effects":{"glow":{}}}]}`:      `effect "glow" is not in plugin.yaml`,
		`{"type":"trigger","item":"a","effect":"meter","set":{"levle":1}}`:                      "no such value",
		`{"type":"trigger","item":"a","effect":"demo.wave","set":{"tint":[1,2]}}`:               "takes 4 numbers, got 2",
		`{"type":"trigger","item":"a","effect":"demo.wave","set":{"speed":"#ff0000"}}`:          "not a color",
		`{"type":"trigger","effect":"meter"}`:                                                   `without "item"`,
		`{"type":"menu","items":[]}`:                                                            `without "open"`,
		`{"type":"menu","open":1,"items":[{"label":"x"}]}`:                                      "has no id",
	} {
		_, warn, err := m.parseLine([]byte(line))
		if err != nil || !strings.Contains(strings.Join(warn, "\n"), want) {
			t.Errorf("%s\n warned %q, %v, want %q", line, warn, err, want)
		}
	}
}

func TestEffectsInManifest(t *testing.T) {
	for effects, want := range map[string]string{
		"demo.nope": "there is no effects/nope.slang",
		"wave":      "your own is called demo.wave",
		"Bad":       "not a name an effect can have",
	} {
		_, err := loadItems(t, strings.Replace(itemsManifest, "[meter, demo.wave]", "["+effects+"]", 1), listen)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("effects: [%s] gave %v, want %q", effects, err, want)
		}
	}
	m, err := loadItems(t, strings.Replace(itemsManifest, "[meter, demo.wave]", "[someones]", 1), listen)
	if err != nil || len(m.Warnings) != 2 {
		t.Errorf("warnings %q, %v", m.Warnings, err)
	}
}

func TestEvents(t *testing.T) {
	m, err := loadItems(t, itemsManifest, listen)
	if err != nil {
		t.Fatal(err)
	}
	h := testPool(t).Attach(m, "e", nil, on1)
	h.Hover("web", true)
	h.Mouse(module.Mouse{Kind: "motion", Region: "web", XPixel: 15, YPixel: 9, Module: image.Rect(10, 4, 30, 24)})
	h.Mouse(module.Mouse{Kind: "press", Button: "scroll-up"})
	until(t, "the events arrive", func() bool { return len(heard(m, "mouse")) == 2 })
	if v := heard(m, "hover"); len(v) != 1 || v[0]["item"] != "web" || v[0]["in"] != true || v[0]["monitor"] != "one" {
		t.Errorf("hover = %v", v)
	}
	v := heard(m, "mouse")
	if v[0]["kind"] != "move" || v[0]["x"] != 5.0 || v[0]["y"] != 5.0 || v[1]["kind"] != "wheel" {
		t.Errorf("mouse = %v", v)
	}
}

func TestTriggersReachEveryBarOnce(t *testing.T) {
	m, err := loadItems(t, itemsManifest, `read -r l
echo '{"type":"trigger","item":"web","effect":"meter","set":{"level":1}}'
echo '{"type":"render","items":[{"id":"web","data":{"left":"x"}}]}'
cat > /dev/null
`)
	if err != nil {
		t.Fatal(err)
	}
	p := testPool(t)
	for _, h := range []*Holder{p.Attach(m, "e", nil, on1), p.Attach(m, "e", nil, on2)} {
		var fires []fire
		until(t, "a render", func() bool {
			v := h.View()
			fires = append(fires, v.fires...)
			return v.Render != nil
		})
		if len(fires) != 1 || fires[0].item != "web" || fires[0].Name != "meter" {
			t.Errorf("fires = %+v", fires)
		}
		if more := h.View().fires; len(more) > 0 {
			t.Errorf("fired again: %+v", more)
		}
	}
}

// fakeMenus is a bar's menus, one at a time, the same key toggling.
type fakeMenus struct {
	mu   sync.Mutex
	cur  *fakeMenu
	seen int
}

type fakeMenu struct {
	all  *fakeMenus
	l    *menu.List
	at   menu.Anchor
	rows []menu.Item
	once sync.Once
	done chan struct{}
}

func (f *fakeMenus) Open(menu.Anchor, menu.Spec) error      { return nil }
func (f *fakeMenus) OpenList(menu.Anchor, *menu.List) error { return nil }

func (f *fakeMenus) OpenListH(at menu.Anchor, l *menu.List) (menu.ListHandle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen++
	if f.cur != nil && f.cur.l.Key == l.Key {
		go f.cur.Close()
		return nil, nil
	}
	f.cur = &fakeMenu{all: f, l: l, at: at, rows: l.Items, done: make(chan struct{})}
	return f.cur, nil
}

func (f *fakeMenus) up() *fakeMenu {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cur
}

func (m *fakeMenu) Done() <-chan struct{} { return m.done }

func (m *fakeMenu) Close() {
	m.once.Do(func() {
		m.all.mu.Lock()
		m.all.cur = nil
		m.all.mu.Unlock()
		close(m.done)
	})
}

func (m *fakeMenu) Update(rows []menu.Item) {
	m.all.mu.Lock()
	defer m.all.mu.Unlock()
	m.rows = rows
}

func (m *fakeMenu) row(i int) menu.Item {
	m.all.mu.Lock()
	defer m.all.mu.Unlock()
	return m.rows[i]
}

const menuScript = `while read -r l; do
	echo "$l" >> heard
	n=$(echo "$l" | sed -n 's/.*"open":\([0-9]*\).*/\1/p')
	case $l in
	*'"type":"verb"'*) echo '{"type":"menu","open":'$n',"items":[{"id":"go","label":"Go","toggle":"check","checked":true},{"separator":true},{"id":"more","label":"More","submenu":true},{"label":"Now","submenu":[{"id":"in","label":"In"}]}]}' ;;
	*'"id":"go"'*) echo '{"type":"menu","open":'$n',"items":[{"id":"new","label":"New"}]}' ;;
	*'"id":"new"'*) echo '{"type":"menu_close","open":'$n'}' ;;
	*menu_load*) echo '{"type":"submenu","open":'$n',"id":"more","items":[{"id":"work","label":"Work"}]}' ;;
	esac
done
`

func menuSetup(t *testing.T, script string) (*Manifest, *Holder, *fakeMenus, func()) {
	t.Helper()
	m := load(t, script)
	h := testPool(t).Attach(m, "e", opts(1, 1), on1)
	f := &fakeMenus{}
	h.SetMenus(func() menu.Menus { return f }, func(fn func()) { go fn() })
	v, _ := m.verb("menu")
	return m, h, f, func() {
		t.Helper()
		if err := h.Verb(v, module.VerbArgs{Button: "left", XPixel: 40}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestListMenu(t *testing.T) {
	m, _, f, click := menuSetup(t, menuScript)
	click()
	until(t, "the menu opens", func() bool { return f.up() != nil })
	up := f.up()
	if up.at.XPixel != 40 {
		t.Errorf("opened at %+v", up.at)
	}
	if r := up.row(0); r.Label != "Go" || r.Toggle != menu.ToggleCheck || !r.Checked {
		t.Errorf("row = %+v", r)
	}
	if r := up.row(3); len(r.Submenu) != 1 || r.Submenu[0].OnClick == nil || r.OnClick != nil {
		t.Errorf("row with rows = %+v", r)
	}
	if sub := up.row(2).LoadSubmenu(); len(sub) != 1 || sub[0].Label != "Work" {
		t.Errorf("submenu = %+v", sub)
	}
	up.row(0).OnClick()
	until(t, "the menu updates", func() bool { return up.row(0).Label == "New" })
	up.row(0).OnClick()
	until(t, "the plugin closes it", func() bool { return f.up() == nil })
	until(t, "menu_closed", func() bool { return len(heard(m, "menu_closed")) == 1 })

	// the second click closes what the first opened, both numbers end
	click()
	until(t, "the menu opens again", func() bool { return f.up() != nil })
	click()
	until(t, "both end", func() bool { return len(heard(m, "menu_closed")) == 3 })
	if f.up() != nil {
		t.Error("still open")
	}
}

func TestMenuNobodyAskedFor(t *testing.T) {
	_, _, f, click := menuSetup(t, `echo '{"type":"menu","open":7,"items":[{"id":"a","label":"A"}]}'
read -r init; read -r verb
echo '{"type":"menu","open":1,"items":[{"id":"a","label":"A"}]}'
cat > /dev/null
`)
	click()
	until(t, "the one asked for opens", func() bool { return f.up() != nil })
	if f.seen != 1 {
		t.Errorf("%d menus opened", f.seen)
	}
}

func TestMenusGoWithTheirBarAndPlugin(t *testing.T) {
	m, h, f, click := menuSetup(t, menuScript)
	click()
	until(t, "the menu opens", func() bool { return f.up() != nil })
	h.Release()
	until(t, "it closes with the bar", func() bool { return f.up() == nil })
	until(t, "the plugin hears it", func() bool { return len(heard(m, "menu_closed")) == 1 })

	_, _, f, click = menuSetup(t, `read -r init; read -r verb
echo '{"type":"menu","open":1,"items":[{"id":"a","label":"A"}]}'
read -r click
`)
	click()
	until(t, "the menu opens", func() bool { return f.up() != nil })
	f.up().row(0).OnClick()
	until(t, "it closes when the plugin exits", func() bool { return f.up() == nil })
}

type fxHost struct {
	set  *effects.Set
	logs []string
}

func (h *fxHost) Name() string                           { return "demo" }
func (h *fxHost) Logf(f string, _ ...any)                { h.logs = append(h.logs, f) }
func (h *fxHost) SetState(string, bool)                  {}
func (h *fxHost) States() []string                       { return nil }
func (h *fxHost) Block() module.Block                    { return module.Block{} }
func (h *fxHost) Refresh()                               {}
func (h *fxHost) Go(fn func())                           { go fn() }
func (h *fxHost) SubscriptionAdded(*module.Subscription) {}
func (h *fxHost) Menus() menu.Menus                      { return nil }
func (h *fxHost) Monitor() module.Monitor                { return module.Monitor{} }
func (h *fxHost) IconBox(int, string) int                { return 0 }
func (h *fxHost) CellSize() (float64, float64)           { return 0, 0 }
func (h *fxHost) EffectSet() *effects.Set                { return h.set }
func (h *fxHost) Fail(msg string)                        { h.logs = append(h.logs, "FAIL "+msg) }

const loadedEffects = `{"version": 6, "effects": [
	{"name": "meter", "decl": {"trigger": 300, "params": [{"name": "strength", "kind": "float", "n": 1, "offset": 0}], "state": [
		{"name": "level", "n": 1, "mode": "target", "half": 100, "lo": 0, "hi": 1, "slot": 0}]}},
	{"name": "demo.wave", "decl": {"params": [{"name": "speed", "kind": "float", "n": 1, "offset": 0}]}}
]}`

func TestEffectsPerItem(t *testing.T) {
	m, err := loadItems(t, itemsManifest, listen)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "effects.json"), []byte(loadedEffects), 0o644); err != nil {
		t.Fatal(err)
	}
	set, err := effects.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	host := &fxHost{set: set}
	p := painted{ctx: module.NewCtxCore(host, nil)}
	paint := func(r *Render) (n []int) {
		if !p.begin(r) {
			t.Fatal("no effects")
		}
		for _, it := range r.Items {
			n = append(n, len(p.item(m, r, it)))
		}
		p.end()
		return n
	}
	level := func(v float64) []EffectUse {
		return []EffectUse{{Name: "meter", Values: map[string]EffectValue{"level": {Nums: []float64{v}}}}}
	}
	r := &Render{Items: []Item{{ID: "a", Effects: level(0.2)}, {ID: "b", Effects: level(0.8)}, {ID: "c"}}}
	if got := paint(r); !slices.Equal(got, []int{1, 1, 0}) {
		t.Fatalf("painted %v", got)
	}
	a, _, _ := p.inst.Get("a", "meter")
	b, _, _ := p.inst.Get("b", "meter")
	if a == b || a.Params.Equal(b.Params) || !a.Start.IsZero() {
		t.Error("items share an effect, or it fired by itself")
	}

	// the same item keeps its instance, or nothing would ease
	paint(&Render{Items: []Item{{ID: "a", Effects: level(0.4)}}})
	if again, made, _ := p.inst.Get("a", "meter"); made || again != a {
		t.Error("the instance did not last")
	}
	if _, made, _ := p.inst.Get("b", "meter"); !made {
		t.Error("an item that is gone kept its instance")
	}

	// a trigger draws an effect the render lacks, until it ended
	r = &Render{Items: []Item{{ID: "c"}}}
	p.waits = []fire{{item: "c", EffectUse: EffectUse{Name: "meter"}}, {item: "c", EffectUse: EffectUse{Name: "demo.wave"}}}
	if got := paint(r); !slices.Equal(got, []int{1}) {
		t.Errorf("triggered: painted %v", got)
	}
	c, _, _ := p.inst.Get("c", "meter")
	if time.Since(c.Start) > time.Second {
		t.Error("the trigger did not start it")
	}
	if got := paint(r); !slices.Equal(got, []int{1}) {
		t.Errorf("while it runs: painted %v", got)
	}
	time.Sleep(320 * time.Millisecond)
	if got := paint(r); !slices.Equal(got, []int{0}) {
		t.Errorf("after it ended: painted %v", got)
	}
	if len(host.logs) != 1 || strings.HasPrefix(host.logs[0], "FAIL") {
		t.Errorf("logs %q", host.logs)
	}
}
