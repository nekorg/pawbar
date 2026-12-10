// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package i3

import "testing"

func TestFullscreenOutputs(t *testing.T) {
	t.Run("per-output active workspace only", func(t *testing.T) {
		root := &I3Node{
			Type: "root",
			Nodes: []I3Node{
				{Type: "output", Name: "__i3"},
				{
					Type:  "output",
					Name:  "DP-1",
					Focus: []int{10},
					Nodes: []I3Node{
						{
							ID:   10,
							Type: "workspace",
							Nodes: []I3Node{
								{ID: 11, Type: "con", FullscreenMode: 1},
							},
						},
						{
							ID:   12,
							Type: "workspace",
							Nodes: []I3Node{
								{ID: 13, Type: "con", FullscreenMode: 0},
							},
						},
					},
				},
				{
					Type:  "output",
					Name:  "HDMI-A-1",
					Focus: []int{20},
					Nodes: []I3Node{
						{
							ID:   20,
							Type: "workspace",
							Nodes: []I3Node{
								{ID: 21, Type: "con", FullscreenMode: 0},
							},
						},
						{
							// inactive workspace with fullscreen window must not count
							ID:   22,
							Type: "workspace",
							Nodes: []I3Node{
								{ID: 23, Type: "con", FullscreenMode: 1},
							},
						},
					},
				},
			},
		}

		got := FullscreenOutputs(root)
		if !got["DP-1"] {
			t.Fatalf("DP-1 should be fullscreen, got %v", got)
		}
		if got["HDMI-A-1"] {
			t.Fatalf("HDMI-A-1 should not be fullscreen, got %v", got)
		}
		if _, ok := got["__i3"]; ok {
			t.Fatalf("__i3 scratchpad output should be ignored, got %v", got)
		}
	})

	t.Run("i3 content container and floating fullscreen", func(t *testing.T) {
		root := &I3Node{
			Type: "root",
			Nodes: []I3Node{
				{
					Type:  "output",
					Name:  "eDP-1",
					Focus: []int{100},
					Nodes: []I3Node{
						{
							ID:    100,
							Type:  "con",
							Name:  "content",
							Focus: []int{101},
							Nodes: []I3Node{
								{
									ID:   101,
									Type: "workspace",
									FloatingNodes: []I3Node{
										{ID: 102, Type: "floating_con", FullscreenMode: 1},
									},
								},
							},
						},
					},
				},
			},
		}

		got := FullscreenOutputs(root)
		if !got["eDP-1"] {
			t.Fatalf("eDP-1 should be fullscreen via floating child, got %v", got)
		}
	})

	t.Run("global fullscreen covers all outputs", func(t *testing.T) {
		root := &I3Node{
			Type: "root",
			Nodes: []I3Node{
				{
					Type:  "output",
					Name:  "DP-1",
					Focus: []int{10},
					Nodes: []I3Node{
						{
							ID:   10,
							Type: "workspace",
							Nodes: []I3Node{
								{ID: 11, Type: "con", FullscreenMode: 2},
							},
						},
					},
				},
				{
					Type:  "output",
					Name:  "HDMI-A-1",
					Focus: []int{20},
					Nodes: []I3Node{
						{
							ID:   20,
							Type: "workspace",
							Nodes: []I3Node{
								{ID: 21, Type: "con", FullscreenMode: 0},
							},
						},
					},
				},
			},
		}

		got := FullscreenOutputs(root)
		if !got["DP-1"] || !got["HDMI-A-1"] {
			t.Fatalf("global fullscreen should mark all outputs, got %v", got)
		}
	})

	t.Run("sway workspace fullscreen_mode ignored", func(t *testing.T) {
		root := &I3Node{
			Type: "root",
			Nodes: []I3Node{
				{
					Type:  "output",
					Name:  "HEADLESS-1",
					Focus: []int{10},
					Nodes: []I3Node{
						{
							ID:             10,
							Type:           "workspace",
							FullscreenMode: 1,
						},
					},
				},
			},
		}
		got := FullscreenOutputs(root)
		if got["HEADLESS-1"] {
			t.Fatalf("empty sway workspace should not report fullscreen, got %v", got)
		}
	})
}
