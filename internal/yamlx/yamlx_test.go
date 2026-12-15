// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package yamlx

import "testing"

type pair struct {
	A int    `yaml:"a"`
	B string `yaml:"b"`
}

func TestParseResolvesAndMerges(t *testing.T) {
	root, err := Parse([]byte("base: &b {a: 1, b: x}\nuse:\n  <<: *b\n  b: z\nmany:\n  <<: [{a: 2}, *b]\nref: *b\nnul:\nseq:\n  - clock\n  - cpu: {a: 3}\n"))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]pair{"base": {1, "x"}, "use": {1, "z"}, "many": {2, "x"}, "ref": {1, "x"}}
	for key, want := range cases {
		var got pair
		if err := Decode(Sub(root, key), &got); err != nil || got != want {
			t.Errorf("%s: got %+v %v, want %+v", key, got, err, want)
		}
	}
	keep := pair{A: 7}
	if err := Decode(Sub(root, "nul"), &keep); err != nil || keep.A != 7 {
		t.Errorf("null decode touched the value: %+v %v", keep, err)
	}
	items := Items(Sub(root, "seq"))
	if len(items) != 2 || !IsScalar(items[0]) || Text(items[0]) != "clock" || !IsMap(items[1]) || Len(items[1]) != 1 {
		t.Fatalf("seq shape wrong")
	}
	for k := range Pairs(items[1]) {
		if line, col := Pos(k); KeyText(k) != "cpu" || line != 11 || col != 5 {
			t.Errorf("key %q at %d:%d", KeyText(k), line, col)
		}
	}
	if line, _ := Pos(Sub(root, "use")); line != 3 {
		t.Errorf("block mapping line %d, want 3", line)
	}
}

func TestParseSkipsDirectives(t *testing.T) {
	root, err := Parse([]byte("%YAML 1.1\n---\na: 1\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !IsMap(root) || Text(Sub(root, "a")) != "1" {
		t.Fatalf("got %v", root)
	}
}

func TestMessageDropsExcerpt(t *testing.T) {
	var p pair
	err := Unmarshal([]byte("a: nope\n"), &p)
	if err == nil {
		t.Fatal("want error")
	}
	if m := Message(err); m == "" || m[0] == '[' || len(m) > 120 {
		t.Errorf("message %q", m)
	}
}
