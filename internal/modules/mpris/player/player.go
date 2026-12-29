// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package player

import (
	"math"
	"strings"
	"time"
	"unicode"

	"github.com/godbus/dbus/v5"
)

type Status string

const (
	Playing Status = "Playing"
	Paused  Status = "Paused"
	Stopped Status = "Stopped"
)

type Loop string

const (
	LoopNone     Loop = "None"
	LoopTrack    Loop = "Track"
	LoopPlaylist Loop = "Playlist"
)

// Player is one media player as it last described itself.
type Player struct {
	// ID is its connection on the bus. it stays the same until the player
	// leaves and is what every method here takes.
	ID       string
	Name     string // bus name without the mpris prefix
	Identity string
	Status   Status // empty until it answered

	Title, Album string
	Artists      []string
	ArtURL       string
	Track        dbus.ObjectPath
	Length       time.Duration // 0 is unknown

	Shuffle bool
	Loop    Loop
	Volume  float64

	CanPlay, CanPause, CanNext, CanPrev, CanSeek, CanRaise bool
	// not every player has these
	HasShuffle, HasLoop, HasVolume bool

	Pinned bool

	rate  float64
	pos   time.Duration
	posAt time.Time
}

// CanToggle reports whether play-pause does anything right now.
func (p *Player) CanToggle() bool {
	if p.Status == Playing {
		return p.CanPause
	}
	return p.CanPlay
}

// Position is where the track is at t, going by when the player last said.
func (p *Player) Position(t time.Time) time.Duration {
	pos := p.pos
	if p.Status == Playing && !p.posAt.IsZero() {
		pos += time.Duration(float64(t.Sub(p.posAt)) * p.rate)
	}
	if p.Length > 0 {
		pos = min(pos, p.Length)
	}
	return max(pos, 0)
}

func (p *Player) setPosition(us int64, now time.Time) {
	p.pos, p.posAt = micros(us), now
}

func (p *Player) key() pinKey {
	app, _, _ := strings.Cut(p.Name, ".")
	return pinKey{app, p.Identity}
}

// apply takes properties of either mpris interface, all of them or only what
// changed.
func (p *Player) apply(props map[string]dbus.Variant, now time.Time) {
	// the clock ran at the old rate and status up to now
	if _, ok := props["Position"]; !ok {
		p.pos, p.posAt = p.Position(now), now
	}
	// first, a new track puts the position back to 0
	if m, ok := props["Metadata"].Value().(map[string]dbus.Variant); ok {
		p.applyMetadata(m)
	}
	for name, v := range props {
		switch name {
		case "Identity":
			p.Identity = clean(str(v))
		case "CanRaise":
			p.CanRaise = truth(v)
		case "PlaybackStatus":
			p.Status = Status(str(v))
		case "Position":
			p.setPosition(integer(v), now)
		case "Rate":
			if r, ok := v.Value().(float64); ok && r > 0 && !math.IsInf(r, 0) {
				p.rate = r
			}
		case "Shuffle":
			p.Shuffle, p.HasShuffle = truth(v), true
		case "LoopStatus":
			p.Loop, p.HasLoop = Loop(str(v)), true
		case "Volume":
			if f, ok := v.Value().(float64); ok && !math.IsNaN(f) {
				p.Volume, p.HasVolume = max(f, 0), true
			}
		case "CanPlay":
			p.CanPlay = truth(v)
		case "CanPause":
			p.CanPause = truth(v)
		case "CanGoNext":
			p.CanNext = truth(v)
		case "CanGoPrevious":
			p.CanPrev = truth(v)
		case "CanSeek":
			p.CanSeek = truth(v)
		}
	}
}

// applyMetadata replaces the track info: Metadata is always the whole thing,
// so what is missing the new track doesn't have.
func (p *Player) applyMetadata(m map[string]dbus.Variant) {
	track, title := p.Track, p.Title
	p.Title = clean(str(m["xesam:title"]))
	p.Album = clean(str(m["xesam:album"]))
	p.ArtURL = str(m["mpris:artUrl"])
	p.Length = micros(integer(m["mpris:length"]))
	p.Artists = nil
	if artists, ok := m["xesam:artist"].Value().([]string); ok {
		for _, a := range artists {
			if a = clean(a); a != "" {
				p.Artists = append(p.Artists, a)
			}
		}
	}
	// the spec wants an object path, some players send a string
	switch id := m["mpris:trackid"].Value().(type) {
	case dbus.ObjectPath:
		p.Track = id
	case string:
		p.Track = dbus.ObjectPath(id)
	default:
		p.Track = ""
	}
	if p.Track != track || p.Title != title {
		p.pos = 0
	}
}

func str(v dbus.Variant) string {
	s, _ := v.Value().(string)
	return s
}

func truth(v dbus.Variant) bool {
	b, _ := v.Value().(bool)
	return b
}

// integer is lenient, players disagree on the type of a length.
func integer(v dbus.Variant) int64 {
	switch n := v.Value().(type) {
	case int64:
		return n
	case uint64:
		return int64(min(n, math.MaxInt64))
	case int32:
		return int64(n)
	case uint32:
		return int64(n)
	case float64:
		return int64(n)
	}
	return 0
}

// micros caps at a year, some streams claim to go on for longer than a
// Duration can say.
func micros(us int64) time.Duration {
	const year = 365 * 24 * time.Hour
	return time.Duration(min(max(us, 0), int64(year/time.Microsecond))) * time.Microsecond
}

// clean makes player text safe for one line of a terminal.
func clean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "")))
}

// pick keeps cur for as long as it plays, then prefers whatever else is
// playing. with nothing playing cur stays, so a click resumes what it paused.
func pick(cur string, players []*Player) string {
	var play, pause string
	have := false
	for _, p := range players {
		have = have || p.ID == cur
		switch p.Status {
		case Playing:
			if p.ID == cur {
				return cur
			}
			if play == "" {
				play = p.ID
			}
		case Paused:
			if pause == "" {
				pause = p.ID
			}
		}
	}
	switch {
	case play != "":
		return play
	case have:
		return cur
	case pause != "":
		return pause
	case len(players) > 0:
		return players[0].ID
	}
	return ""
}
