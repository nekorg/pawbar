// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"strings"
	"testing"
)

func elasticParts(t *testing.T, src string, data P) []Part {
	t.Helper()
	parts, err := MustFormat(src).RenderParts(0, data)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	var out []Part
	for _, p := range parts {
		if p.Shrink > 0 {
			out = append(out, p)
		}
	}
	return out
}

func TestElidePosition(t *testing.T) {
	t.Parallel()
	data := P{"title": "Song", "artists": "Band"}
	cases := []struct {
		src    string
		weight int
		elide  Elide
	}{
		{`{title~}`, 1, ElideEnd},
		{`{title~,end}`, 1, ElideEnd},
		{`{title~,start}`, 1, ElideStart},
		{`{title~,middle}`, 1, ElideMiddle},
		{`{title~3,middle}`, 3, ElideMiddle},
		{`{title~2,start:.2s}`, 2, ElideStart},
		{`{shrink(title, 1, 'middle')}`, 1, ElideMiddle},
		{`{shrink(upper(title), 4, 'start')}`, 4, ElideStart},
		{`{shrink(title, 2)}`, 2, ElideEnd},
	}
	for _, c := range cases {
		got := elasticParts(t, c.src, data)
		if len(got) != 1 {
			t.Fatalf("%s: %d elastic parts, want 1", c.src, len(got))
		}
		if got[0].Shrink != c.weight || got[0].Elide != c.elide {
			t.Errorf("%s: weight %d elide %v, want %d %v", c.src, got[0].Shrink, got[0].Elide, c.weight, c.elide)
		}
	}
}

func TestElideSpecStillApplies(t *testing.T) {
	t.Parallel()
	got := elasticParts(t, `{title~2,start:.2s}`, P{"title": "Song"})
	if got[0].Text != "So" {
		t.Errorf("spec lost: %q", got[0].Text)
	}
}

func TestElideErrors(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		`{title~middle}`:                      "goes after a comma",
		`{title~,sideways}`:                   "must be start, middle or end",
		`{title~0,middle}`:                    "positive integer",
		`{title~ | trimSuffix(' - Firefox')}`: "wrap an expression in shrink()",
		`{title~|upper()}`:                    "wrap an expression in shrink()",
	}
	for src, want := range cases {
		_, err := CompileFormat(src)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err %v, want it to mention %q", src, err, want)
		}
	}
	_, err := MustFormat(`{shrink(title, 1, 'sideways')}`).RenderParts(0, P{"title": "x"})
	if err == nil || !strings.Contains(err.Error(), "must be start, middle or end") {
		t.Errorf("shrink with a bad position: %v", err)
	}
}

func TestExprSub(t *testing.T) {
	t.Parallel()
	cases := []struct {
		src, want string
	}{
		{`{sub(title, ' [-—] Mozilla Firefox$', '')}`, "Docs"},
		// raw strings keep regex escapes away from expr's own
		{"{sub(title, `^(\\w+).*`, '$1!')}", "Docs!"},
		{`{sub(title, 'q', 'y')}`, "Docs — Mozilla Firefox"},
	}
	for _, c := range cases {
		got, err := MustFormat(c.src).Render(P{"title": "Docs — Mozilla Firefox"})
		if err != nil || got != c.want {
			t.Errorf("%s: got %q, %v; want %q", c.src, got, err, c.want)
		}
	}
}

func TestExprSubBadRegex(t *testing.T) {
	t.Parallel()
	// a literal pattern fails at load, not on first render
	if _, err := CompileFormat(`{sub(title, '(', '')}`); err == nil || !strings.Contains(err.Error(), "bad regex") {
		t.Errorf("literal bad regex: %v", err)
	}
	// a computed one can only fail its brace
	got, err := MustFormat(`{sub(title, pat, '')}`).Render(P{"title": "x", "pat": "("})
	if err == nil || got != failMark {
		t.Errorf("computed bad regex: %q, %v", got, err)
	}
}
