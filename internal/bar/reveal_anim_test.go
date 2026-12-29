package bar

import (
	"testing"
	"time"
)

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
