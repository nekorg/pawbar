// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package volume

import (
	_ "embed"

	"github.com/nekorg/pawbar/internal/module"
)

//go:embed volume.yaml
var defaults []byte

type Options struct {
	Icons         []string `yaml:"icons"`
	AvailableOnly bool     `yaml:"available_only"`
}

type data struct {
	Icon    string `ph:"icon" doc:"volume level icon"`
	Percent int    `ph:"percent" doc:"volume percentage"`
	Sink    string `ph:"sink" doc:"default sink description"`
}

var (
	muted        = module.State("muted", "the default sink is muted")
	disconnected = module.State("disconnected", "no connection to the audio server")
)

func init() {
	module.Define(func() *volumeModule { return &volumeModule{} }, module.Def{
		Name:            "volume",
		Doc:             "default-sink volume via pulseaudio/pipewire",
		States:          []module.StateDef{muted, disconnected},
		Defaults:        defaults,
		AttachedEffects: []string{"meter"},
	},
		module.Verb("toggle-mute", "mute/unmute the default sink", (*volumeModule).toggleMute),
		module.Verb("change", "change the volume by +5 or -5, or set it to 50", (*volumeModule).change, module.Smooth, module.LevelArg),
		module.Verb("menu", "open the output-device picker", (*volumeModule).menu, module.Menu),
	)
}
