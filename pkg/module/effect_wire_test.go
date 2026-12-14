// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEffectWireRoundTrip(t *testing.T) {
	h := &fxHost{set: testEffects(t)}
	c := NewCtxCore(h, nil)
	tab := NewEffectTable(c)

	msgs := []string{
		`{"id": 1, "use": "pulse", "set": {"speed": [2.5]}, "color": {"tint": "#ff8800"}}`,
		`{"id": 2, "use": "flash", "bulk": {"data": "AQI="}, "trigger": true}`,
		`{"id": 3, "use": "meter", "state": {"level": [0.75]}}`,
	}
	for _, raw := range msgs {
		var m EffectMsg
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatalf("unmarshal %s: %v", raw, err)
		}
		if err := tab.Apply(m); err != nil {
			t.Fatalf("apply %s: %v", raw, err)
		}
	}
	if len(h.fails) != 0 {
		t.Fatalf("unexpected fails: %v", h.fails)
	}
	// trigger on flash + setState on meter -> 2 refreshes
	if h.refreshes != 2 {
		t.Fatalf("refreshes = %d, want 2", h.refreshes)
	}

	opts, err := tab.Use([]int{1, 2, 3})
	if err != nil {
		t.Fatalf("use: %v", err)
	}
	w := NewWriterCore(func([]string, string, P) Resolved { return Resolved{} })
	w.Raw("hi", opts...)
	segs := w.Segments()
	if len(segs) != 1 || len(segs[0].Effects) != 3 {
		t.Fatalf("segments: %+v", segs)
	}

	// drop releases the handle
	if err := tab.Apply(EffectMsg{ID: 1, Drop: true}); err != nil {
		t.Fatalf("drop: %v", err)
	}
	if _, err := tab.Use([]int{1}); err == nil {
		t.Fatal("dropped handle still usable")
	}
}

func TestEffectWireErrors(t *testing.T) {
	h := &fxHost{set: testEffects(t)}
	c := NewCtxCore(h, nil)
	tab := NewEffectTable(c)

	if err := tab.Apply(EffectMsg{ID: 0, Use: "pulse"}); err == nil {
		t.Error("id 0 accepted")
	}
	if err := tab.Apply(EffectMsg{ID: 9, Trigger: true}); err == nil {
		t.Error("unknown handle accepted")
	}
	if err := tab.Apply(EffectMsg{ID: 1, Use: "pulse", Color: map[string]string{"tint": "red"}}); err == nil || !strings.Contains(err.Error(), "#rrggbb") {
		t.Errorf("bad color error = %v", err)
	}
	if err := tab.Apply(EffectMsg{ID: 1, Color: map[string]string{"tint": "#11223380"}}); err != nil {
		t.Errorf("#rrggbbaa failed: %v", err)
	}
}
