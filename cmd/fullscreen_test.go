// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"sync"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/services/hypr"
	"github.com/nekorg/pawbar/pkg/menus"
	"github.com/nekorg/pawbar/pkg/module"
	"github.com/rs/zerolog"
)

func TestHyprFullscreenOutputs(t *testing.T) {
	mons := []hypr.Monitor{
		{Name: "DP-1", ActiveWorkspace: hypr.ClientWS{Id: 1, Name: "1"}},
		{Name: "HDMI-A-1", ActiveWorkspace: hypr.ClientWS{Id: 2, Name: "2"}},
		{Name: "eDP-1", ActiveWorkspace: hypr.ClientWS{Id: 3, Name: "3"}, SpecialWorkspace: hypr.ClientWS{Id: -98, Name: "special:scratch"}},
		{Name: "DP-2", ActiveWorkspace: hypr.ClientWS{Id: 4, Name: "4"}},
		{Name: "DP-3", ActiveWorkspace: hypr.ClientWS{Id: 5, Name: "5"}, Disabled: true},
	}
	clients := []hypr.Client{
		// maximize only (mode 1) must not count
		{Mapped: true, Fullscreen: 1, Workspace: hypr.ClientWS{Id: 1}},
		// true fullscreen (mode 2) on active workspace
		{Mapped: true, Fullscreen: 2, Workspace: hypr.ClientWS{Id: 2}},
		// fullscreen on open special workspace (mode 3 has bit 2 set)
		{Mapped: true, Fullscreen: 3, Workspace: hypr.ClientWS{Id: -98}},
		// hidden or unmapped or inactive workspace must not count
		{Mapped: false, Fullscreen: 2, Workspace: hypr.ClientWS{Id: 4}},
		{Mapped: true, Hidden: true, Fullscreen: 2, Workspace: hypr.ClientWS{Id: 4}},
		{Mapped: true, Fullscreen: 2, Workspace: hypr.ClientWS{Id: 99}},
		{Mapped: true, Fullscreen: 2, Workspace: hypr.ClientWS{Id: 5}},
	}

	got := hyprFullscreenOutputs(mons, clients)
	if got["DP-1"] {
		t.Fatalf("DP-1 maximize(1) should not be fullscreen: %v", got)
	}
	if !got["HDMI-A-1"] {
		t.Fatalf("HDMI-A-1 fullscreen(2) should be fullscreen: %v", got)
	}
	if !got["eDP-1"] {
		t.Fatalf("eDP-1 special workspace fullscreen(3) should be fullscreen: %v", got)
	}
	if got["DP-2"] {
		t.Fatalf("DP-2 unmapped/hidden should not be fullscreen: %v", got)
	}
	if _, ok := got["DP-3"]; ok {
		t.Fatalf("disabled monitor DP-3 should be omitted: %v", got)
	}
}

type deskMsgType int

const (
	deskMsgDismiss deskMsgType = iota + 1
	deskMsgReveal
	deskMsgFullscreen
)

// deskMsg is one call the desk made on a bar.
type deskMsg struct {
	Type   deskMsgType
	On     bool
	Origin float64
	Snap   bool
}

type brokerHarness struct {
	b     *desk
	mu    sync.Mutex
	modes map[string]menus.CatcherMode
	bars  map[string]*testBarPeer
}

type testBarPeer struct {
	bar  *deskBar
	msgs chan deskMsg
}

func newBrokerHarness(t *testing.T, outputs ...string) *brokerHarness {
	t.Helper()
	h := &brokerHarness{
		modes: make(map[string]menus.CatcherMode),
		bars:  make(map[string]*testBarPeer),
	}
	h.b = &desk{
		log:           zerolog.Nop(),
		bars:          make(map[*deskBar]struct{}),
		outputs:       outputs,
		reveal:        make(map[string]*outputReveal),
		safetyTimeout: 60 * time.Millisecond,
		setCatcherMode: func(output string, mode menus.CatcherMode) {
			h.mu.Lock()
			h.modes[output] = mode
			h.mu.Unlock()
		},
	}
	for _, out := range outputs {
		msgs := make(chan deskMsg, 16)
		bar := &deskBar{
			d:       h.b,
			output:  out,
			dismiss: func() { msgs <- deskMsg{Type: deskMsgDismiss} },
			reveal: func(on bool, origin float64, snap bool) {
				msgs <- deskMsg{Type: deskMsgReveal, On: on, Origin: origin, Snap: snap}
			},
			fullscreen: func(on bool) { msgs <- deskMsg{Type: deskMsgFullscreen, On: on} },
			shaders:    func(string) {},
		}
		h.b.bars[bar] = struct{}{}
		h.bars[out] = &testBarPeer{bar: bar, msgs: msgs}
	}
	t.Cleanup(func() {
		h.b.mu.Lock()
		h.b.closed = true
		for _, st := range h.b.reveal {
			st.stopDwell()
			st.stopHide()
		}
		h.b.mu.Unlock()
	})
	return h
}

