// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package tui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/pkg/module"
	"go.rockorager.dev/vaxis"
)

type fxHost struct{ set *effects.Set }

func (fxHost) Name() string                           { return "t" }
func (fxHost) Logf(string, ...any)                    {}
func (fxHost) SetState(string, bool)                  {}
func (fxHost) States() []string                       { return nil }
func (fxHost) Block() module.Block                    { return module.Block{} }
func (fxHost) Refresh()                               {}
func (fxHost) Go(fn func())                           { fn() }
func (fxHost) SubscriptionAdded(*module.Subscription) {}
func (h fxHost) EffectSet() *effects.Set              { return h.set }
func (fxHost) Fail(string)                            {}

func TestEffectRunsJoinTheSameEffect(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "effects.json"), []byte(`{"version": 3, "effects": [
		{"name": "pulse", "decl": {"params": [{"name": "k", "kind": "float", "n": 1, "offset": 0}]}}]}`), 0o644)
	set, err := effects.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := module.NewCtx(fxHost{set}, nil)
	a, b := ctx.Effect("pulse"), ctx.Effect("pulse")
	b.Set("k", 1)
	w := module.NewWriter(func([]string) module.Resolved { return module.Resolved{} })
	// two segments with a, then one with b on top of a, then a bare one
	w.Raw("ab", module.Use(a))
	w.Raw("cd", module.Use(a))
	w.Raw("e", module.Use(a), module.Use(b))
	w.Raw("f")

	lay := New(nil, nil, 20, config.BarSettings{TruncatePriority: []string{"left", "middle", "right"}}, vaxis.Style{})
	lay.SetSlotCounts(1, 0, 1)
	lay.SetSpacerSlots([]bool{false}, nil, []bool{false})
	lay.SetSlotPriorities([]int{0}, nil, []int{0})
	lay.SetSnapshot(0, 0, [][]module.Segment{w.Segments()})
	// a neighbour with the same effect and values is still its own run
	w2 := module.NewWriter(func([]string) module.Resolved { return module.Resolved{} })
	w2.Raw("xyz", module.Use(a))
	lay.SetSnapshot(2, 0, [][]module.Segment{w2.Segments()})
	lay.layout()

	runs := lay.EffectRuns()
	type span struct{ c0, c1, side int }
	want := []span{{0, 5, 0}, {4, 5, 0}, {17, 20, 2}}
	if len(runs) != len(want) {
		t.Fatalf("runs %+v", runs)
	}
	for i, r := range runs {
		if (span{r.C0, r.C1, r.Hit.Side}) != want[i] {
			t.Errorf("run %d = [%d,%d) side %d, want %+v", i, r.C0, r.C1, r.Hit.Side, want[i])
		}
	}
	if runs[0].Effect.Same(runs[1].Effect) || !runs[0].Effect.Params().Equal(runs[2].Effect.Params()) {
		t.Error("runs carry the wrong effects")
	}
}
