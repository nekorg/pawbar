// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package i3

import (
	"encoding/json"
	"testing"
)

// a sway tree: a tabbed pair on 1, a sticky floating xwayland window on
// 2, which DP-1 shows
const swayTree = `{"id":1,"type":"root","focus":[2,3],"nodes":[
 {"id":2,"type":"output","name":"eDP-1","focus":[10],"nodes":[
  {"id":10,"type":"workspace","name":"1","focus":[11],"nodes":[
   {"id":11,"type":"con","layout":"tabbed","focus":[13,12],"nodes":[
    {"id":12,"type":"con","name":"left","app_id":"foot","pid":3,"shell":"xdg_shell"},
    {"id":13,"type":"con","name":"right","app_id":"kitty","pid":4,"shell":"xdg_shell","focused":true,"fullscreen_mode":1}
   ]}]}]},
 {"id":3,"type":"output","name":"DP-1","focus":[20],"nodes":[
  {"id":20,"type":"workspace","name":"2:web","focus":[21],"floating_nodes":[
   {"id":21,"type":"floating_con","name":"Steam","pid":9,"shell":"xwayland","sticky":true,
    "window_properties":{"class":"steam","title":"Steam"}}
  ]}]},
 {"id":4,"type":"output","name":"HDMI-A-1","focus":[30],"nodes":[
  {"id":30,"type":"workspace","name":"3","focus":[]}]}
]}`

func TestDescribeWindow(t *testing.T) {
	var root I3Node
	if err := json.Unmarshal([]byte(swayTree), &root); err != nil {
		t.Fatal(err)
	}
	focused := followFocus(findFocused(&root))
	w := describeWindow(pathTo(&root, focused))
	want := WindowInfo{Class: "kitty", Title: "right", Workspace: "1", Pid: 4, Fullscreen: true, Tabbed: true}
	if w != want {
		t.Errorf("focused: %+v\nwant %+v", w, want)
	}

	leaf := followFocus(findOutput(&root, "DP-1"))
	w = describeWindow(pathTo(&root, leaf))
	want = WindowInfo{Class: "steam", Title: "Steam", Workspace: "2:web", Pid: 9, Xwayland: true, Floating: true, Sticky: true}
	if w != want {
		t.Errorf("DP-1: %+v\nwant %+v", w, want)
	}

	if leaf := followFocus(findOutput(&root, "HDMI-A-1")); leaf.Type != "workspace" {
		t.Errorf("an empty workspace should stop at the workspace, got %s", leaf.Type)
	}
}