func (h *brokerHarness) mode(output string) menus.CatcherMode {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.modes[output]
}

func (h *brokerHarness) waitMsg(t *testing.T, output string, timeout time.Duration) deskMsg {
	t.Helper()
	select {
	case m := <-h.bars[output].msgs:
		return m
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for desk call on %s", output)
		return deskMsg{}
	}
}

func (h *brokerHarness) expectNoMsg(t *testing.T, output string, d time.Duration) {
	t.Helper()
	select {
	case m := <-h.bars[output].msgs:
		t.Fatalf("unexpected desk call on %s: %+v", output, m)
	case <-time.After(d):
	}
}

func TestBrokerFullscreenRevealWMMode(t *testing.T) {
	h := newBrokerHarness(t, "HDMI-A-1", "eDP-1")
	cfg := config.FullscreenReveal{Toggle: config.Toggle[config.RevealSettings]{On: true, Val: config.RevealSettings{Delay: module.Duration(30 * time.Millisecond), HideDelay: module.Duration(35 * time.Millisecond)}}}
	h.b.setFullscreenReveal(cfg, true)
	h.b.setFullscreenOutputs(map[string]bool{"HDMI-A-1": true, "eDP-1": false})

	// HDMI-A-1 receives MsgFullscreen On=true; eDP-1 stays quiet
	m := h.waitMsg(t, "HDMI-A-1", 200*time.Millisecond)
	if m.Type != deskMsgFullscreen || !m.On {
		t.Fatalf("got %+v, want MsgFullscreen On=true", m)
	}
	h.expectNoMsg(t, "eDP-1", 30*time.Millisecond)

	if got := h.mode("HDMI-A-1"); got != menus.CatcherStrip {
		t.Fatalf("HDMI-A-1 mode = %v, want CatcherStrip", got)
	}
	if got := h.mode("eDP-1"); got != menus.CatcherParked {
		t.Fatalf("eDP-1 mode = %v, want CatcherParked", got)
	}

	// brief brush cancels dwell
	h.b.stripHover("HDMI-A-1", true, 0.25)
	time.Sleep(10 * time.Millisecond)
	h.b.stripHover("HDMI-A-1", false, 0)
	h.expectNoMsg(t, "HDMI-A-1", 40*time.Millisecond)

	// dwell past delay reveals bar with origin and parks catcher on overlay
	h.b.stripHover("HDMI-A-1", true, 0.3)
	m = h.waitMsg(t, "HDMI-A-1", 200*time.Millisecond)
	if m.Type != deskMsgReveal || !m.On || m.Origin != 0.3 {
		t.Fatalf("got %+v, want MsgReveal On=true Origin=0.3", m)
	}
	if got := h.mode("HDMI-A-1"); got != menus.CatcherParkedOverlay {
		t.Fatalf("HDMI-A-1 mode = %v, want CatcherParkedOverlay", got)
	}

	// pointer never enters bar -> safety timeout hides it
	m = h.waitMsg(t, "HDMI-A-1", 200*time.Millisecond)
	if m.Type != deskMsgReveal || m.On || m.Snap {
		t.Fatalf("got %+v, want safety MsgReveal On=false Snap=false", m)
	}
	if got := h.mode("HDMI-A-1"); got != menus.CatcherStrip {
		t.Fatalf("HDMI-A-1 mode = %v, want CatcherStrip after safety hide", got)
	}

	// reveal again and enter bar: cancels safety timeout
	h.b.stripHover("HDMI-A-1", true, 0.7)
	m = h.waitMsg(t, "HDMI-A-1", 200*time.Millisecond)
	if m.Type != deskMsgReveal || !m.On || m.Origin != 0.7 {
		t.Fatalf("got %+v, want MsgReveal On=true Origin=0.7", m)
	}
	h.b.pointerChanged("HDMI-A-1", true)
	h.expectNoMsg(t, "HDMI-A-1", 90*time.Millisecond)

	// open menu on HDMI-A-1 -> overlay cover on fullscreen output, top cover on normal output
	h.b.setMenu(h.bars["HDMI-A-1"].bar, true, true)
	if got := h.mode("HDMI-A-1"); got != menus.CatcherCoverOverlay {
		t.Fatalf("HDMI-A-1 mode = %v, want CatcherCoverOverlay", got)
	}
	if got := h.mode("eDP-1"); got != menus.CatcherCoverTop {
		t.Fatalf("eDP-1 mode = %v, want CatcherCoverTop", got)
	}

	// pointer moves off bar onto menu -> bar must stay revealed while menu is open
	h.b.pointerChanged("HDMI-A-1", false)
	h.expectNoMsg(t, "HDMI-A-1", 80*time.Millisecond)

	// click outside dismisses menu and arms hide_delay since pointer is off bar
	h.b.caught()
	m = h.waitMsg(t, "HDMI-A-1", 200*time.Millisecond)
	if m.Type != deskMsgDismiss {
		t.Fatalf("got %+v, want MsgDismiss", m)
	}
	if got := h.mode("HDMI-A-1"); got != menus.CatcherParkedOverlay {
		t.Fatalf("HDMI-A-1 mode = %v, want CatcherParkedOverlay while hide_delay runs", got)
	}
	m = h.waitMsg(t, "HDMI-A-1", 200*time.Millisecond)
	if m.Type != deskMsgReveal || m.On {
		t.Fatalf("got %+v, want MsgReveal On=false after menu dismiss", m)
	}
	if got := h.mode("HDMI-A-1"); got != menus.CatcherStrip {
		t.Fatalf("HDMI-A-1 mode = %v, want CatcherStrip", got)
	}

	// reveal again, then exit fullscreen -> MsgFullscreen On=false + snap demote
	h.b.stripHover("HDMI-A-1", true, 0.5)
	_ = h.waitMsg(t, "HDMI-A-1", 200*time.Millisecond)
	h.b.pointerChanged("HDMI-A-1", true)
	h.b.setFullscreenOutputs(map[string]bool{"HDMI-A-1": false, "eDP-1": false})
	m = h.waitMsg(t, "HDMI-A-1", 200*time.Millisecond)
	if m.Type != deskMsgFullscreen || m.On {
		t.Fatalf("got %+v, want MsgFullscreen On=false on fullscreen exit", m)
	}
	m = h.waitMsg(t, "HDMI-A-1", 200*time.Millisecond)
	if m.Type != deskMsgReveal || m.On || !m.Snap {
		t.Fatalf("got %+v, want MsgReveal On=false Snap=true on fullscreen exit", m)
	}
	if got := h.mode("HDMI-A-1"); got != menus.CatcherParked {
		t.Fatalf("HDMI-A-1 mode = %v, want CatcherParked", got)
	}

	// disabling via hot reload clears fullscreen state and demotes revealed bar cleanly
	h.b.setFullscreenOutputs(map[string]bool{"HDMI-A-1": true, "eDP-1": false})
	m = h.waitMsg(t, "HDMI-A-1", 200*time.Millisecond)
	if m.Type != deskMsgFullscreen || !m.On {
		t.Fatalf("got %+v, want MsgFullscreen On=true", m)
	}
	h.b.pointerChanged("HDMI-A-1", false)
	h.b.stripHover("HDMI-A-1", true, 0.5)
	_ = h.waitMsg(t, "HDMI-A-1", 200*time.Millisecond)
	h.b.pointerChanged("HDMI-A-1", true)
	h.b.setFullscreenReveal(config.FullscreenReveal{}, false)
	m = h.waitMsg(t, "HDMI-A-1", 200*time.Millisecond)
	if m.Type != deskMsgFullscreen || m.On {
		t.Fatalf("got %+v, want MsgFullscreen On=false on disable", m)
	}
	m = h.waitMsg(t, "HDMI-A-1", 200*time.Millisecond)
	if m.Type != deskMsgReveal || m.On || !m.Snap {
		t.Fatalf("got %+v, want MsgReveal On=false Snap=true on disable", m)
	}
	if got := h.mode("HDMI-A-1"); got != menus.CatcherParked {
		t.Fatalf("HDMI-A-1 mode = %v, want CatcherParked after disable", got)
	}
}

