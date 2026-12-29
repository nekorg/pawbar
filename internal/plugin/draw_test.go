// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/menus"
	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/menus/wire"
	"github.com/nekorg/pawbar/internal/module"
)

// fakeTTYs lends terminals that aren't there.
type fakeTTYs struct {
	fakeMenus
	path string
	tty  *fakeTTY
}

type fakeTTY struct {
	changes chan wire.TTY
	stalled chan struct{}
	done    chan struct{}
	once    sync.Once

	mu   sync.Mutex
	did  []string
	size [2]int
}

func (f *fakeTTYs) OpenTTY(_ menu.Anchor, s menus.TTYSpec) (menus.TTYHandle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	h := &fakeTTY{
		changes: make(chan wire.TTY, 1), stalled: make(chan struct{}), done: make(chan struct{}),
		size: [2]int{s.Width, s.Height},
	}
	h.changes <- f.lend(s.Width, s.Height)
	f.tty = h
	return h, nil
}

func (f *fakeTTYs) lend(w, h int) wire.TTY {
	return wire.TTY{
		Path: cmp.Or(f.path, "/dev/pts/fake"), Cols: w, Rows: h, XPixel: 90, YPixel: 80, Keyboard: true,
		Theme: wire.MenuTheme{
			MenuStyle: wire.MenuStyle{Bg: 0x1c1f26, HasBg: true},
			Pad:       wire.Pad{Top: 1, Right: 2, Bottom: 3, Left: 4},
			Colors:    map[string]uint32{"accent": 0xc0d0},
		},
	}
}

func (f *fakeTTYs) open() *fakeTTY {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tty
}

func (h *fakeTTY) note(s string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.did = append(h.did, s)
}

func (h *fakeTTY) has(s string) func() bool {
	return func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return slices.Contains(h.did, s)
	}
}

func (h *fakeTTY) Changes() <-chan wire.TTY { return h.changes }
func (h *fakeTTY) Stalled() <-chan struct{} { return h.stalled }
func (h *fakeTTY) Done() <-chan struct{}    { return h.done }
func (h *fakeTTY) Reveal()                  { h.note("reveal") }
func (h *fakeTTY) Close()                   { h.once.Do(func() { h.note("close"); close(h.done) }) }
func (h *fakeTTY) Resize(w, ht int) {
	h.mu.Lock()
	h.size = [2]int{w, ht}
	h.mu.Unlock()
	h.note("resize")
}

func (h *fakeTTY) Focus(in bool) {
	if in {
		h.note("focus")
	}
}

func (h *fakeTTY) Pointer(in bool) {
	if in {
		h.note("pointer")
	}
}

func drawSetup(t *testing.T, onTTY, onPing string) (*Manifest, *Holder, *fakeTTY) {
	t.Helper()
	m := load(t, `while read -r l; do
	echo "$l" >> heard
	case $l in
	*'"type":"verb"'*) echo '{"type":"menu_draw","open":1,"width":10,"height":4}' ;;
	*menu_tty*) `+onTTY+` ;;
	*ping*) `+onPing+` ;;
	esac
done
`)
	h := testPool(t).Attach(m, "e", opts(1, 1), on1)
	f := &fakeTTYs{}
	h.SetMenus(func() menu.Menus { return f }, func(fn func()) { go fn() })
	v, _ := m.verb("menu")
	if err := h.Verb(v, module.VerbArgs{Button: "left"}); err != nil {
		t.Fatal(err)
	}
	until(t, "a terminal is asked for", func() bool { return f.open() != nil })
	return m, h, f.open()
}

const (
	ready = `echo '{"type":"menu_ready","open":1}'`
	pong  = `echo '{"type":"pong"}'`
)

func TestDrawnMenu(t *testing.T) {
	m, _, tty := drawSetup(t, ready+`
		echo '{"type":"menu_focus","open":1,"in":true}'
		echo '{"type":"menu_pointer","open":1,"in":true}'
		echo '{"type":"menu_draw","open":1,"width":20,"height":5}'`, pong)
	for _, what := range []string{"reveal", "focus", "pointer", "resize"} {
		until(t, what, tty.has(what))
	}
	tty.mu.Lock()
	if tty.size != [2]int{20, 5} {
		t.Errorf("size = %v", tty.size)
	}
	tty.mu.Unlock()

	raw := strings.Join(lines(m, "heard"), "\n")
	want := `{"type":"menu_tty","open":1,"path":"/dev/pts/fake","width":10,"height":4,"px_width":90,"px_height":80,"keyboard":true,` +
		`"theme":{"bg":"#1c1f26","hover":{},"pressed":{},"disabled":{},"padding":[1,2,3,4],"colors":{"accent":"#00c0d0"}}}`
	if !strings.Contains(raw, want) {
		t.Errorf("want %s\nin %s", want, raw)
	}
	until(t, "more than one ping", func() bool { return len(heard(m, "ping")) > 1 })
	tty.Close()
	until(t, "menu_closed", func() bool { return len(heard(m, "menu_closed")) == 1 })
	n := len(heard(m, "ping"))
	time.Sleep(pingEvery + pingEvery/2)
	if got := len(heard(m, "ping")); got > n+1 {
		t.Errorf("still pinged %d times after the menu closed", got-n)
	}
}

func TestDrawnMenuNeverReady(t *testing.T) {
	was := readyIn
	readyIn = 100 * time.Millisecond
	defer func() { readyIn = was }()
	m, h, tty := drawSetup(t, ":", pong)
	until(t, "the menu closes", tty.has("close"))
	until(t, "menu_closed", func() bool { return len(heard(m, "menu_closed")) == 1 })
	if tty.has("reveal")() {
		t.Error("shown without a frame")
	}
	if e := h.View().Err; e != "" {
		t.Errorf("being slow stopped the plugin: %s", e)
	}
}

func TestDrawnMenuWatchdog(t *testing.T) {
	_, h, tty := drawSetup(t, ready, ":")
	start := time.Now()
	until(t, "a plugin that doesn't pong is killed", func() bool { return strings.Contains(h.View().Err, "did not answer ping") })
	if d := time.Since(start); d < pongIn-pingEvery {
		t.Errorf("killed after %v", d)
	}
	until(t, "its menu closes", tty.has("close"))

	_, h, tty = drawSetup(t, ready+"; trap '' TERM", pong)
	until(t, "the menu is up", tty.has("reveal"))
	start = time.Now()
	close(tty.stalled)
	until(t, "a plugin that blocks kitty is killed", func() bool { return strings.Contains(h.View().Err, "stopped answering") })
	if d := time.Since(start); d > killAfter/2 {
		t.Errorf("it got %v to go on", d)
	}
}

func TestDrawnMenuMistakes(t *testing.T) {
	m := load(t, listen)
	for _, line := range []string{
		`{"type":"menu_draw","open":1,"width":0,"height":4}`,
		`{"type":"menu_draw","open":1,"width":4}`,
		`{"type":"menu_draw","open":1,"width":4,"height":100000}`,
		`{"type":"menu_draw","width":4,"height":4}`,
		`{"type":"menu_focus","open":1}`,
		`{"type":"menu_ready"}`,
	} {
		if _, warns, err := m.parseLine([]byte(line)); err != nil || len(warns) != 1 {
			t.Errorf("%s: %v, %v", line, warns, err)
		}
	}
}
