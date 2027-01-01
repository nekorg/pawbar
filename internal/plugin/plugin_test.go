// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/module"
)

const testManifest = `
name: demo
doc: a demo
command: ./run.sh
protocol: 1
options:
  work: { type: duration }
  tick: { type: duration, live: true }
  mode: { type: choice, values: [a, b] }
placeholders:
  left: time left
  end: { doc: when, type: time }
states:
  running: it runs
verbs:
  toggle: start or stop
  menu: { doc: a menu, menu: true }
defaults:
  # a comment first
  format: "{left}"
  work: 25m
  tick: 5s
  mode: a
`

// writes what it hears to heard and its pid to pid
const listen = `echo $$ >> pid
echo '{"type":"render","data":{"left":"x"}}'
while read -r l; do echo "$l" >> heard; done
`

func write(t *testing.T, manifest, script string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "run.sh"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func load(t *testing.T, script string) *Manifest {
	t.Helper()
	m, err := Load(write(t, testManifest, script))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func testPool(t *testing.T) *Pool {
	p := NewPool(func(_ string, _ bool, f string, a ...any) { t.Logf(f, a...) })
	t.Cleanup(p.Close)
	return p
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("never happened: %s", what)
}

func lines(m *Manifest, file string) []string {
	b, _ := os.ReadFile(filepath.Join(m.Dir, file))
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

func heard(m *Manifest, kind string) []map[string]any {
	var out []map[string]any
	for _, l := range lines(m, "heard") {
		var v map[string]any
		if json.Unmarshal([]byte(l), &v) == nil && v["type"] == kind {
			out = append(out, v)
		}
	}
	return out
}

func shows(h *Holder, left string) func() bool {
	return func() bool { r := h.View().Render; return r != nil && r.Data["left"] == left }
}

func opts(work, tick float64) map[string]any {
	return map[string]any{"work": work, "tick": tick, "mode": "a"}
}

var on1, on2 = monitorMsg{Name: "one", Scale: 1}, monitorMsg{Name: "two", Scale: 1}

func TestManifest(t *testing.T) {
	m := load(t, listen)
	if got := string(m.Defaults); !strings.Contains(got, "\nformat: \"{left}\"\nwork: 25m\n") {
		t.Errorf("defaults = %q", got)
	}
	if v, _ := m.verb("menu"); !v.Menu || v.Doc != "a menu" {
		t.Errorf("menu verb = %+v", v)
	}
	if got := m.fixed(); !slices.Equal(got, []string{"work", "mode"}) {
		t.Errorf("fixed = %v", got)
	}
	inline, err := Load(write(t, "name: x\ncommand: [./run.sh, \"a b\"]\nprotocol: 1\ndefaults: { format: hi }\nfuture: 1\n", ""))
	if err != nil || strings.TrimSpace(string(inline.Defaults)) != "{ format: hi }" {
		t.Errorf("inline defaults = %q, %v", inline.Defaults, err)
	}
	if len(inline.Command) != 2 || inline.Command[1] != "a b" {
		t.Errorf("command = %q", inline.Command)
	}
	if len(inline.Warnings) != 1 || !strings.Contains(inline.Warnings[0], `plugin.yaml:5: unknown key "future"`) {
		t.Errorf("warnings = %q", inline.Warnings)
	}
}

func TestShellCommand(t *testing.T) {
	for command, want := range map[string]string{
		`./run.sh "$HOME" 2>/dev/null`:  "",
		"X=1 ./missing":                 "",
		"cd . && ./run.sh":              "",
		"./missing --flag":              "missing not found",
		"no-such-program-here ./run.sh": "no-such-program-here not found",
	} {
		m, err := Load(write(t, "name: x\ncommand: '"+command+"'\nprotocol: 1\n", "#!/bin/sh\n"))
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Runnable(); (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", command, err, want)
		}
	}
}

func TestManifestErrors(t *testing.T) {
	base := "name: x\ncommand: ./run.sh\nprotocol: 1\n"
	for _, c := range []struct{ yaml, want string }{
		{"command: ./run.sh\nprotocol: 1\n", "name is missing"},
		{"name: x\nprotocol: 1\n", "command is missing"},
		{"name: x\ncommand: y\n", "protocol is missing"},
		{"name: x\ncommand: y\nprotocol: 9\n", "plugin.yaml:3: needs protocol 9"},
		{"name: My-Plugin\ncommand: y\nprotocol: 1\n", "must be lowercase"},
		{base + "options:\n  a: { type: colour }\n", `plugin.yaml:5: options.a: type "colour" is not`},
		{base + "options:\n  a: { doc: hm }\n", "options.a needs a type"},
		{base + "options:\n  a: { type: choice }\n", "a choice needs values"},
		{base + "states:\n  hover: no\n", "pawbar's own"},
		{base + "events: [click]\n", `unknown event "click"`},
		{base + "defaults: hi\n", "defaults must be a mapping"},
		{"name: [\n", "plugin.yaml:"},
	} {
		if _, err := Load(write(t, c.yaml, "")); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v, want %q", c.yaml, err, c.want)
		}
	}
}

func TestParseLine(t *testing.T) {
	m := load(t, listen)
	msg, warn, err := m.parseLine([]byte(`{"type":"render","data":{"left":5,"end":1700000000.5},"states":["running"],"new":1}`))
	if err != nil || len(warn) != 0 {
		t.Fatal(err, warn)
	}
	if msg.render.Data["left"] != 5 || !msg.render.Data["end"].(time.Time).Equal(time.Unix(1700000000, 5e8)) {
		t.Errorf("data = %v", msg.render.Data)
	}
	if msg, _, _ = m.parseLine([]byte(`{"type":"render"}`)); !msg.render.Hidden {
		t.Error("an empty render should hide")
	}
	for _, c := range []struct{ line, want string }{
		{`{"type":"render","data":{"lft":1,"left":1,"end":1}}`, `placeholder "lft" is not in plugin.yaml (left, end)`},
		{`{"type":"render","data":{"left":1}}`, `render without "end"`},
		{`{"type":"render","data":{"left":1,"end":"soon"}}`, "end must be unix seconds"},
		{`{"type":"render","data":{"left":[1],"end":1}}`, "left must be text"},
		{`{"type":"render","states":["runing"]}`, `state "runing" is not`},
		{`{"type":"rendr"}`, `unknown message type "rendr"`},
	} {
		_, warn, err := m.parseLine([]byte(c.line))
		if err != nil || !slices.ContainsFunc(warn, func(w string) bool { return strings.Contains(w, c.want) }) {
			t.Errorf("%s: %q %v, want %q", c.line, warn, err, c.want)
		}
	}
	for _, l := range []string{"hello", "[1]", `{"type":`, `{} {}`, "{}"} {
		if _, _, err := m.parseLine([]byte(l)); err == nil {
			t.Errorf("%q went through", l)
		}
	}
}

func TestSharedAcrossBars(t *testing.T) {
	m, p := load(t, listen), testPool(t)
	a := p.Attach(m, "e#0", opts(1500, 5), on1)
	b := p.Attach(m, "e#0", opts(1500, 5), on2)
	other := p.Attach(m, "e#1", opts(1500, 5), on1)
	until(t, "all three show", func() bool { return shows(a, "x")() && shows(b, "x")() && shows(other, "x")() })
	if n := len(lines(m, "pid")); n != 2 {
		t.Fatalf("%d processes, want 2", n)
	}
	until(t, "both monitors sent", func() bool {
		ms := heard(m, "monitors")
		return len(ms) > 0 && len(ms[len(ms)-1]["monitors"].([]any)) == 2
	})
	menu, _ := m.verb("menu")
	if err := b.Verb(menu, module.VerbArgs{Button: "right"}); err != nil {
		t.Fatal(err)
	}
	until(t, "the verb", func() bool {
		v := heard(m, "verb")
		return len(v) == 1 && v[0]["monitor"] == "two" && v[0]["button"] == "right" && v[0]["open"] == 1.0
	})
	a.Wake()
	b.Wake()
	until(t, "a wake", func() bool { return len(heard(m, "wake")) > 0 })
	time.Sleep(50 * time.Millisecond)
	if n := len(heard(m, "wake")); n != 1 {
		t.Errorf("%d wakes, want 1", n)
	}
}

func TestRenderForOneMonitor(t *testing.T) {
	m := load(t, `echo '{"type":"render","data":{"left":"all"}}'
echo '{"type":"render","monitor":"two","data":{"left":"two"}}'
read -r _; read -r _ ; echo '{"type":"render","data":{"left":"again"}}'; sleep 60`)
	p := testPool(t)
	a, b := p.Attach(m, "e", opts(1, 1), on1), p.Attach(m, "e", opts(1, 1), on2)
	until(t, "two differs", func() bool { return shows(a, "all")() && shows(b, "two")() || shows(b, "again")() })
	until(t, "a render for all replaces it", func() bool { return shows(a, "again")() && shows(b, "again")() })
}

func TestLiveOptions(t *testing.T) {
	m, p := load(t, listen), testPool(t)
	a, b := p.Attach(m, "e", opts(1500, 5), on1), p.Attach(m, "e", opts(1500, 5), on2)
	last := func(tick float64) func() bool {
		return func() bool {
			o := heard(m, "options")
			return len(o) > 0 && o[len(o)-1]["options"].(map[string]any)["tick"] == tick
		}
	}
	b.SetOptions(opts(1500, 5), opts(1500, 1)) // hovered on two
	until(t, "a state on any monitor counts", last(1))
	a.SetOptions(opts(1500, 5), opts(1500, 5))
	b.SetOptions(opts(1500, 5), opts(1500, 5))
	until(t, "back to normal", last(5))
	if n := len(heard(m, "options")); n != 2 {
		t.Errorf("%d options messages, want 2", n)
	}
}

func TestReload(t *testing.T) {
	m, p := load(t, listen), testPool(t)
	a, b := p.Attach(m, "e", opts(1500, 5), on1), p.Attach(m, "e", opts(1500, 5), on2)
	until(t, "a start", shows(a, "x"))

	// restyled and a live option changed, on both bars
	a.Reconfigure(m, "e2", opts(1500, 9), opts(1500, 9))
	b.Reconfigure(m, "e2", opts(1500, 9), opts(1500, 9))
	until(t, "the new options", func() bool { return len(heard(m, "options")) == 1 })
	if n := len(lines(m, "pid")); n != 1 {
		t.Fatalf("restarted for a live option: %d processes", n)
	}

	// only one bar's entry changed: that one gets its own
	b.Reconfigure(m, "e3", opts(1500, 9), opts(1500, 9))
	until(t, "a second process", func() bool { return len(lines(m, "pid")) == 2 })
	if a.s == b.s {
		t.Error("still shared")
	}

	// a fixed option restarts
	a.Reconfigure(m, "e4", opts(60, 9), opts(60, 9))
	until(t, "a restart", func() bool { return len(lines(m, "pid")) == 3 })

	// a moved entry stops and starts within the grace time
	a.Release()
	a = p.Attach(m, "e4", opts(60, 9), on1)
	time.Sleep(graceFor + 100*time.Millisecond)
	if n := len(lines(m, "pid")); n != 3 || !shows(a, "x")() {
		t.Errorf("a moved entry restarted: %d processes", n)
	}
}

func TestCrashShowsChipAndRestarts(t *testing.T) {
	m := load(t, `[ -e once ] && exec sleep 60
touch once; echo '{"type":"render","data":{"left":"x"}}'; exit 3`)
	h := testPool(t).Attach(m, "e", opts(1, 1), on1)
	until(t, "the chip", func() bool { return h.View().Err == "plugin stopped: exit status 3" })
	if v, _ := m.verb("toggle"); h.Verb(v, module.VerbArgs{}) == nil {
		t.Error("a verb went to a dead plugin")
	}
	until(t, "a restart", func() bool { h.pool.mu.Lock(); defer h.pool.mu.Unlock(); return h.s.proc != nil })
}

func TestErrorMessage(t *testing.T) {
	m := load(t, `echo '{"type":"error","text":"no network"}'; read -r _; read -r _
echo '{"type":"render","data":{"left":"x"}}'; sleep 60`)
	h := testPool(t).Attach(m, "e", opts(1, 1), on1)
	until(t, "the error", func() bool { return h.View().Err == "no network" })
	h.Wake()
	until(t, "a render clears it", func() bool { return h.View().Err == "" && shows(h, "x")() })
}

func TestTermIsKitty(t *testing.T) {
	t.Setenv("TERM", "linux")
	h := testPool(t).Attach(load(t, `echo '{"type":"error","text":"'$TERM'"}'; cat >/dev/null`), "e", opts(1, 1), on1)
	until(t, "a term", func() bool { return h.View().Err != "" })
	if got := h.View().Err; got != "xterm-kitty" {
		t.Errorf("TERM=%s", got)
	}
}

func TestDeafPluginBlocksNothing(t *testing.T) {
	m := load(t, "echo '{\"type\":\"render\",\"data\":{\"left\":\"x\"}}'; exec sleep 60")
	h := testPool(t).Attach(m, "e", opts(1, 1), on1)
	v, _ := m.verb("toggle")
	start := time.Now()
	for range 5000 {
		_ = h.Verb(v, module.VerbArgs{Args: []string{strings.Repeat("a", 100)}})
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("5000 verbs took %v", d)
	}
	until(t, "it still shows", shows(h, "x"))
}

func TestStubbornPluginDiesWithItsChildren(t *testing.T) {
	m := load(t, "trap '' TERM\nsh -c 'trap \"\" TERM; echo $$ >> pid; sleep 60' &\necho $$ >> pid\nwhile :; do sleep 1; done")
	p := testPool(t)
	p.Attach(m, "e", opts(1, 1), on1)
	until(t, "both up", func() bool { return len(lines(m, "pid")) == 2 })
	start := time.Now()
	p.Close()
	if d := time.Since(start); d < killAfter || d > killAfter+2*time.Second {
		t.Errorf("took %v", d)
	}
	for _, l := range lines(m, "pid") {
		pid, _ := strconv.Atoi(l)
		until(t, "pid "+l+" gone", func() bool { return syscall.Kill(pid, 0) != nil })
	}
}

func TestStopWaitsBehindAShell(t *testing.T) {
	m := load(t, "trap 'sleep 0.3; echo bye > bye; exit' TERM\necho $$ >> pid\nwhile :; do sleep 0.1; done")
	m.Command = module.Command{"sh", "-c", "./run.sh; exit $?"}
	p := testPool(t)
	p.Attach(m, "e", opts(1, 1), on1)
	until(t, "it up", func() bool { return lines(m, "pid")[0] != "" })
	p.Close()
	if _, err := os.Stat(filepath.Join(m.Dir, "bye")); err != nil {
		t.Error("killed before it was done")
	}
}

func TestLongLineStopsThePlugin(t *testing.T) {
	m := load(t, "head -c 2000000 /dev/zero | tr '\\0' x; sleep 60")
	h := testPool(t).Attach(m, "e", opts(1, 1), on1)
	until(t, "the chip", func() bool { return strings.Contains(h.View().Err, "line over 1 MiB") })
}

func TestRefresh(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "data"))
	t.Setenv("XDG_DATA_DIRS", filepath.Join(root, "sys"))
	t.Cleanup(func() { module.SetPlugins(nil) })
	add := func(dir, manifest string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mine, sys := filepath.Join(root, "plugins"), filepath.Join(root, "sys", "pawbar", "plugins")
	add(filepath.Join(mine, "a"), "name: demo\ndoc: mine\ncommand: sh\nprotocol: 1\n")
	add(filepath.Join(sys, "a"), "name: demo\ndoc: theirs\ncommand: sh\nprotocol: 1\n")
	add(filepath.Join(sys, "b"), "name: needy\ncommand: sh\nprotocol: 1\nrequires: [no-such-program]\n")
	add(filepath.Join(sys, "torn"), "name: [\n")

	problems := Refresh(filepath.Join(root, "pawbar.yaml"), testPool(t))
	if len(problems) != 1 || !strings.Contains(problems[0], "torn: plugin.yaml:") {
		t.Errorf("problems = %q", problems)
	}
	if d, ok := module.Lookup("demo"); !ok || d.Doc != "mine" {
		t.Errorf("demo = %+v, %v", d, ok)
	}
	if d, _ := module.Lookup("needy"); d.Plugin == nil || d.Plugin.Problem != "needs no-such-program, which is not installed" {
		t.Errorf("needy = %+v", d.Plugin)
	}
	if d, _ := module.Lookup("torn"); d.Plugin == nil || d.Plugin.Problem == "" {
		t.Error("a broken plugin should still be found, to say why")
	}
}
