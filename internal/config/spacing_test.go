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

func piecesText(ps []SepPiece) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.Text)
	}
	return b.String()
}

func TestSpacingForms(t *testing.T) {
	bar := mustClean(t, `
theme:
  vars: { thin: "#808080" }
  defaults: { fg: "#111111", bg: "#222222" }
bar:
  layout:
    gap: 1
    separator: "[@thin]|[/]."
    gap_hit: 0.5
right:
  - group:
      bg: "#333333"
      gap: "4px"
      separator: ""
      modules: [tclock, tclock]
  - group:
      separator: { format: "/", fg: "#555555", padding: [0, 1] }
      modules: [tclock, tclock]
`)
	j := bar.Join
	if j.Gap != (module.Length{Value: 1}) || j.GapHit != 0.5 || piecesText(j.Sep) != "|." {
		t.Fatalf("bar join %+v", j)
	}
	if j.Sep[0].Style.Foreground != module.MustColor("#808080").Go() {
		t.Errorf("inline fg lost: %+v", j.Sep[0].Style)
	}
	if j.Sep[1].Style.Foreground != module.MustColor("#111111").Go() || j.Sep[1].Style.Background != module.MustColor("#222222").Go() {
		t.Errorf("separator ignores theme.defaults: %+v", j.Sep[1].Style)
	}
	if j.GapStyle.Background != 0 {
		t.Errorf("side gap should show the bar, got bg %v", j.GapStyle.Background)
	}

	px, slash := bar.Groups[0].Join, bar.Groups[1].Join
	if px.Gap != (module.Length{Value: 4, Px: true}) || len(px.Sep) != 0 || px.GapHit != 0.5 {
		t.Errorf("group should override gap and separator, inherit gap_hit: %+v", px)
	}
	if px.GapStyle.Background != module.MustColor("#333333").Go() {
		t.Errorf("group gap should sit on the group bg: %+v", px.GapStyle)
	}
	if slash.Gap != (module.Length{Value: 1}) || piecesText(slash.Sep) != "/" || slash.SepPad.Left.Value != 1 {
		t.Fatalf("group join %+v", slash)
	}
	if st := slash.Sep[0].Style; st.Foreground != module.MustColor("#555555").Go() || st.Background != module.MustColor("#222222").Go() {
		t.Errorf("group separator style %+v", st)
	}
}

func TestJoinEntry(t *testing.T) {
	bar := mustClean(t, `
bar:
  layout: { gap: 1, separator: "|" }
right:
  - tclock
  - join: 0
  - tclock
  - join: "6px"
  - tclock
  - join: "·"
  - tclock
  - join: { gap: -1, gap_hit: 0 }
  - tclock
`)
	cases := []struct {
		at  int
		gap module.Length
		sep string
		hit float64
	}{
		{1, module.Length{}, "|", 1},
		{3, module.Length{Value: 6, Px: true}, "|", 1},
		{5, module.Length{Value: 1}, "·", 1},
		{7, module.Length{Value: -1}, "|", 0},
	}
	for _, c := range cases {
		j := bar.Right[c.at].Join
		if j == nil {
			t.Fatalf("right[%d] is not a join", c.at)
		}
		if j.Gap != c.gap || piecesText(j.Sep) != c.sep || j.GapHit != c.hit {
			t.Errorf("right[%d] = %+v, want gap %v sep %q hit %v", c.at, *j, c.gap, c.sep, c.hit)
		}
		if !bar.Right[c.at].Def.Spacer {
			t.Errorf("right[%d] should be a spacer slot", c.at)
		}
	}
}

func TestRemovedModuleHint(t *testing.T) {
	for _, src := range []string{"right: [locale]\n", "theme: { modules: { locale: { fg: red } } }\nright: [tclock]\n"} {
		_, issues := compileString(t, src)
		if err := issues.Err(); err == nil || !strings.Contains(err.Error(), "(removed: write `exec:") {
			t.Errorf("%q: %v", src, err)
		}
	}
	_, issues := compileString(t, "right: [net]\n")
	if err := issues.Err(); err == nil || !strings.Contains(err.Error(), "(renamed to netspeed)") {
		t.Errorf("%v", err)
	}
}

func TestSpacingReject(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"bar: { layout: { separator: { format: x, on: { left: noop } } } }\nright: [tclock]\n", `unknown key "on"`},
		{"bar: { layout: { separator: { formt: x } } }\nright: [tclock]\n", `did you mean "format"`},
		{"bar: { layout: { separator: [a] } }\nright: [tclock]\n", "text or a mapping"},
		{"bar: { layout: { gap: \" │ \" } }\nright: [tclock]\n", "a divider goes in `separator`"},
		{"bar: { layout: { gap_hit: 2 } }\nright: [tclock]\n", "from 0 to 1"},
		{"right:\n  - group: { separator: \"{time}\", modules: [tclock] }\n", "no placeholders"},
		{"right:\n  - join: { gap: 1, sep: x }\n", `unknown key "sep"`},
		{"right:\n  - tclock\n  - gap: \" \"\n", "replaced by join"},
		{"right:\n  - separator: { format: x, padding: -1 }\n", "unknown module"},
	} {
		_, issues := compileString(t, c.src)
		if len(issues) == 0 || !strings.Contains(issues.Err().Error(), c.want) {
			t.Errorf("%q: want an issue with %q, got %v", c.src, c.want, issues.Err())
		}
	}
}