func TestBrokerFullscreenRevealFallbackMode(t *testing.T) {
	h := newBrokerHarness(t, "DP-1")
	cfg := config.FullscreenReveal{Toggle: config.Toggle[config.RevealSettings]{On: true, Val: config.RevealSettings{Delay: module.Duration(25 * time.Millisecond), HideDelay: module.Duration(25 * time.Millisecond)}}}
	h.b.setFullscreenReveal(cfg, false)

	// fallback arms strip when pointer is not on bar
	if got := h.mode("DP-1"); got != menus.CatcherStrip {
		t.Fatalf("DP-1 mode = %v, want CatcherStrip", got)
	}

	// hovering the visible bar parks the strip so top-edge clicks pass through
	h.b.pointerChanged("DP-1", true)
	if got := h.mode("DP-1"); got != menus.CatcherParked {
		t.Fatalf("DP-1 mode = %v, want CatcherParked on bar hover", got)
	}

	// leaving the bar re-arms the strip
	h.b.pointerChanged("DP-1", false)
	if got := h.mode("DP-1"); got != menus.CatcherStrip {
		t.Fatalf("DP-1 mode = %v, want CatcherStrip on bar leave", got)
	}

	// hovering strip reveals bar, menu gets overlay cover, closing menu hides bar
	h.b.stripHover("DP-1", true, 0.4)
	m := h.waitMsg(t, "DP-1", 200*time.Millisecond)
	if m.Type != deskMsgReveal || !m.On || m.Origin != 0.4 {
		t.Fatalf("got %+v, want MsgReveal On=true Origin=0.4", m)
	}
	h.b.pointerChanged("DP-1", true)
	// a hovered menu holds the bar up but must not eat clicks
	h.b.setMenu(h.bars["DP-1"].bar, true, false)
	if got := h.mode("DP-1"); got != menus.CatcherParkedOverlay {
		t.Fatalf("DP-1 mode = %v, want CatcherParkedOverlay", got)
	}
	h.b.setMenu(h.bars["DP-1"].bar, true, true)
	if got := h.mode("DP-1"); got != menus.CatcherCoverOverlay {
		t.Fatalf("DP-1 mode = %v, want CatcherCoverOverlay", got)
	}
	h.b.pointerChanged("DP-1", false)
	h.b.setMenu(h.bars["DP-1"].bar, false, false)
	m = h.waitMsg(t, "DP-1", 200*time.Millisecond)
	if m.Type != deskMsgReveal || m.On {
		t.Fatalf("got %+v, want MsgReveal On=false after menu close", m)
	}
	if got := h.mode("DP-1"); got != menus.CatcherStrip {
		t.Fatalf("DP-1 mode = %v, want CatcherStrip", got)
	}
}

