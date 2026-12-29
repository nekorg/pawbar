// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package mpris

import (
	_ "embed"
	"errors"

	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/modules/mpris/menu"
	"github.com/nekorg/pawbar/internal/modules/mpris/player"
)

//go:embed mpris.yaml
var defaults []byte

var errNoPlayer = errors.New("no media player on the session bus")

func init() {
	module.Define(func() *mprisModule { return &mprisModule{} }, module.Def{
		Name:     "mpris",
		Doc:      "media player status via MPRIS",
		States:   []module.StateDef{playing, paused},
		Defaults: defaults,
	},
		module.Verb("play-pause", "toggle playback on the active player", (*mprisModule).playPause),
		module.Verb("raise", "bring the active player's user interface to the front", (*mprisModule).raise),
		module.Verb("menu", "open the player menu at the pointer", (*mprisModule).menu, module.Menu),
	)
}

type Options struct {
	WebCovers bool `yaml:"web_covers"`
}

type data struct {
	Artists string `ph:"artists" doc:"track artists, comma separated"`
	Title   string `ph:"title" doc:"track title"`
}

var (
	playing = module.State("playing", "a player is playing")
	paused  = module.State("paused", "a player is paused")
)

type mprisModule struct {
	ctx   *module.Ctx[Options]
	svc   *player.Service
	track player.Track
}

func (m *mprisModule) Init(ctx *module.Ctx[Options]) error {
	m.ctx = ctx
	svc, err := player.Use(ctx)
	if err != nil {
		return err
	}
	m.svc = svc
	module.On(ctx, svc.OnBar(), func(t player.Track) {
		m.track = t
		playing.Set(ctx, t.Status == player.Playing)
		paused.Set(ctx, t.Status == player.Paused)
	})
	return nil
}

func (m *mprisModule) playPause(module.VerbArgs) error {
	if m.track.ID == "" {
		return errNoPlayer
	}
	m.svc.PlayPause(m.track.ID)
	return nil
}

func (m *mprisModule) raise(module.VerbArgs) error {
	if m.track.ID == "" {
		return errNoPlayer
	}
	if p, _ := m.svc.State().Get(m.track.ID); !p.CanRaise {
		m.ctx.Log("raise: %s cannot be raised", p.Identity)
		return nil
	}
	m.svc.Raise(m.track.ID)
	return nil
}

func (m *mprisModule) menu(a module.VerbArgs) error {
	return m.ctx.Menus().Open(a.Anchor(), menu.Spec(m.svc.State(), m.ctx.Options().WebCovers))
}

func (m *mprisModule) Render(w *module.Writer[data]) {
	w.Text(data{Artists: m.track.Artists, Title: m.track.Title})
}
