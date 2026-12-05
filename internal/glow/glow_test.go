package glow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInstallWritesTheGlowPipeline(t *testing.T) {
	dir := t.TempDir()
	ov, err := Install(dir)
	if err != nil {
		t.Fatal(err)
	}
	if ov != "custom_shaders="+filepath.Join(dir, "katnip.pipeline") {
		t.Fatalf("override = %q", ov)
	}
	pl, err := os.ReadFile(filepath.Join(dir, "katnip.pipeline"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(pl), "animation_start user:"+Event) || !strings.Contains(string(pl), "shaders glow.slang") {
		t.Fatalf("pipeline:\n%s", pl)
	}
	for _, f := range []string{"glow.slang", "strip.slang"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Error(err)
		}
	}
}

func TestAnimFadesInInPlace(t *testing.T) {
	var g Anim
	t0 := time.Unix(100, 0)
	g.Show(10, 50, t0)
	if s := g.at(t0); s.x0 != 10 || s.x1 != 50 || s.a != 0 {
		t.Fatalf("start = %+v, want in place and dark", s)
	}
	if mid := g.at(t0.Add(duration / 2)); mid.a <= 0 || mid.a >= 1 || mid.x0 != 10 {
		t.Fatalf("mid = %+v", mid)
	}
	if !g.Moving(t0.Add(duration/2)) || g.Moving(t0.Add(duration)) {
		t.Fatal("Moving wrong around the end")
	}
	if s := g.at(t0.Add(duration)); s != (state{10, 50, 1}) {
		t.Fatalf("end = %+v", s)
	}
}

func TestAnimSlidesBetweenModulesAndFadesOutInPlace(t *testing.T) {
	var g Anim
	t0 := time.Unix(100, 0)
	g.Show(10, 50, t0)
	t1 := t0.Add(time.Second)
	g.Show(100, 160, t1)
	if s := g.at(t1); s != (state{10, 50, 1}) {
		t.Fatalf("slide start = %+v, want the old place, lit", s)
	}
	mid := g.at(t1.Add(duration / 2))
	if mid.a != 1 || mid.x0 <= 10 || mid.x0 >= 100 {
		t.Fatalf("slide mid = %+v", mid)
	}
	t2 := t1.Add(time.Second)
	g.Hide(t2)
	if s := g.at(t2.Add(duration)); s != (state{100, 160, 0}) {
		t.Fatalf("hidden = %+v", s)
	}
	// coming back after it went dark fades in at the new place, no slide
	t3 := t2.Add(time.Second)
	g.Show(300, 320, t3)
	if s := g.at(t3); s.x0 != 300 || s.a != 0 {
		t.Fatalf("return = %+v", s)
	}
}

func TestAnimRepeatTargetDoesNotRestart(t *testing.T) {
	var g Anim
	t0 := time.Unix(100, 0)
	g.Show(10, 50, t0)
	g.Show(10, 50, t0.Add(duration/2))
	if g.Moving(t0.Add(duration)) {
		t.Fatal("same target restarted the fade")
	}
	g.Hide(t0.Add(time.Second))
	g.Hide(t0.Add(time.Second + duration/2))
	if g.Moving(t0.Add(time.Second + duration)) {
		t.Fatal("second Hide restarted the fade")
	}
}