func TestBrokerMidHidePointerReentry(t *testing.T) {
	h := newBrokerHarness(t, "HDMI-A-1")
	cfg := config.FullscreenReveal{Toggle: config.Toggle[config.RevealSettings]{On: true, Val: config.RevealSettings{Delay: module.Duration(15 * time.Millisecond), HideDelay: module.Duration(15 * time.Millisecond), Duration: module.Duration(200 * time.Millisecond), Effect: config.RevealEffectConfig{Name: "reveal.beam"}}}}
	h.b.setFullscreenReveal(cfg, true)
	h.b.setFullscreenOutputs(map[string]bool{"HDMI-A-1": true})
	_ = h.waitMsg(t, "HDMI-A-1", 200*time.Millisecond) // MsgFullscreen On=true

	h.b.stripHover("HDMI-A-1", true, 0.25)
	_ = h.waitMsg(t, "HDMI-A-1", 200*time.Millisecond)
	h.b.pointerChanged("HDMI-A-1", true)
	h.b.pointerChanged("HDMI-A-1", false)

	// hide fires with Snap=false
	m := h.waitMsg(t, "HDMI-A-1", 200*time.Millisecond)
	if m.Type != deskMsgReveal || m.On || m.Snap {
		t.Fatalf("got %+v, want MsgReveal On=false Snap=false", m)
	}

	// pointer returns during the 200ms hide animation -> re-promotes cleanly
	h.b.pointerChanged("HDMI-A-1", true)
	m = h.waitMsg(t, "HDMI-A-1", 200*time.Millisecond)
	if m.Type != deskMsgReveal || !m.On {
		t.Fatalf("got %+v, want MsgReveal On=true on mid-hide re-entry", m)
	}
	if got := h.mode("HDMI-A-1"); got != menus.CatcherParkedOverlay {
		t.Fatalf("mode = %v, want CatcherParkedOverlay", got)
	}
}

