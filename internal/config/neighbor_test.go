// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"strings"
	"testing"

	"github.com/nekorg/pawbar/internal/module"
)

func TestNeighborColorsParse(t *testing.T) {
	bar := mustClean(t, `
bar:
  layout:
    separator: { format: ">", fg: "@prev", bg: "@next" }
right:
  - tclock: { format: "[on @prev]x[/]", fg: "@next" }
`)
	if g := bar.Join.Sep[0].Style; g.Foreground != module.PrevColor || g.Background != module.NextColor {
		t.Errorf("separator style %+v", g)
	}
	b := bar.Right[0].Table.ResolveBlock(nil)
	if b.Fg.Go() != module.NextColor {
		t.Errorf("fg %v", b.Fg)
	}
	if out, _ := b.Fg.MarshalYAML(); out != "@next" {
		t.Errorf("marshal %v", out)
	}
	parts, err := b.Format.RenderParts(0, module.P{})
	if err != nil {
		t.Fatal(err)
	}
	if st := parts[0].Style.Apply(b.Style(), nil); st.Background != module.PrevColor || st.Foreground != module.NextColor {
		t.Errorf("inline tag %+v", st)
	}
}

func TestNeighborVarsReserved(t *testing.T) {
	_, issues := compileString(t, "theme: { vars: { prev: red } }\nright: [tclock]\n")
	if len(issues) == 0 || !strings.Contains(issues.Err().Error(), `"prev" is taken`) {
		t.Errorf("issues %v", issues.Err())
	}
}
