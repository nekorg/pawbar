// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nekorg/pawbar/internal/effects"
	"go.rockorager.dev/vaxis"
)

const testManifest = `{"version": 6, "left_out": ["broken"], "effects": [
	{"name": "pulse", "decl": {"params": [{"name": "speed", "kind": "float", "n": 1, "offset": 0},
		{"name": "tint", "kind": "float", "n": 3, "color": "#ffffff", "offset": 4}]}},
	{"name": "flash", "decl": {"trigger": 300, "params": [{"name": "data", "kind": "bulk", "n": 1, "max": 2, "offset": 0}]}},
	{"name": "meter", "decl": {"params": [], "state": [
		{"name": "level", "n": 1, "mode": "target", "half": 100, "lo": 0, "hi": 1, "slot": 0},
		{"name": "phase", "n": 1, "lo": 0, "hi": 1, "slot": 1}]}}
]}`

type fxHost struct {
	fakeHost
	set       *effects.Set
	fails     []string
	logs      []string
	refreshes int
}

func (h *fxHost) EffectSet() *effects.Set         { return h.set }
func (h *fxHost) Fail(msg string)                 { h.fails = append(h.fails, msg) }
func (h *fxHost) Logf(format string, args ...any) { h.logs = append(h.logs, format) }
func (h *fxHost) Refresh()                        { h.refreshes++ }

func testEffects(t *testing.T) *effects.Set {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "effects.json"), []byte(testManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := effects.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestEffectMistakesFailTheModule(t *testing.T) {
	h := &fxHost{set: testEffects(t)}
	c := NewCtxCore(h, nil)
	pulse := c.Effect("pulse")
	c.Effect("broken")
	if len(h.fails) != 0 {
		t.Fatalf("a real effect, or one left out, failed: %v", h.fails)
	}
	c.Effect("typo")
	pulse.Set("speed", 2)
	pulse.Set("sped", 2)
	pulse.Set("speed", 1, 2)
	pulse.Bulk("speed", nil)
	if len(h.fails) != 4 || !strings.Contains(h.fails[0], `no effect "typo"`) || !strings.Contains(h.fails[1], "sped") {
		t.Fatalf("fails %q", h.fails)
	}
	// indexed colours have nothing to give the shader: logged once, not a failure
	pulse.SetColor("tint", Color(vaxis.IndexColor(3)))
	pulse.SetColor("tint", Color(vaxis.IndexColor(4)))
	if len(h.fails) != 4 || len(h.logs) != 1 {
		t.Fatalf("indexed colour: fails %q logs %q", h.fails, h.logs)
	}
}

func TestEffectsOffDoNothing(t *testing.T) {
	for name, h := range map[string]Host{"no effects host": &fakeHost{}, "shaders off": &fxHost{}} {
		c := NewCtxCore(h, nil)
		fx := c.Effect("pulse")
		fx.Set("whatever", 1)
		fx.Trigger()
		w := NewWriterCore(func([]string, string, P) Resolved { return Resolved{} })
		w.Raw("x", Use(fx))
		if fh, ok := h.(*fxHost); ok && (len(fh.fails) > 0 || fh.refreshes > 0) {
			t.Errorf("%s: %v, %d refreshes", name, fh.fails, fh.refreshes)
		}
		if segs := w.Segments(); len(segs) != 1 || len(segs[0].Effects) != 0 {
			t.Errorf("%s: segments %+v", name, segs)
		}
	}
}

func TestUseTakesTheValuesOfThatRender(t *testing.T) {
	h := &fxHost{set: testEffects(t)}
	c := NewCtxCore(h, nil)
	pulse, flash := c.Effect("pulse"), c.Effect("flash")
	if pulse.inst.Start.IsZero() || !flash.inst.Start.IsZero() {
		t.Fatal("only trigger effects start untriggered")
	}
	w := NewWriterCore(func([]string, string, P) Resolved { return Resolved{} })
	pulse.Set("speed", 1)
	w.Raw("a", Use(pulse))
	pulse.Set("speed", 2)
	w.Raw("b", Use(pulse))
	segs := w.Segments()
	if segs[0].Effects[0].Same(segs[1].Effects[0]) || segs[0].Effects[0].Params().Equal(pulse.inst.Params) {
		t.Fatal("a later Set reached a segment already rendered")
	}
	flash.Trigger()
	if flash.inst.Start.IsZero() || h.refreshes != 1 {
		t.Fatal("Trigger did not start the run or ask for a render")
	}
	s1 := Segment{Content: Text{S: "x"}, Effects: []Applied{{p: flash.inst.Params.Snapshot(), start: flash.inst.Start}}}
	s2 := s1
	s2.Effects = []Applied{{p: flash.inst.Params.Snapshot(), start: flash.inst.Start}}
	if !s1.Equal(s2) {
		t.Fatal("same effect, same values, segments differ")
	}
	flash.Bulk("data", []byte{1, 2, 3})
	s2.Effects = []Applied{{p: flash.inst.Params.Snapshot(), start: flash.inst.Start}}
	if s1.Equal(s2) {
		t.Fatal("new bulk did not change the segment")
	}
}

func TestSetStateChangesTheSegment(t *testing.T) {
	h := &fxHost{set: testEffects(t)}
	c := NewCtxCore(h, nil)
	meter := c.Effect("meter")
	w := NewWriterCore(func([]string, string, P) Resolved { return Resolved{} })
	w.Raw("a", Use(meter))
	meter.SetState("level", 0.5)
	w.Raw("a", Use(meter))
	// the same value again is a new set, a Set field takes it again
	meter.SetState("level", 0.5)
	w.Raw("a", Use(meter))
	segs := w.Segments()
	if segs[0].Equal(segs[1]) || segs[1].Equal(segs[2]) || h.refreshes != 2 {
		t.Fatalf("sets left segments equal, %d refreshes", h.refreshes)
	}
	meter.SetState("phase", 1)
	meter.SetState("nope", 1)
	meter.SetState("level", 1, 2)
	if len(h.fails) != 3 || !strings.Contains(h.fails[0], "belongs to the effect") {
		t.Fatalf("fails %q", h.fails)
	}
}