func TestRevealAnimLifecycle(t *testing.T) {
	var a revealAnim
	t0 := time.Now()
	dur := 200 * time.Millisecond

	// entering fullscreen pre-arms a single progress=0 render, then suppresses renders
	if !a.SetFullscreen(true, true, dur) {
		t.Fatal("SetFullscreen(true) should request initial progress=0 render")
	}
	if a.SuppressRender() {
		t.Fatal("SuppressRender should be false before occluded frame is drawn")
	}
	st := a.Step(t0)
	if !st.active || st.moving || st.progress != 0 || st.setLayer != "" {
		t.Fatalf("hidden behind fs step = %+v", st)
	}
	a.MarkOccludedDrawn()
	if !a.SuppressRender() {
		t.Fatal("SuppressRender should be true after occluded frame is drawn")
	}

	// reveal from pre-armed alpha=0 promotes immediately and holds 0 during overlay grace
	if layer := a.StartReveal(t0, 0.3, dur, true); layer != "overlay" {
		t.Fatalf("StartReveal layer = %q, want overlay", layer)
	}
	if a.SuppressRender() {
		t.Fatal("SuppressRender should be false while revealing")
	}
	st = a.Step(t0.Add(revealOverlayGrace / 2))
	if !st.active || !st.moving || st.hiding || st.progress != 0 {
		t.Fatalf("grace reveal step = %+v", st)
	}
	st = a.Step(t0.Add(revealOverlayGrace + 100*time.Millisecond))
	if !st.active || !st.moving || st.hiding || st.setLayer != "" || st.origin != 0.3 || st.progress < 0.49 || st.progress > 0.51 {
		t.Fatalf("mid reveal = %+v", st)
	}
	st = a.Step(t0.Add(revealOverlayGrace + dur))
	if st.active || st.moving || st.progress != 1 || st.setLayer != "" {
		t.Fatalf("end reveal = %+v", st)
	}

	// hide uses last pointer origin and defers drop until after drain
	a.NotePointer(1440, 1920)
	tHide := t0.Add(400 * time.Millisecond)
	if layer := a.StartHide(tHide, 0.3, false, dur, true); layer != "" {
		t.Fatalf("StartHide should defer layer drop, got %q", layer)
	}
	st = a.Step(tHide.Add(100 * time.Millisecond))
	if !st.active || !st.moving || !st.hiding || st.setLayer != "" || st.origin != 0.75 || st.progress < 0.49 || st.progress > 0.51 {
		t.Fatalf("mid hide = %+v", st)
	}

	// re-entering mid-hide reverses from current progress without re-promoting layer
	if layer := a.StartReveal(tHide.Add(100*time.Millisecond), 0.75, dur, true); layer != "" {
		t.Fatalf("mid-hide StartReveal layer = %q, want empty", layer)
	}
	st = a.Step(tHide.Add(150 * time.Millisecond))
	if !st.active || !st.moving || st.hiding || st.progress < 0.74 || st.progress > 0.76 {
		t.Fatalf("reversing reveal = %+v", st)
	}
	_ = a.Step(tHide.Add(300 * time.Millisecond))

	// full hide drains at progress=0 on overlay, then drops to bottom with skipRender and suppresses
	tHide2 := tHide.Add(400 * time.Millisecond)
	_ = a.StartHide(tHide2, 0.5, false, dur, true)
	st = a.Step(tHide2.Add(dur))
	if !st.active || !st.moving || !st.hiding || st.progress != 0 || st.setLayer != "" {
		t.Fatalf("hide drain start = %+v", st)
	}
	st = a.Step(tHide2.Add(dur + revealHideDropWait))
	if st.active || st.moving || !st.skipRender || st.setLayer != "bottom" {
		t.Fatalf("hide drain end = %+v", st)
	}
	if !a.SuppressRender() {
		t.Fatal("SuppressRender should be true right after hide drops behind fullscreen")
	}

	// exiting fullscreen clears suppression and asks for a full-opaque render
	if !a.SetFullscreen(false, true, dur) {
		t.Fatal("SetFullscreen(false) should request full-opaque render")
	}
	if a.SuppressRender() {
		t.Fatal("SuppressRender should be false after fullscreen exits")
	}

	// snap hide drops immediately
	a.SetFullscreen(true, true, dur)
	a.MarkOccludedDrawn()
	if layer := a.StartReveal(tHide2.Add(500*time.Millisecond), 0.5, dur, true); layer != "overlay" {
		t.Fatalf("re-reveal layer = %q, want overlay", layer)
	}
	if layer := a.StartHide(tHide2.Add(550*time.Millisecond), 0.5, true, dur, true); layer != "bottom" {
		t.Fatalf("snap hide layer = %q, want bottom", layer)
	}
	if st := a.Step(tHide2.Add(560 * time.Millisecond)); st.active || st.moving {
		t.Fatalf("snap hide left anim active: %+v", st)
	}
}

