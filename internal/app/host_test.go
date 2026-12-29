package app

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/bar"
	"github.com/nekorg/pawbar/internal/config"
)

func TestKittyClickInterval(t *testing.T) {
	dir := t.TempDir()
	conf := dir + "/kitty.conf"
	write := func(s string) {
		if err := os.WriteFile(conf, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	k := config.KittySettings{Config: conf}

	write("font_size 11\n")
	if d, set := kittyClickInterval(k); set || d != bar.DefaultClickInterval {
		t.Fatalf("unset: %v %v", d, set)
	}
	if !slices.Contains(instanceOverrides(k, [3]int{1, 0, 0}, "", nil), "click_interval=0.4") {
		t.Fatal("unset interval not passed to kitty")
	}

	write("click_interval 0.3\nclick_interval   0.25\n")
	if d, set := kittyClickInterval(k); !set || d != 250*time.Millisecond {
		t.Fatalf("kitty.conf: %v %v", d, set)
	}
	if slices.ContainsFunc(instanceOverrides(k, [3]int{1, 0, 0}, "", nil), func(s string) bool { return strings.HasPrefix(s, "click_interval") }) {
		t.Fatal("overrode the user's interval")
	}

	k.Overrides = []string{"click_interval=0.5"}
	if d, _ := kittyClickInterval(k); d != 500*time.Millisecond {
		t.Fatalf("overrides win: %v", d)
	}

	write("click_interval -1.0\n")
	k.Overrides = nil
	if _, set := kittyClickInterval(k); set {
		t.Fatal("negative means kitty picks, which is unset")
	}
}

func TestKittyOnX11(t *testing.T) {
	conf := t.TempDir() + "/kitty.conf"
	k := config.KittySettings{Config: conf}
	t.Setenv("KITTY_DISABLE_WAYLAND", "")
	t.Setenv("WAYLAND_SOCKET", "")
	for _, c := range []struct {
		wayland, conf string
		want          bool
	}{
		{"wayland-1", "", false},
		{"", "", true},
		{"wayland-1", "linux_display_server x11\n", true},
		{"", "linux_display_server wayland\n", false},
		{"wayland-1", "linux_display_server auto\n", false},
	} {
		t.Setenv("WAYLAND_DISPLAY", c.wayland)
		if err := os.WriteFile(conf, []byte(c.conf), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := kittyOnX11(k); got != c.want {
			t.Errorf("WAYLAND_DISPLAY=%q kitty.conf %q: x11 %v, want %v", c.wayland, c.conf, got, c.want)
		}
	}
	t.Setenv("KITTY_DISABLE_WAYLAND", "1")
	t.Setenv("WAYLAND_DISPLAY", "wayland-1")
	_ = os.WriteFile(conf, nil, 0o644)
	if !kittyOnX11(k) {
		t.Error("KITTY_DISABLE_WAYLAND still picked wayland")
	}
}
