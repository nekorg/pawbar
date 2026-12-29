// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd
package config

import (
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/nekorg/pawbar/internal/module"
)

func TestMenuWidth(t *testing.T) {
	for in, want := range map[string]MenuWidth{
		`48`:      {Length: module.Length{Value: 48}},
		`"48c"`:   {Length: module.Length{Value: 48}},
		`"600px"`: {Length: module.Length{Value: 600, Px: true}},
		`"50%"`:   {Percent: 50},
		`50%`:     {Percent: 50},
	} {
		var got MenuWidth
		if err := yaml.Unmarshal([]byte(in), &got); err != nil || got != want {
			t.Errorf("%s: %+v, %v, want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{`0`, `-3`, `"0%"`, `"101%"`, `"half"`, `[1]`, `"-6px"`} {
		var got MenuWidth
		if err := yaml.Unmarshal([]byte(in), &got); err == nil {
			t.Errorf("%s passed as %+v", in, got)
		}
	}
}