func TestRevealAnimFallbackWithoutFullscreenState(t *testing.T) {
	var a revealAnim
	t0 := time.Now()
	dur := 200 * time.Millisecond

	// without fullscreen pre-arming (!wmAware), StartReveal paints progress=0 first then promotes
	if layer := a.StartReveal(t0, 0.4, dur, true); layer != "" {
		t.Fatalf("fallback StartReveal layer = %q, want deferred", layer)
	}
	st := a.Step(t0.Add(10 * time.Millisecond))
	if !st.active || !st.moving || st.progress != 0 || st.setLayer != "" {
		t.Fatalf("pre-overlay step = %+v", st)
	}
	st = a.Step(t0.Add(revealPreOverlayWait))
	if !st.active || !st.moving || st.progress != 0 || st.setLayer != "overlay" {
		t.Fatalf("promote step = %+v", st)
	}
	// settles at 1
	st = a.Step(t0.Add(revealPreOverlayWait + revealOverlayGrace + dur))
	if st.active || st.progress != 1 {
		t.Fatalf("fallback reveal end = %+v", st)
	}

	// hide drains on overlay, drops to bottom, waits in post-drop restore, then restores full alpha
	tH := t0.Add(500 * time.Millisecond)
	_ = a.StartHide(tH, 0.4, false, dur, true)
	_ = a.Step(tH.Add(dur))
	st = a.Step(tH.Add(dur + revealHideDropWait))
	if !st.active || !st.moving || st.progress != 0 || st.setLayer != "bottom" {
		t.Fatalf("fallback hide drop = %+v", st)
	}
	st = a.Step(tH.Add(dur + revealHideDropWait + revealRestoreWait))
	if st.active || st.moving || st.progress != 1 || st.setLayer != "" {
		t.Fatalf("fallback restore = %+v", st)
	}
}

func TestRevealAnimSyncEffect(t *testing.T) {
	var a revealAnim
	dur := 200 * time.Millisecond
	a.SetFullscreen(true, true, dur)
	a.MarkOccludedDrawn()
	if layer, render := a.SyncEffect(false, 0); layer != "" || !render {
		t.Fatalf("SyncEffect off from hidden = layer=%q render=%v, want empty,true", layer, render)
	}
	if a.SuppressRender() {
		t.Fatal("SuppressRender should clear when reveal effect turns off")
	}
	if layer, render := a.SyncEffect(true, dur); layer != "" || !render {
		t.Fatalf("SyncEffect on while fullscreen = layer=%q render=%v, want empty,true", layer, render)
	}
}
