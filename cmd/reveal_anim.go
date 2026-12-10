// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"time"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/rs/zerolog"
)

type revealPhase uint8

const (
	revealIdle revealPhase = iota
	revealHiddenBehindFS
	revealPreOverlay
	revealShowing
	revealHiding
	revealHideDrain
	revealPostDropRestore
)

const (
	// grace after moving to overlay so kitty wakes frame callbacks before progress advances
	revealOverlayGrace = 16 * time.Millisecond
	// fallback wait on bottom (!wmAware) so kitty swaps progress=0 before overlay
	revealPreOverlayWait = 35 * time.Millisecond
	// wait on overlay after progress=0 so kitty commits the transparent buffer before dropping
	revealHideDropWait = 35 * time.Millisecond
	// fallback wait on bottom (!wmAware) before restoring full alpha after drop
	revealRestoreWait = 35 * time.Millisecond
)

type revealStep struct {
	active     bool
	moving     bool
	skipRender bool
	progress   float64
	origin     float64
	hiding     bool
	setLayer   string
}

// revealAnim drives the fullscreen reveal/hide shader transition on one bar
// and tracks whether the bar is currently on the overlay layer.
type revealAnim struct {
	phase         revealPhase
	onOverlay     bool
	fullscreen    bool
	occludedDrawn bool
	start         time.Time
	phaseUntil    time.Time
	startProg     float64
	duration      time.Duration
	origin        float64

	lastPtrOrigin float64
	hasPtrOrigin  bool
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// NotePointer records the latest horizontal pointer position on the bar so
// hide animations collapse back toward where the pointer left.
func (a *revealAnim) NotePointer(xPixel, width int) {
	if width <= 0 {
		return
	}
	a.lastPtrOrigin = clamp01(float64(xPixel) / float64(width))
	a.hasPtrOrigin = true
}

// SuppressRender reports whether the bar is hidden behind a fullscreen window
// with a transparent buffer already committed, so redraws can stay in memory.
func (a *revealAnim) SuppressRender() bool {
	return a.phase == revealHiddenBehindFS && a.occludedDrawn
}

// InvalidateOccluded marks the transparent occluded buffer stale (e.g. after resize).
func (a *revealAnim) InvalidateOccluded() {
	a.occludedDrawn = false
}

// MarkOccludedDrawn records that a progress=0 frame was flushed while hidden behind fullscreen.
func (a *revealAnim) MarkOccludedDrawn() {
	if a.phase == revealHiddenBehindFS {
		a.occludedDrawn = true
	}
}

// SetFullscreen updates whether a fullscreen window covers this output.
// It returns true when the caller should flush a frame.
func (a *revealAnim) SetFullscreen(on, hasEffect bool, dur time.Duration) (needRender bool) {
	a.fullscreen = on
	if on {
		if hasEffect && dur > 0 && a.phase == revealIdle && !a.onOverlay {
			a.phase = revealHiddenBehindFS
			a.occludedDrawn = false
			return true
		}
		return false
	}
	if a.phase == revealHiddenBehindFS || a.phase == revealPostDropRestore {
		a.phase = revealIdle
		a.occludedDrawn = false
		return true
	}
	return false
}

// SyncEffect reconciles state after config reload changes whether a reveal
// shader effect is active.
func (a *revealAnim) SyncEffect(hasEffect bool, dur time.Duration) (setLayer string, needRender bool) {
	if !hasEffect || dur <= 0 {
		a.occludedDrawn = false
		switch a.phase {
		case revealHiddenBehindFS, revealPostDropRestore:
			a.phase = revealIdle
			return "", true
		case revealHiding, revealHideDrain:
			a.phase = revealIdle
			if a.onOverlay {
				a.onOverlay = false
				return "bottom", true
			}
			return "", true
		case revealPreOverlay:
			a.phase = revealIdle
			if !a.onOverlay {
				a.onOverlay = true
				return "overlay", true
			}
			return "", true
		case revealShowing:
			a.phase = revealIdle
			return "", true
		}
		return "", false
	}
	if a.fullscreen && !a.onOverlay && a.phase == revealIdle {
		a.phase = revealHiddenBehindFS
		a.occludedDrawn = false
		return "", true
	}
	return "", false
}

func (a *revealAnim) currentProgress(now time.Time) float64 {
	switch a.phase {
	case revealShowing:
		if a.duration <= 0 {
			return 1
		}
		if now.Before(a.start) {
			return a.startProg
		}
		u := clamp01(float64(now.Sub(a.start)) / float64(a.duration))
		return a.startProg + (1-a.startProg)*u
	case revealHiding:
		if a.duration <= 0 {
			return 0
		}
		u := clamp01(float64(now.Sub(a.start)) / float64(a.duration))
		return a.startProg * (1 - u)
	case revealHiddenBehindFS, revealPreOverlay, revealHideDrain, revealPostDropRestore:
		return 0
	default:
		if a.onOverlay {
			return 1
		}
		return 0
	}
}

// StartReveal begins revealing the bar over fullscreen windows. It returns
// "overlay" when the caller should promote the panel layer immediately.
func (a *revealAnim) StartReveal(now time.Time, origin float64, dur time.Duration, hasEffect bool) (setLayer string) {
	a.origin = clamp01(origin)
	if !hasEffect || dur <= 0 {
		a.phase = revealIdle
		a.occludedDrawn = false
		if !a.onOverlay {
			a.onOverlay = true
			return "overlay"
		}
		return ""
	}
	if a.phase == revealPreOverlay {
		a.duration = max(time.Millisecond, dur)
		return ""
	}
	cur := a.currentProgress(now)
	if cur >= 0.999 {
		a.phase = revealIdle
		a.occludedDrawn = false
		if !a.onOverlay {
			a.onOverlay = true
			return "overlay"
		}
		return ""
	}
	if !a.onOverlay {
		if (a.phase == revealHiddenBehindFS && a.occludedDrawn) || a.phase == revealPostDropRestore {
			a.phase = revealShowing
			a.onOverlay = true
			a.occludedDrawn = false
			a.start = now.Add(revealOverlayGrace)
			a.startProg = 0
			a.duration = max(time.Millisecond, dur)
			return "overlay"
		}
		// buffer may still be opaque (!wmAware fallback): paint progress=0 first
		a.phase = revealPreOverlay
		a.occludedDrawn = false
		a.phaseUntil = now.Add(revealPreOverlayWait)
		a.startProg = 0
		a.duration = max(time.Millisecond, dur)
		return ""
	}
	a.phase = revealShowing
	a.occludedDrawn = false
	a.start = now
	a.startProg = cur
	a.duration = max(time.Millisecond, time.Duration(float64(dur)*(1-cur)))
	return ""
}

// StartHide begins hiding the bar back under fullscreen windows. When snap is
// true (fullscreen exited or feature disabled), or no shader effect is active,
// it immediately asks the caller to drop back to "bottom".
func (a *revealAnim) StartHide(now time.Time, fallbackOrigin float64, snap bool, dur time.Duration, hasEffect bool) (setLayer string) {
	if snap || !hasEffect || dur <= 0 {
		a.phase = revealIdle
		a.occludedDrawn = false
		if a.onOverlay {
			a.onOverlay = false
			return "bottom"
		}
		return ""
	}
	if a.phase == revealPreOverlay {
		if a.fullscreen {
			a.phase = revealHiddenBehindFS
			a.occludedDrawn = false
		} else {
			a.phase = revealIdle
		}
		return ""
	}
	if !a.onOverlay {
		if !a.fullscreen && a.phase != revealPostDropRestore {
			a.phase = revealIdle
		}
		return ""
	}
	if a.phase == revealHideDrain {
		return ""
	}
	if a.hasPtrOrigin {
		a.origin = a.lastPtrOrigin
	} else {
		a.origin = clamp01(fallbackOrigin)
	}
	cur := a.currentProgress(now)
	if cur <= 0.001 {
		a.phase = revealHideDrain
		a.phaseUntil = now.Add(revealHideDropWait)
		return ""
	}
	a.phase = revealHiding
	a.start = now
	a.startProg = cur
	a.duration = max(time.Millisecond, time.Duration(float64(dur)*cur))
	return ""
}

// Step advances the animation to now.
func (a *revealAnim) Step(now time.Time) revealStep {
	switch a.phase {
	case revealIdle:
		return revealStep{progress: 1, origin: a.origin}
	case revealHiddenBehindFS:
		return revealStep{active: true, progress: 0, origin: a.origin, hiding: true}
	case revealPreOverlay:
		if now.Before(a.phaseUntil) {
			return revealStep{active: true, moving: true, progress: 0, origin: a.origin}
		}
		a.phase = revealShowing
		a.onOverlay = true
		a.start = now.Add(revealOverlayGrace)
		a.startProg = 0
		return revealStep{active: true, moving: true, progress: 0, origin: a.origin, setLayer: "overlay"}
	case revealShowing:
		if now.Before(a.start) {
			return revealStep{active: true, moving: true, progress: a.startProg, origin: a.origin}
		}
		u := 1.0
		if a.duration > 0 {
			u = clamp01(float64(now.Sub(a.start)) / float64(a.duration))
		}
		if u >= 1 {
			a.phase = revealIdle
			return revealStep{progress: 1, origin: a.origin}
		}
		return revealStep{active: true, moving: true, progress: a.startProg + (1-a.startProg)*u, origin: a.origin}
	case revealHiding:
		u := 1.0
		if a.duration > 0 {
			u = clamp01(float64(now.Sub(a.start)) / float64(a.duration))
		}
		if u >= 1 {
			a.phase = revealHideDrain
			a.phaseUntil = now.Add(revealHideDropWait)
			return revealStep{active: true, moving: true, progress: 0, origin: a.origin, hiding: true}
		}
		return revealStep{active: true, moving: true, progress: a.startProg * (1 - u), origin: a.origin, hiding: true}
	case revealHideDrain:
		if now.Before(a.phaseUntil) {
			return revealStep{active: true, moving: true, progress: 0, origin: a.origin, hiding: true}
		}
		a.onOverlay = false
		if a.fullscreen {
			a.phase = revealHiddenBehindFS
			a.occludedDrawn = true
			return revealStep{skipRender: true, progress: 0, origin: a.origin, hiding: true, setLayer: "bottom"}
		}
		a.phase = revealPostDropRestore
		a.phaseUntil = now.Add(revealRestoreWait)
		return revealStep{active: true, moving: true, progress: 0, origin: a.origin, hiding: true, setLayer: "bottom"}
	case revealPostDropRestore:
		if now.Before(a.phaseUntil) {
			return revealStep{active: true, moving: true, progress: 0, origin: a.origin, hiding: true}
		}
		a.phase = revealIdle
		return revealStep{progress: 1, origin: a.origin}
	default:
		return revealStep{progress: 1, origin: a.origin}
	}
}

// loadRevealEffect instantiates the configured fullscreen reveal shader and
// applies any YAML parameter overrides.
func loadRevealEffect(fx *effects.Set, cfg config.RevealEffectConfig, log zerolog.Logger) (effects.Params, bool) {
	if fx == nil || cfg.Name == "" {
		return effects.Params{}, false
	}
	p, ok := fx.New(cfg.Name)
	if !ok {
		if !fx.Missing(cfg.Name) {
			log.Warn().Msgf("fullscreen_reveal: effect %q not available", cfg.Name)
		}
		return effects.Params{}, false
	}
	for k, v := range cfg.Params {
		if err := v.Apply(p, k); err != nil {
			log.Warn().Msgf("fullscreen_reveal: effect %s param %s: %v", cfg.Name, k, err)
		}
	}
	return p, true
}
