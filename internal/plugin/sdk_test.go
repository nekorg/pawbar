// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/module"
	"golang.org/x/sys/unix"
)

const sdkDir = "../../sdk"

// protocolSchema checks messages against sdk/protocol.schema.json.
type protocolSchema struct{ defs map[string]any }

func loadSchema(t *testing.T) *protocolSchema {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(sdkDir, "protocol.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Defs map[string]any `json:"$defs"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return &protocolSchema{s.Defs}
}

func (p *protocolSchema) def(name string) map[string]any { return p.defs[name].(map[string]any) }

func (p *protocolSchema) line(def, line string) error {
	var v any
	if err := json.Unmarshal([]byte(line), &v); err != nil {
		return err
	}
	return p.check(p.def(def), v, "message")
}

// check is stricter than json schema: what isn't in it is a mistake, ours or
// the schema's.
func (p *protocolSchema) check(s map[string]any, v any, at string) error {
	if ref, ok := s["$ref"].(string); ok {
		return p.check(p.def(strings.TrimPrefix(ref, "#/$defs/")), v, at)
	}
	if one, ok := s["oneOf"].([]any); ok {
		var errs []error
		for _, o := range one {
			err := p.check(o.(map[string]any), v, at)
			if err == nil {
				return nil
			}
			errs = append(errs, err)
		}
		return errors.Join(errs...)
	}
	if c, ok := s["const"]; ok && c != v {
		return fmt.Errorf("%s: %v is not %v", at, v, c)
	}
	if e, ok := s["enum"].([]any); ok && !slices.Contains(e, v) {
		return fmt.Errorf("%s: %v is not one of %v", at, v, e)
	}
	kind := map[reflect.Kind]string{
		reflect.String: "string", reflect.Bool: "boolean", reflect.Float64: "number",
		reflect.Slice: "array", reflect.Map: "object", reflect.Invalid: "null",
	}[reflect.ValueOf(v).Kind()]
	types, _ := s["type"].([]any)
	if t, ok := s["type"].(string); ok {
		types = []any{t}
	}
	whole := kind == "number" && v == float64(int(v.(float64)))
	if len(types) > 0 && !slices.Contains(types, any(kind)) && !(whole && slices.Contains(types, any("integer"))) {
		return fmt.Errorf("%s: %v is not a %v", at, v, types)
	}
	switch v := v.(type) {
	case []any:
		if n, ok := s["minItems"].(float64); ok && len(v) != int(n) {
			return fmt.Errorf("%s: %d of %v", at, len(v), n)
		}
		items, _ := s["items"].(map[string]any)
		for i, e := range v {
			if err := p.check(items, e, fmt.Sprintf("%s[%d]", at, i)); err != nil {
				return err
			}
		}
	case map[string]any:
		req, _ := s["required"].([]any)
		for _, r := range req {
			if _, ok := v[r.(string)]; !ok {
				return fmt.Errorf("%s: no %s", at, r)
			}
		}
		props, _ := s["properties"].(map[string]any)
		for k, e := range v {
			q, ok := props[k].(map[string]any)
			if !ok {
				if q, ok = s["additionalProperties"].(map[string]any); !ok {
					return fmt.Errorf("%s: %s is not in the schema", at, k)
				}
			}
			if err := p.check(q, e, at+"."+k); err != nil {
				return err
			}
		}
	}
	return nil
}

// TestSchemaSends holds the messages pawbar sends against the schema, field by
// field.
func TestSchemaSends(t *testing.T) {
	p := loadSchema(t)
	var left []string
	for _, r := range p.def("ToPlugin")["oneOf"].([]any) {
		left = append(left, strings.TrimPrefix(r.(map[string]any)["$ref"].(string), "#/$defs/"))
	}
	for def, v := range map[string]any{
		"Init": initMsg{}, "OptionsChanged": optionsMsg{}, "Verb": verbMsg{}, "Hover": hoverMsg{},
		"Mouse": mouseMsg{}, "MonitorsChanged": monitorsMsg{}, "Wake": wakeMsg{}, "MenuTTY": ttyMsg{},
		"Ping": pingMsg{}, "Monitor": monitorMsg{}, "Theme": themeMsg{}, "Colors": colorsMsg{},
		"MenuClick": menuMsg{}, "MenuLoad": menuMsg{}, "MenuClosed": menuMsg{},
	} {
		left = slices.DeleteFunc(left, func(s string) bool { return s == def })
		have := map[string]bool{}
		var walk func(reflect.Type)
		walk = func(typ reflect.Type) {
			for i := range typ.NumField() {
				f := typ.Field(i)
				if f.Anonymous {
					walk(f.Type)
					continue
				}
				name, omit, _ := strings.Cut(f.Tag.Get("json"), ",")
				have[name] = omit == ""
			}
		}
		walk(reflect.TypeOf(v))
		if def == "MenuClosed" {
			delete(have, "id")
		} else if _, ok := v.(menuMsg); ok {
			have["id"] = true
		}
		s := p.def(def)
		want := map[string]bool{}
		req, _ := s["required"].([]any)
		for name := range s["properties"].(map[string]any) {
			want[name] = slices.Contains(req, any(name))
		}
		if !maps.Equal(have, want) {
			t.Errorf("%s: pawbar sends (true: always) %v\nthe schema has %v", def, have, want)
		}
	}
	if len(left) > 0 {
		t.Errorf("not checked: %v", left)
	}
}

// TestSchemaReads gives every field of every message a value that makes no
// sense. pawbar has something to say about those it reads.
func TestSchemaReads(t *testing.T) {
	p := loadSchema(t)
	m := load(t, listen)
	m.Effects = []string{"meter"}
	fine := map[string]string{
		"open": "1", "id": `"x"`, "items": `[]`, "width": "1", "height": "1", "in": "true",
		"effect": `"meter"`, "text": `"x"`, "label": `"x"`, "name": `"x"`,
	}
	quiet := []string{"icon.cells"} // wrong ones are 2
	message := func(kind string, req []any, more string) string {
		out := `{"type":"` + kind + `"`
		for _, r := range req {
			if r != "type" && !strings.Contains(more, fmt.Sprintf("%q:", r)) {
				out += fmt.Sprintf(`,"%s":%s`, r, fine[r.(string)])
			}
		}
		return out + more + "}"
	}
	try := func(where, line string, items bool) {
		m.Items = items
		_, warns, err := m.parseLine([]byte(line))
		if err != nil {
			t.Errorf("%s: %v", line, err)
		}
		if len(warns) == 0 && !slices.Contains(quiet, where) {
			t.Errorf("pawbar does not mind %s, does it read %s?", line, where)
		}
	}
	bogus := func(s any) string {
		if q := s.(map[string]any); q["type"] == "object" || q["$ref"] != nil {
			return "7"
		}
		return `{"a":{}}`
	}
	for _, r := range p.def("FromPlugin")["oneOf"].([]any) {
		s := p.def(strings.TrimPrefix(r.(map[string]any)["$ref"].(string), "#/$defs/"))
		props := s["properties"].(map[string]any)
		kind := props["type"].(map[string]any)["const"].(string)
		req, _ := s["required"].([]any)
		for name, q := range props {
			if name != "type" {
				where := kind + "." + name
				try(where, message(kind, req, fmt.Sprintf(`,"%s":%s`, name, bogus(q))), where == "render.items")
			}
		}
	}
	for name, q := range p.def("Item")["properties"].(map[string]any) {
		try("item."+name, fmt.Sprintf(`{"type":"render","items":[{"%s":%s}]}`, name, bogus(q)), true)
	}
	for name, q := range p.def("Icon")["properties"].(map[string]any) {
		try("icon."+name, fmt.Sprintf(`{"type":"render","icon":{"%s":%s}}`, name, bogus(q)), false)
	}
	for name, q := range p.def("Row")["properties"].(map[string]any) {
		try("row."+name, fmt.Sprintf(`{"type":"menu","open":1,"items":[{"id":"x","%s":%s}]}`, name, bogus(q)), false)
	}
}

const allManifest = `
name: demo
command: %s
protocol: 1
items: true
events: [hover, mouse]
effects: [meter]
options:
  tick: { type: duration, live: true }
  name: { type: string }
  tint: { type: color }
  share: { type: percent }
  list: { type: list }
placeholders: { last: what happened, n: ticks, at: { type: time, doc: when }, yes: a bool }
states: { on: always }
verbs:
  menu: { doc: a, menu: true }
  draw: { doc: a, menu: true }
  update: a
  shut: a
  gone: a
  args: a
  fire: a
  fail: a
  slow: a
  print: a
  crash: a
  nobody: a
`

func sdkPlugins(t *testing.T) map[string]string {
	t.Helper()
	abs, err := filepath.Abs(sdkDir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	bin := filepath.Join(t.TempDir(), "all")
	cmd := exec.Command("go", "build", "-o", bin, "./testdata/all")
	cmd.Dir = filepath.Join(abs, "go")
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=", "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	out["go"] = bin
	if py, err := exec.LookPath("python3"); err == nil {
		t.Setenv("PAWBAR_PY", filepath.Join(abs, "python"))
		t.Setenv("PYTHONDONTWRITEBYTECODE", "1")
		out["python"] = fmt.Sprintf("[%s, %s]", py, filepath.Join(abs, "python/testdata/all.py"))
	}
	return out
}

func openPty(t *testing.T) (*os.File, string) {
	t.Helper()
	f, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { f.Close() })
	fd := int(f.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	return f, fmt.Sprintf("/dev/pts/%d", n)
}

func all(m *fakeMenu) []menu.Item {
	m.all.mu.Lock()
	defer m.all.mu.Unlock()
	return slices.Clone(m.rows)
}

// TestSDKs puts both SDKs through everything a bar can do to a plugin.
func TestSDKs(t *testing.T) {
	p := loadSchema(t)
	for lang, command := range sdkPlugins(t) {
		t.Run(lang, func(t *testing.T) {
			m, err := Load(write(t, fmt.Sprintf(allManifest, command), ""))
			if err != nil {
				t.Fatal(err)
			}
			var mu sync.Mutex
			var said, wrong []string
			pool := testPool(t)
			pool.Trace = func(dir byte, line string) {
				mu.Lock()
				defer mu.Unlock()
				said = append(said, string(dir)+" "+line)
				switch dir {
				case '>', '<':
					def := map[byte]string{'>': "ToPlugin", '<': "FromPlugin"}[dir]
					if err := p.line(def, line); err != nil {
						wrong = append(wrong, fmt.Sprintf("%c %s\n%v", dir, line, err))
					}
				case '!':
					if strings.Contains(line, "starting it again") {
						return // the crash below
					}
					wrong = append(wrong, line)
				}
			}
			t.Cleanup(func() {
				if t.Failed() {
					mu.Lock()
					t.Log(strings.Join(said, "\n"))
					mu.Unlock()
				}
			})
			count := func(s string) (n int) {
				mu.Lock()
				defer mu.Unlock()
				for _, l := range said {
					if strings.Contains(l, s) {
						n++
					}
				}
				return n
			}
			o := map[string]any{"tick": 0.0, "name": "x", "tint": "#ff0000", "share": 40, "list": []string{"a", "b"}}
			h := pool.Attach(m, "e", o, monitorMsg{Name: "one", Scale: 1, CellWidth: 9, CellHeight: 20})
			pty, path := openPty(t)
			f := &fakeTTYs{path: path}
			h.SetMenus(func() menu.Menus { return f }, func(fn func()) { go fn() })
			last := func(want string) {
				t.Helper()
				until(t, want, func() bool {
					r := h.View().Render
					return r != nil && len(r.Items) == 1 && r.Items[0].Data["last"] == want
				})
			}
			verb := func(name string, a module.VerbArgs) {
				t.Helper()
				v, _ := m.verb(name)
				if err := h.Verb(v, a); err != nil {
					t.Fatal(err)
				}
			}
			run := func(name string) { t.Helper(); verb(name, module.VerbArgs{Button: "left"}) }

			last("init x #ff0000 40 [a b] 1")
			it := h.View().Render.Items[0]
			if it.ID != "a" || it.Data["yes"] != true || !it.Data["at"].(time.Time).Equal(time.Unix(1500, 0)) ||
				!slices.Equal(it.States, []string{"on"}) || it.Icon == nil || it.Icon.Cells != 3 ||
				len(it.Effects) != 1 || it.Effects[0].String() != "meter(level=0.5)" {
				t.Errorf("item = %+v", it)
			}

			h.Hover("a", true)
			last("hover a true")
			h.Mouse(module.Mouse{Kind: "press", Button: "left", Region: "a", XPixel: 15, YPixel: 9, Module: image.Rect(10, 4, 30, 24)})
			last("mouse a press left 5 5")
			h.SetMonitor(monitorMsg{Name: "one", Scale: 2, CellWidth: 9.5, CellHeight: 20})
			last("monitors 1 9.5")
			h.Wake()
			last("wake")
			verb("args", module.VerbArgs{Args: []string{"b", "c d"}, Button: "scroll-up", Region: "a", Steps: 0.5, Hover: true})
			last("args b+c d scroll-up a true 0.5")
			run("slow")
			last("slow done")
			run("fire")
			until(t, "a trigger", func() bool { return count(`< {"type":"trigger","effect":"meter","item":"a","set":{"level":1}}`) == 1 })
			run("print")
			until(t, "the print in the log", func() bool { return count("| stray words") == 1 })
			run("crash")
			until(t, "the crash", func() bool { return h.View().Err != "" })
			until(t, "why", func() bool { return count("no handler for this") > 0 })
			until(t, "another try", func() bool { return h.View().Err == "" })
			last("init x #ff0000 40 [a b] 1")

			n := count(`< {"type":"render"`)
			run("print")
			run("args")
			last("args  left  false 0")
			if got := count(`< {"type":"render"`); got != n+1 {
				t.Errorf("%d renders for one change", got-n)
			}

			o = maps.Clone(o)
			o["tick"] = 0.02
			h.SetOptions(o, o)
			last("options 20")
			until(t, "ticks", func() bool { n, _ := h.View().Render.Items[0].Data["n"].(int); return n > 3 })
			o = maps.Clone(o)
			o["tick"] = 0.0
			h.SetOptions(o, o)
			last("options 0")

			run("fail")
			until(t, "the error", func() bool { return h.View().Err == "broken <on> purpose" })
			h.Hover("a", true)
			until(t, "the error is over", func() bool { return h.View().Err == "" })
			run("nobody")
			until(t, "the missing verb", func() bool {
				return strings.Contains(h.View().Err, `"nobody"`) || strings.Contains(h.View().Err, "'nobody'")
			})

			// a list menu
			run("menu")
			until(t, "the menu opens", func() bool { return f.up() != nil })
			first := f.up()
			if rows := all(first); len(rows) != 5 || rows[0].Label != "first" || !rows[0].Checked || rows[0].IconName != "firefox" ||
				rows[0].Toggle != menu.ToggleRadio || !rows[1].Separator || len(rows[2].Submenu) != 1 || !rows[3].HasSubmenu ||
				!rows[4].Disabled || rows[4].Glyph != "x" {
				t.Errorf("rows = %+v", rows)
			}
			if sub := all(first)[3].LoadSubmenu(); len(sub) != 1 || sub[0].Label != "from more" {
				t.Errorf("loaded %+v", sub)
			}
			all(first)[2].Submenu[0].OnClick()
			last("picked in")
			run("update")
			until(t, "new rows", func() bool { return all(first)[0].Label == "second" })
			run("gone")
			last("gone false")
			run("shut")
			until(t, "menu_closed", func() bool { return count(`> {"type":"menu_closed"`) == 1 })
			run("gone")
			last("gone true")

			// menus it draws
			var smu sync.Mutex
			var screen bytes.Buffer
			go func() {
				b := make([]byte, 4096)
				for {
					n, err := pty.Read(b)
					if errors.Is(err, unix.EIO) {
						time.Sleep(5 * time.Millisecond)
						continue
					}
					if err != nil {
						return
					}
					smu.Lock()
					screen.Write(b[:n])
					smu.Unlock()
				}
			}()
			shown := func(want string) {
				t.Helper()
				until(t, want, func() bool { smu.Lock(); defer smu.Unlock(); return strings.Contains(screen.String(), want) })
				smu.Lock()
				screen.Reset()
				smu.Unlock()
			}
			run("draw")
			shown("size 10x4 90 #00c0d0 4 true.")
			tty := f.open()
			until(t, "the menu is shown", tty.has("reveal"))
			pty.WriteString("p")
			until(t, "pointer", tty.has("pointer"))
			until(t, "focus", tty.has("focus"))
			pty.WriteString("r")
			until(t, "a resize", tty.has("resize"))
			tty.changes <- f.lend(20, 5)
			shown("size 20x5")
			until(t, "pings are answered", func() bool { return count(`< {"type":"pong"}`) > 1 })
			h.Hover("a", false)
			last("hover a false") // the plugin goes on while it draws
			pty.WriteString("q")
			until(t, "returning closes", tty.has("close"))
			last("painted")

			run("draw")
			shown("size 10x4")
			tty2 := f.open()
			if tty2 == tty {
				t.Fatal("no second terminal")
			}
			h.Hover("a", true)
			last("hover a true")
			tty2.Close() // a click elsewhere
			last("painted")

			mu.Lock()
			for _, w := range wrong {
				t.Error(w)
			}
			mu.Unlock()
			h.Release()
			pool.Close()
			if _, err := os.Stat(filepath.Join(m.Dir, "stopped")); err != nil {
				t.Error("stop did not run")
			}
		})
	}
}
