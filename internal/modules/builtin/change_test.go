// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd
package builtin

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/nekorg/pawbar/internal/config"
)

func TestChangeBindings(t *testing.T) {
	compile := func(name, entry string) (*config.Bar, string) {
		f, issues := config.Load([]byte(fmt.Sprintf("right: [{%s: %s}]\n", name, entry)), "t.yaml")
		bar, ci := config.Compile(f)
		return bar, fmt.Sprint(append(issues, ci...).Err())
	}
	for _, name := range []string{"volume", "backlight"} {
		for act, want := range map[string]string{
			"change +2":                  "+2",
			"change -0.5":                "-0.5",
			"change 100":                 "100",
			"{verb: change, args: [+2]}": "+2",
			"{verb: change, args: [-2]}": "-2",
			"{verb: change, args: [40]}": "40",
		} {
			bar, err := compile(name, "{on: {middle: "+act+"}}")
			if err != "<nil>" {
				t.Errorf("%s %q: %s", name, act, err)
			} else if got := bar.Right[0].On["middle"][0].Args; !slices.Equal(got, []string{want}) {
				t.Errorf("%s %q: args %q, want %q", name, act, got, want)
			}
		}
		for entry, want := range map[string]string{
			"{on: {middle: change}}":             "needs a number",
			"{on: {middle: change up}}":          "is not a number",
			"{on: {middle: change 150}}":         "out of range",
			"{on: {middle: change +5 5}}":        "takes one number",
			"{step: 2}":                          "change +2",
			"{states: {hover: {step: 2}}}":       "change +2",
			"{on: {scroll-up: " + name + "-up}}": "no verb",
			"{on: {scroll-up: brightness-up}}":   "no verb",
			"{on: {scroll-up: volume-up}}":       "no verb",
		} {
			if _, err := compile(name, entry); !strings.Contains(err, want) {
				t.Errorf("%s %s: got %s, want %q", name, entry, err, want)
			}
		}
	}
	for old, name := range map[string]string{"volume-up": "volume", "volume-down": "volume", "brightness-up": "backlight", "brightness-down": "backlight", "set-brightness 50": "backlight"} {
		if _, err := compile(name, "{on: {middle: "+old+"}}"); !strings.Contains(err, "replaced by change") {
			t.Errorf("%s: no hint in %s", old, err)
		}
	}
}
