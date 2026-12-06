//go:build linux

package effects

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nekorg/katnip"
	"go.rockorager.dev/vaxis"
)

// the pipeline in a real kitty, in a headless sway so nothing shows up on
// the desktop. Opt in with PAWBAR_INTEGRATION=1; needs sway, grim, kitty and
// slangc. The test binary runs itself inside kitty as the panel.

const (
	childEnv = "PAWBAR_FX_CHILD"
	appID    = "pawbar-fx-test"
	glowX0   = 400
	glowX1   = 800
	// bars paints tint over every 100 px whose byte is set
	barsSrc = `#language slang 2026
import pawbar_v1;

struct Params {
    float3 tint;
    [Max(16)] Bulk levels;
};

float4 draw(float4 color, Ctx c, Params p) {
    uint i = uint((c.px.x - c.rect.x) / 100.0);
    return c.byte_at(p.levels, i) > 127u ? float4(p.tint, 1.0) : color;
}
`
)

var barsBytes = []byte{255, 0, 255, 0, 0, 255}

func TestMain(m *testing.M) {
	if dir := os.Getenv(childEnv); dir != "" {
		if f, err := os.Create(filepath.Join(dir, "child.log")); err == nil {
			syscall.Dup2(int(f.Fd()), 2)
		}
		if err := child(dir); err != nil {
			os.WriteFile(filepath.Join(dir, "child.err"), []byte(err.Error()), 0o644)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// child draws a line of text and, while dir/cmd says "on", the glow under
// [glowX0, glowX1).
func child(dir string) error {
	set, err := Load(os.Getenv(Env))
	if err != nil {
		return err
	}
	vx, err := vaxis.New(vaxis.Options{KittyOnly: true, DisableKittyKeyboard: true})
	if err != nil {
		return err
	}
	defer vx.Close()
	k := katnip.NewSelfKitty(vx.ControlWriter())
	if err := k.ShaderEvent(Event); err != nil {
		return err
	}
	painter := NewPainter(vx)
	glow, ok := set.New("glow")
	bars, ok2 := set.New("bars")
	if !ok || !ok2 {
		return fmt.Errorf("no glow or bars in the set")
	}
	bars.SetColor("tint", 1, 0, 0, 1)
	bars.SetBulk("levels", barsBytes)
	for {
		cmd, _ := os.ReadFile(filepath.Join(dir, "cmd"))
		if strings.TrimSpace(string(cmd)) == "quit" {
			return nil
		}
		win := vx.Window()
		win.Clear()
		win.Print(vaxis.Segment{Text: strings.Repeat("pawbar effects ", 20)})
		var fx []Entry
		switch strings.TrimSpace(string(cmd)) {
		case "on":
			fx = append(fx, Entry{X0: glowX0, X1: glowX1, State: Hover, Params: glow})
		case "bars":
			fx = append(fx, Entry{X0: 0, X1: 800, Params: bars})
		}
		painter.Draw(fx)
		vx.Render()
		time.Sleep(50 * time.Millisecond)
	}
}

type kharness struct {
	t   *testing.T
	dir string
	env []string
}

func (h *kharness) start(name string, args ...string) {
	cmd := exec.Command(name, args...)
	cmd.Env = h.env
	log, _ := os.Create(filepath.Join(h.dir, filepath.Base(name)+".log"))
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		cmd.Wait()
		log.Close()
	})
}

func (h *kharness) shot(name string) image.Image {
	h.t.Helper()
	path := filepath.Join(h.dir, name+".png")
	cmd := exec.Command("grim", "-g", "0,0 1920x42", path)
	cmd.Env = h.env
	if out, err := cmd.CombinedOutput(); err != nil {
		h.t.Fatalf("grim: %v: %s", err, out)
	}
	f, err := os.Open(path)
	if err != nil {
		h.t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		h.t.Fatal(err)
	}
	if d := os.Getenv("PAWBAR_FX_SHOTS"); d != "" {
		b, _ := os.ReadFile(path)
		os.WriteFile(filepath.Join(d, name+".png"), b, 0o644)
	}
	return img
}

func (h *kharness) childLog() string {
	b, _ := os.ReadFile(filepath.Join(h.dir, "child.log"))
	return string(b)
}

func (h *kharness) send(cmd string) {
	os.WriteFile(filepath.Join(h.dir, "cmd"), []byte(cmd), 0o644)
	time.Sleep(400 * time.Millisecond)
	if b, err := os.ReadFile(filepath.Join(h.dir, "child.err")); err == nil {
		h.t.Fatalf("child: %s\n%s", b, h.childLog())
	}
}

func luma(img image.Image, x, y int) int {
	r, g, b, _ := img.At(x, y).RGBA()
	return int(r>>8+g>>8+b>>8) / 3
}

func TestGlowInKitty(t *testing.T) {
	if os.Getenv("PAWBAR_INTEGRATION") == "" {
		t.Skip("set PAWBAR_INTEGRATION=1 to run against a real kitty")
	}
	for _, bin := range []string{"sway", "grim"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("no %s", bin)
		}
	}
	needTools(t)
	// wayland sockets live under 108 bytes, t.TempDir is too deep
	rt, err := os.MkdirTemp("", "pfx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(rt) })
	h := &kharness{t: t, dir: t.TempDir()}
	h.env = []string{
		"HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH"),
		"XDG_RUNTIME_DIR=" + rt, "WLR_BACKENDS=headless", "WLR_LIBINPUT_NO_DEVICES=1", "WLR_RENDERER=gles2",
		"XDG_CACHE_HOME=" + filepath.Join(h.dir, "cache"), "KITTY_CONFIG_DIRECTORY=" + filepath.Join(h.dir, "conf"),
	}
	conf := filepath.Join(h.dir, "sway.conf")
	os.WriteFile(conf, []byte("output HEADLESS-1 resolution 1920x1080\ndefault_border none\ndefault_floating_border none\n"+
		"for_window [app_id=\""+appID+"\"] floating enable, resize set 1920 42, move position 0 0\n"), 0o644)
	h.start("sway", "-c", conf)
	for i := 0; ; i++ {
		if _, err := os.Stat(filepath.Join(rt, "wayland-1")); err == nil {
			break
		}
		if i > 100 {
			t.Fatal("sway did not start")
		}
		time.Sleep(50 * time.Millisecond)
	}
	h.env = append(h.env, "WAYLAND_DISPLAY=wayland-1")

	o := Options{Dir: filepath.Join(h.dir, "fx"), Cache: filepath.Join(h.dir, "fxcache")}
	res, err := Install(o, append(Builtins(), Effect{Name: "bars", File: "bars.slang", Source: []byte(barsSrc)}))
	if err != nil || len(res.Problems) > 0 {
		t.Fatalf("install: %v %v", err, res.Problems)
	}
	self, _ := os.Executable()
	h.send("off")
	env := h.env
	h.env = append(append([]string{}, env...), childEnv+"="+h.dir, Env+"="+o.Dir)
	h.start("kitty", "--config", "NONE", "--class", appID, "-o", res.Override, "-o", "allow_remote_control=yes",
		"-o", "linux_display_server=wayland", "-o", "confirm_os_window_close=0", self, "-test.run=^$")
	h.env = env
	// kitty compiles the pipeline on start
	time.Sleep(4 * time.Second)

	off := h.shot("off")
	h.send("on")
	on := h.shot("on")
	h.send("off")
	back := h.shot("back")
	h.send("bars")
	bars := h.shot("bars")

	const bottom = 40 // the last row of the 42 px window
	inside, outside := (glowX0+glowX1)/2, 1500
	if d := luma(on, inside, bottom) - luma(off, inside, bottom); d < 60 {
		t.Errorf("glow line not lit: %d -> %d", luma(off, inside, bottom), luma(on, inside, bottom))
	}
	if luma(on, outside, bottom) != luma(off, outside, bottom) {
		t.Error("glow drawn outside its module")
	}
	// fades along the edges, so the first pixel is darker than the middle
	if luma(on, glowX0+1, bottom) >= luma(on, inside, bottom) {
		t.Error("no feather at the edge")
	}
	if luma(back, inside, bottom) != luma(off, inside, bottom) {
		t.Error("glow stayed after it went off")
	}
	// bulk bytes reach the shader at the offsets Go wrote them
	red := func(img image.Image, x int) bool {
		r, g, b, _ := img.At(x, 20).RGBA()
		return r>>8 > 200 && g>>8 < 40 && b>>8 < 40
	}
	for i := range 8 {
		x := i*100 + 50
		set := i < len(barsBytes) && barsBytes[i] > 127
		if red(bars, x) != set {
			t.Errorf("bars at %d: red %v, want %v", x, red(bars, x), set)
		}
		if !set && luma(bars, x, 20) != luma(off, x, 20) {
			t.Errorf("bars changed %d with no byte for it", x)
		}
	}
	// the strip on row 0 is painted over
	for x := 0; x < 10; x++ {
		if r, g, b, _ := off.At(x, 0).RGBA(); r>>8 == 'K' && g>>8 == 'N' && b>>8 == 'P' {
			t.Fatal("strip visible")
		}
	}
	h.send("quit")
}
