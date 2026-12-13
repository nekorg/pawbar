// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"strings"
	"testing"

	"github.com/nekorg/pawbar/pkg/module"
)

func piecesText(ps []GapPiece) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.Text)
	}
	return b.String()
}

func TestGapForms(t *testing.T) {
	bar := mustClean(t, `
theme:
  vars: { thin: "#808080" }
  defaults: { fg: "#111111", bg: "#222222" }
bar:
  layout:
    gap: "[@thin]|[/] "
right:
  - group:
      bg: "#333333"
      gap: { format: "", fg: "#444444" }
      modules: [tclock, tclock]
  - group:
      gap: { format: "/", fg: "#555555" }
      modules: [tclock, tclock]
`)
	if got := piecesText(bar.Gap); got != "| " {
		t.Fatalf("bar gap %q", got)
	}
	if bar.Gap[0].Style.Foreground != module.MustColor("#808080").Go() {
		t.Errorf("inline fg lost: %+v", bar.Gap[0].Style)
	}
	if bar.Gap[1].Style.Foreground != module.MustColor("#111111").Go() || bar.Gap[1].Style.Background != module.MustColor("#222222").Go() {
		t.Errorf("bar gap ignores theme.defaults: %+v", bar.Gap[1].Style)
	}

	flush, slash := bar.Groups[0], bar.Groups[1]
	if !flush.HasGap || len(flush.GapPieces) != 0 {
		t.Errorf("empty gap should mean flush: %+v", flush.GapPieces)
	}
	if !slash.HasGap || piecesText(slash.GapPieces) != "/" {
		t.Fatalf("group gap %+v", slash.GapPieces)
	}
	st := slash.GapPieces[0].Style
	if st.Foreground != module.MustColor("#555555").Go() || st.Background != module.MustColor("#222222").Go() {
		t.Errorf("group gap style %+v", st)
	}
}

func TestGapFormsGroupBg(t *testing.T) {
	bar := mustClean(t, `
right:
  - group:
      bg: "#333333"
      gap: "[bold].[/]"
      modules: [tclock, tclock]
`)
	g := bar.Groups[0]
	if piecesText(g.GapPieces) != "." || g.GapPieces[0].Style.Background != module.MustColor("#333333").Go() {
		t.Errorf("group gap should sit on the group bg: %+v", g.GapPieces)
	}
}

func TestGapFormsReject(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"bar: { layout: { gap: { format: x, on: { left: noop } } } }\nright: [tclock]\n", `unknown key "on"`},
		{"bar: { layout: { gap: { formt: x } } }\nright: [tclock]\n", `did you mean "format"`},
		{"bar: { layout: { gap: [a] } }\nright: [tclock]\n", "text or a mapping"},
		{"right:\n  - group: { gap: \"{time}\", modules: [tclock] }\n", "no placeholders"},
	} {
		_, issues := compileString(t, c.src)
		if len(issues) == 0 || !strings.Contains(issues.Err().Error(), c.want) {
			t.Errorf("%q: want an issue with %q, got %v", c.src, c.want, issues.Err())
		}
	}
}
