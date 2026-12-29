//go:build linux

package effects

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"go.rockorager.dev/vaxis"
)

// the pipeline in a real kitty, in a headless sway so nothing shows up on
// the desktop. Opt in with PAWBAR_INTEGRATION=1; needs sway, grim, kitty and
// slangc. The test binary runs itself inside kitty as the panel.

const (
	childEnv = "PAWBAR_FX_CHILD"
	// fxEnv carries the pipeline directory to the child
	fxEnv  = "PAWBAR_FX_DIR"
	appID  = "pawbar-fx-test"
	glowX0 = 400
	glowX1 = 800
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

// state effects, for TestStateInKitty
const (
	// red over the module as v eases toward what Go sets
	levelSrc = `#language slang 2026
import pawbar_v1;

struct Params {
    float unused;
};

struct State {
    [Target(1000)] float v;
};

float4 draw(float4 color, Ctx c, Params p, State s) {
    return float4(s.v, 0.0, 0.0, 1.0);
}
`
	// green, a quarter more for every kick: Set applies once, update keeps n
	counterSrc = `#language slang 2026
import pawbar_v1;

struct Params {
    float unused;
};

[Settle(200)]
struct State {
    [Set] float kick;
    float n;
};

State update(State s, Ctx c, Params p) {
    s.n = saturate(s.n + s.kick * 0.25);
    s.kick = 0.0;
    return s;
}

float4 draw(float4 color, Ctx c, Params p, State s) {
    return float4(0.0, s.n, 0.0, 1.0);
}
`
	// the bar as it was, which for a still bar is the bar
	trailSrc = `#language slang 2026
import pawbar_v1;

[History(50)]
struct Params {
    float unused;
};

float4 draw(float4 color, Ctx c, Params p) {
    return float4(c.history(c.px).rgb, 1.0);
}
`
	// oversized bulk (> 6 KB) spills into katnip's paged store
	pagedBulkSrc = `#language slang 2026
import pawbar_v1;

struct Params {
    [Max(8192)] Bulk data;
};

float4 draw(float4 color, Ctx c, Params p) {
    uint i = 6000u + uint(max(0.0, c.px.x - c.rect.x) / 100.0) * 100u;
    return c.byte_at(p.data, i) > 127u ? float4(0.0, 0.0, 1.0, 1.0) : color;
}
`
	// per-pixel state seeded by PRESS and held in STORE_IMAGE across frames
	pxTestSrc = `#language slang 2026
import pawbar_v1;

[Pixels]
[Settle(2000)]
struct Params {
    float unused;
};

float4 pixels(float4 prev, Ctx c, Params p) {
    if ((c.state & PRESS) != 0u)
        return float4(0.0, 1.0, 0.0, 1.0);
    return float4(prev.rgb * exp2(-c.dt * 0.5), prev.a);
}

float4 draw(float4 color, Ctx c, Params p) {
    float4 st = c.pixels(c.px);
    return float4(st.rgb, 1.0);
}
`
	// c.bg over the module
	bgSrc = `#language slang 2026
import pawbar_v1;

struct Params {
    float unused;
};

float4 draw(float4 color, Ctx c, Params p) {
    return float4(c.bg.rgb, 1.0);
}
`
	solidSrc = `#language slang 2026
import pawbar_v1;

struct Params {
    float unused;
};

float4 draw(float4 color, Ctx c, Params p) {
    return float4(0.0, 1.0, 0.0, 1.0);
}
`
	// what the bar does for bar.bg, with a color kitty's config doesn't have
	barBgSeq = "\x1b]11;#1a4b26\x1b\\" +
		"\x1bP@kitty-cmd" + `{"cmd":"set-background-opacity","version":[0,42,2],"no_response":true,"payload":{"opacity":0}}` + "\x1b\\"
)

func TestMain(m *testing.M) {
	if dir := os.Getenv(childEnv); dir != "" {
		if f, err := os.Create(filepath.Join(dir, "child.log")); err == nil {
			_ = syscall.Dup3(int(f.Fd()), 2, 0)
		}
		if err := child(dir); err != nil {
			_ = os.WriteFile(filepath.Join(dir, "child.err"), []byte(err.Error()), 0o644)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// child draws a line of text and, while dir/cmd says "on", the glow under
// [glowX0, glowX1).
func child(dir string) error {
	set, err := Load(os.Getenv(fxEnv))
	if err != nil {
		return err
	}
	vx, err := vaxis.New(vaxis.Options{KittyOnly: true, DisableKittyKeyboard: true})
	if err != nil {
		return err
	}
	defer vx.Close()
	// in-band remote control: the child is the panel's own program
	ev := `{"cmd":"action","version":[0,42,2],"no_response":true,"payload":{"action":"shader_event ` + Event + `"}}`
	if _, err := io.WriteString(vx.ControlWriter(), "\x1bP@kitty-cmd"+ev+"\x1b\\"); err != nil {
		return err
	}
	painter := NewPainter(vx, set)
	glow, _ := set.New("glow")
	bars, _ := set.New("bars")
	level, _ := set.New("level")
	counter, _ := set.New("counter")
	trail, _ := set.New("trail")
	bigbulk, _ := set.New("bigbulk")
	pxtest, _ := set.New("pxtest")
	pill, _ := set.New("pill")
	if pill.decl != nil {
		_ = pill.SetColor("fill", 0.18, 0.44, 0.29, 1)
	}
	bg, _ := set.New("bg")
	fade, _ := set.New("fade")
	solid, _ := set.New("solid")
	if bars.decl != nil {
		_ = bars.SetColor("tint", 1, 0, 0, 1)
		_ = bars.SetBulk("levels", barsBytes)
	}
	if bigbulk.decl != nil {
		big := make([]byte, 7000)
		big[6000] = 255
		big[6200] = 255
		_ = bigbulk.SetBulk("data", big)
	}
	last, again := "", false
	for {
		b, _ := os.ReadFile(filepath.Join(dir, "cmd"))
		cmd := strings.TrimSpace(string(b))
		if cmd == "quit" {
			return nil
		}
		// a command's set happens once, when it shows up
		fresh := cmd != last
		last = cmd
		// draws like the bar does, only when there is a reason to
		if due := painter.Due(); strings.HasPrefix(cmd, "pages:") && !fresh && !again && (due.IsZero() || time.Now().Before(due)) {
			time.Sleep(5 * time.Millisecond)
			continue
		}
		win := vx.Window()
		win.Clear()
		win.Print(vaxis.Segment{Text: strings.Repeat("pawbar effects ", 20)})
		var fx []Entry
		name, arg, _ := strings.Cut(cmd, ":")
		switch name {
		case "on":
			fx = append(fx, Entry{X0: glowX0, X1: glowX1, State: Hover, Params: glow})
		case "bars":
			fx = append(fx, Entry{X0: 0, X1: 800, Params: bars})
		case "level":
			if fresh {
				v, _ := strconv.ParseFloat(arg, 64)
				_ = level.SetState("v", v)
			}
			fx = append(fx, Entry{X0: 0, X1: 800, Params: level.Snapshot()})
		case "count":
			if fresh && arg != "0" {
				_ = counter.SetState("kick", 1)
			}
			fx = append(fx, Entry{X0: 0, X1: 800, Params: counter.Snapshot()})
		case "trail":
			fx = append(fx, Entry{X0: 800, X1: 1600, Params: trail})
		case "pages":
			if fresh {
				// every page changes, kitty still draws the first and the last one
				big := bytes.Repeat([]byte{arg[0]}, 7000)
				big[6000+100*int(arg[0]-'0')] = 255
				_ = bigbulk.SetBulk("data", big)
			}
			fx = append(fx, Entry{X0: 0, X1: 400, Params: bigbulk})
		case "bigbulk":
			fx = append(fx, Entry{X0: 0, X1: 400, Params: bigbulk})
		case "bg":
			if fresh {
				_, _ = io.WriteString(vx.ControlWriter(), barBgSeq)
				painter.SetBackdrop(true, 1)
			}
			fx = append(fx, Entry{X0: 0, X1: 400, Params: pill})
			fx = append(fx, Entry{X0: 800, X1: 1200, Params: bg})
		case "pill":
			if fresh {
				_, _ = io.WriteString(vx.ControlWriter(), barBgSeq)
				painter.SetBackdrop(true, 1)
			}
			fx = append(fx, Entry{X0: 0, X1: 400, Params: pill})
			if arg == "fade" {
				fx = append(fx, Entry{X0: 0, X1: 400, Params: fade})
			}
		case "whole":
			fx = append(fx, Entry{X1: WholePanel, Params: solid})
		case "px":
			var st uint8
			if arg == "press" {
				st = Hover | Press
			}
			fx = append(fx, Entry{X0: 0, X1: 600, State: st, Params: pxtest})
			fx = append(fx, Entry{X0: 1000, X1: 1600, Params: trail})
		}
		again = painter.Draw(fx)
		vx.Render()
		time.Sleep(20 * time.Millisecond)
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
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		_ = cmd.Wait()
		_ = log.Close()
	})
}

func (h *kharness) shot(name string) image.Image {
	h.t.Helper()
	path := filepath.Join(h.dir, name+".png")
	cmd := exec.Command("grim", "-g", "0,0 1920x64", path)
	cmd.Env = h.env
	if out, err := cmd.CombinedOutput(); err != nil {
		h.t.Fatalf("grim: %v: %s", err, out)
	}
	f, err := os.Open(path)
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	img, err := png.Decode(f)
	if err != nil {
		h.t.Fatal(err)
	}
	if d := os.Getenv("PAWBAR_FX_SHOTS"); d != "" {
		b, _ := os.ReadFile(path)
		_ = os.WriteFile(filepath.Join(d, name+".png"), b, 0o644)
	}
	return img
}

func (h *kharness) childLog() string {
	b, _ := os.ReadFile(filepath.Join(h.dir, "child.log"))
	return string(b)
}

func (h *kharness) send(cmd string) {
	_ = os.WriteFile(filepath.Join(h.dir, "cmd"), []byte(cmd), 0o644)
	time.Sleep(400 * time.Millisecond)
	if b, err := os.ReadFile(filepath.Join(h.dir, "child.err")); err == nil {
		h.t.Fatalf("child: %s\n%s", b, h.childLog())
	}
}

func luma(img image.Image, x, y int) int {
	r, g, b, _ := img.At(x, y).RGBA()
	return int(r>>8+g>>8+b>>8) / 3
}

// startPanel runs the test binary as a panel in kitty, in a headless sway,
// with the effects of list. PAWBAR_FX_KITTY picks the kitty, PAWBAR_FX_GPU
// its gpu_driver.
func startPanel(t *testing.T, list []Effect, persist bool, kittyArgs ...string) *kharness {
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
	t.Cleanup(func() { _ = os.RemoveAll(rt) })
	h := &kharness{t: t, dir: t.TempDir()}
	h.env = []string{
		"HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH"),
		"XDG_RUNTIME_DIR=" + rt, "WLR_BACKENDS=headless", "WLR_LIBINPUT_NO_DEVICES=1", "WLR_RENDERER=gles2",
		"XDG_CACHE_HOME=" + filepath.Join(h.dir, "cache"), "KITTY_CONFIG_DIRECTORY=" + filepath.Join(h.dir, "conf"),
	}
	conf := filepath.Join(h.dir, "sway.conf")
	_ = os.WriteFile(conf, []byte("output HEADLESS-1 resolution 1920x1080\ndefault_border none\ndefault_floating_border none\n"+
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

	kitty := "kitty"
	if k := os.Getenv("PAWBAR_FX_KITTY"); k != "" {
		kitty = k
	}
	o := Options{Dir: filepath.Join(h.dir, "fx"), Cache: filepath.Join(h.dir, "fxcache"), Kitty: kitty, Persist: persist}
	res, err := Install(o, list)
	if err != nil || len(res.Problems) > 0 {
		t.Fatalf("install: %v %v", err, res.Problems)
	}
	self, _ := os.Executable()
	h.send("off")
	env := h.env
	h.env = append(append([]string{}, env...), childEnv+"="+h.dir, fxEnv+"="+o.Dir)
	args := []string{"--config", "NONE", "--class", appID, "-o", res.Override, "-o", "allow_remote_control=yes",
		"-o", "dynamic_background_opacity=yes",
		"-o", "linux_display_server=wayland", "-o", "confirm_os_window_close=0"}
	if g := os.Getenv("PAWBAR_FX_GPU"); g != "" {
		args = append(args, "-o", "gpu_driver="+g)
	}
	h.start(kitty, append(append(args, kittyArgs...), self, "-test.run=^$")...)
	h.env = env
	// wait until kitty finishes compiling shaders and paints its first frame
	deadline := time.Now().Add(15 * time.Second)
	for {
		img := h.shot("boot")
		lit := false
		for x := 0; x < 400 && !lit; x += 5 {
			if luma(img, x, 20) > 20 {
				lit = true
			}
		}
		if lit {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("kitty panel did not paint in time\n%s", h.childLog())
		}
		time.Sleep(250 * time.Millisecond)
	}
	time.Sleep(250 * time.Millisecond)
	return h
}

func TestGlowInKitty(t *testing.T) {
	h := startPanel(t, append(Builtins(), Effect{Name: "bars", File: "bars.slang", Source: []byte(barsSrc)}), false)
	off := h.shot("off")
	h.send("on")
	on := h.shot("on")
	h.send("off")
	back := h.shot("back")
	h.send("bars")
	bars := h.shot("bars")

	inside, outside := (glowX0+glowX1)/2, 1500
	// kitty rounds the window height up to whole cells
	bottom := 0
	for y := range on.Bounds().Dy() {
		if luma(on, inside, y)-luma(off, inside, y) > luma(on, inside, bottom)-luma(off, inside, bottom) {
			bottom = y
		}
	}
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

func pixel(img image.Image, x, y int) (r, g, b int) {
	R, G, B, _ := img.At(x, y).RGBA()
	return int(R >> 8), int(G >> 8), int(B >> 8)
}

func TestBarBgInKitty(t *testing.T) {
	h := startPanel(t, append(Builtins(), Effect{Name: "bg", File: "bg.slang", Source: []byte(bgSrc)}), false)
	h.send("bg")
	img := h.shot("bar-bg")
	near := func(a, b int) bool { return a-b <= 2 && b-a <= 2 }
	for where, x := range map[string]int{"empty bar": 1500, "c.bg": 1000} {
		if r, g, b := pixel(img, x, 38); !near(r, 0x1a) || !near(g, 0x4b) || !near(b, 0x26) {
			t.Errorf("%s is #%02x%02x%02x, want #1a4b26", where, r, g, b)
		}
	}
	h.send("quit")
}

func TestFadeOverPillInKitty(t *testing.T) {
	list := slices.DeleteFunc(Builtins(), func(e Effect) bool { return e.Name != "pill" && e.Name != "fade" })
	h := startPanel(t, list, true)
	h.send("pill")
	plain := h.shot("pill")
	h.send("pill:fade")
	time.Sleep(time.Second)
	faded := h.shot("pill-fade")
	worst := 0
	for x := range 400 {
		for y := range 42 {
			d := luma(plain, x, y) - luma(faded, x, y)
			worst = max(worst, d, -d)
		}
	}
	if worst > 6 {
		t.Errorf("fade changes a still module on a pill by %d", worst)
	}
	h.send("quit")
}

func TestWholePanelInKitty(t *testing.T) {
	h := startPanel(t, []Effect{{Name: "solid", File: "solid.slang", Source: []byte(solidSrc)}}, false, "-o", "font_size=11")
	h.send("whole")
	img := h.shot("whole")
	// 1919 is past the last cell
	for _, x := range []int{0, 960, 1919} {
		if r, g, b := pixel(img, x, 20); r != 0 || g != 0xff || b != 0 {
			t.Errorf("column %d is #%02x%02x%02x", x, r, g, b)
		}
	}
	h.send("quit")
}

func TestStateInKitty(t *testing.T) {
	h := startPanel(t, []Effect{
		{Name: "level", File: "level.slang", Source: []byte(levelSrc)},
		{Name: "counter", File: "counter.slang", Source: []byte(counterSrc)},
		{Name: "trail", File: "trail.slang", Source: []byte(trailSrc)},
	}, true)
	red := func(img image.Image) int { r, _, _ := pixel(img, 50, 20); return r }
	green := func(img image.Image) int { _, g, _ := pixel(img, 50, 20); return g }

	// a fresh slot takes the target at once
	h.send("level:0")
	if r := red(h.shot("level0")); r != 0 {
		t.Errorf("fresh level at %d red, want 0", r)
	}
	// then eases: 1 s half life, partway after 400 ms, near after 3 s more
	h.send("level:1")
	early := red(h.shot("level-early"))
	time.Sleep(3 * time.Second)
	late := red(h.shot("level-late"))
	t.Logf("level red: early %d late %d", early, late)
	if early <= 0 || early >= late || late < 200 {
		t.Errorf("level did not ease: early %d, late %d", early, late)
	}

	// a Set field applies once, update keeps what it made of it
	h.send("count:0")
	zero := green(h.shot("count0"))
	h.send("count:1")
	one := green(h.shot("count1"))
	time.Sleep(500 * time.Millisecond)
	still := green(h.shot("count1-still"))
	h.send("count:2")
	two := green(h.shot("count2"))
	t.Logf("counter green: %d %d %d %d", zero, one, still, two)
	if zero != 0 || one <= zero || still != one || two <= one {
		t.Errorf("counter: 0 kicks %d, 1 kick %d then %d, 2 kicks %d", zero, one, still, two)
	}

	// history of a still bar is the bar
	h.send("off")
	off := h.shot("off")
	h.send("trail")
	trail := h.shot("trail")
	sum := func(img image.Image) (n int) {
		for x := 800; x < 1600; x++ {
			for y := 2; y < 40; y++ {
				n += luma(img, x, y)
			}
		}
		return n
	}
	t.Logf("trail luma %d, bar %d", sum(trail), sum(off))
	if a, b := sum(trail), sum(off); b == 0 || a < b/2 || a > b*2 {
		t.Errorf("history luma %d, bar %d", a, b)
	}
	h.send("quit")
}

// kitty without persist: Go eases Target fields and sends the value, update
// effects are out, history is transparent
func TestStateWithoutPersistInKitty(t *testing.T) {
	h := startPanel(t, []Effect{
		{Name: "level", File: "level.slang", Source: []byte(levelSrc)},
		{Name: "counter", File: "counter.slang", Source: []byte(counterSrc)},
		{Name: "trail", File: "trail.slang", Source: []byte(trailSrc)},
	}, false)
	red := func(img image.Image) int { r, _, _ := pixel(img, 50, 20); return r }
	h.send("level:0")
	h.send("level:1")
	early := red(h.shot("np-level-early"))
	time.Sleep(3 * time.Second)
	late := red(h.shot("np-level-late"))
	t.Logf("level red: early %d late %d", early, late)
	if early <= 0 || early >= late || late < 200 {
		t.Errorf("level did not ease: early %d, late %d", early, late)
	}
	h.send("trail")
	trail := h.shot("np-trail")
	for x := 800; x < 1600; x += 7 {
		if luma(trail, x, 20) != 0 {
			t.Fatalf("history without persist at %d: %d", x, luma(trail, x, 20))
		}
	}
	h.send("quit")
}

func TestPagesAndPixelsInKitty(t *testing.T) {
	h := startPanel(t, []Effect{
		{Name: "bigbulk", File: "bigbulk.slang", Source: []byte(pagedBulkSrc)},
		{Name: "pxtest", File: "pxtest.slang", Source: []byte(pxTestSrc)},
		{Name: "trail", File: "trail.slang", Source: []byte(trailSrc)},
	}, true)

	// paged bulk streams across multiple frames until ready
	h.send("bigbulk")
	var bulkImg image.Image
	isBlue := func(img image.Image, x int) bool {
		r, g, b := pixel(img, x, 20)
		return b > 200 && r < 40 && g < 40
	}
	deadline := time.Now().Add(6 * time.Second)
	for {
		bulkImg = h.shot("bigbulk")
		if isBlue(bulkImg, 50) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("paged bulk never arrived: px50=(%d,%d,%d)", func() int { r, _, _ := pixel(bulkImg, 50, 20); return r }(), func() int { _, g, _ := pixel(bulkImg, 50, 20); return g }(), func() int { _, _, b := pixel(bulkImg, 50, 20); return b }())
		}
		time.Sleep(250 * time.Millisecond)
	}
	for i, want := range []bool{true, false, true, false} {
		x := i*100 + 50
		if got := isBlue(bulkImg, x); got != want {
			t.Errorf("paged bulk at x=%d: blue=%v, want %v", x, got, want)
		}
	}

	// [Pixels] + PRESS bit: press seeds green, release keeps and slowly decays it
	green := func(img image.Image, x int) int { _, g, _ := pixel(img, x, 20); return g }
	h.send("px:press")
	pressed := h.shot("px-press")
	gPress := green(pressed, 300)
	if gPress < 200 {
		t.Fatalf("px press green = %d, want > 200", gPress)
	}
	h.send("px:release")
	released := h.shot("px-release")
	gRel := green(released, 300)
	t.Logf("pixels green: press=%d release=%d", gPress, gRel)
	if gRel < 100 || gRel >= gPress {
		t.Errorf("pixels did not persist and decay: press=%d release=%d", gPress, gRel)
	}

	// history outside [Pixels]'s rect still mirrors the bar text
	sum := func(img image.Image) (n int) {
		for x := 1000; x < 1600; x++ {
			for y := 2; y < 40; y++ {
				n += luma(img, x, y)
			}
		}
		return n
	}
	if s := sum(released); s == 0 {
		t.Errorf("history outside [Pixels] rect was blank")
	}
	h.send("quit")
}

// pages kitty never drew get there anyway, at a slow start and after the
// screen was off
func TestPagesAreSentAgainInKitty(t *testing.T) {
	h := startPanel(t, []Effect{{Name: "bigbulk", File: "bigbulk.slang", Source: []byte(pagedBulkSrc)}}, true)
	wait := func(what string, column int, limit time.Duration) {
		t.Helper()
		start := time.Now()
		for {
			r, g, b := pixel(h.shot("pages"), column*100+50, 20)
			if b > 200 && r < 40 && g < 40 {
				t.Logf("%s: %.1fs", what, time.Since(start).Seconds())
				return
			}
			if time.Since(start) > limit {
				t.Fatalf("%s: the data never arrived", what)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	power := func(state string) {
		t.Helper()
		var rt string
		for _, e := range h.env {
			if v, ok := strings.CutPrefix(e, "XDG_RUNTIME_DIR="); ok {
				rt = v
			}
		}
		socks, _ := filepath.Glob(filepath.Join(rt, "sway-ipc.*"))
		if len(socks) == 0 {
			t.Fatal("no sway socket")
		}
		if out, err := exec.Command("swaymsg", "-s", socks[0], "output HEADLESS-1 power "+state).CombinedOutput(); err != nil {
			t.Fatalf("swaymsg: %v: %s", err, out)
		}
	}
	h.send("pages:0")
	wait("start", 0, 6*time.Second)
	power("off")
	time.Sleep(500 * time.Millisecond)
	h.send("pages:2")
	time.Sleep(4 * time.Second)
	power("on")
	time.Sleep(300 * time.Millisecond)
	wait("screen on", 2, 15*time.Second)
	h.send("quit")
}
