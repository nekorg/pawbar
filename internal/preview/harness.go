package preview

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/nekorg/pawbar/internal/handshake"
)

type SessionOptions struct {
	Width     int
	Height    int
	Scale     float64
	Wallpaper string // #rrggbb or image path
	Software  bool
	BinPath   string
	CacheDir  string
}

type ShotSpec struct {
	Name       string  `yaml:"name"`
	Config     string  `yaml:"config"`
	Fixture    string  `yaml:"fixture"`
	Out        string  `yaml:"out"`
	Width      int     `yaml:"width"`
	Height     int     `yaml:"height"`
	Scale      float64 `yaml:"scale"`
	Wallpaper  string  `yaml:"wallpaper"`
	Hover      string  `yaml:"hover"` // module or module:region
	Press      string  `yaml:"press"` // module or module:region
	Click      string  `yaml:"click"` // module or module:region (press + release, e.g. opens menu)
	WaitMs     int     `yaml:"wait_ms"`
	CropHeight int     `yaml:"crop_height"`
	Full       bool    `yaml:"full"`
}

type BatchFile struct {
	Sheet string     `yaml:"sheet"`
	Shots []ShotSpec `yaml:"shots"`
}

type Session struct {
	rtDir    string
	workDir  string
	swaySock string
	env      []string
	swayCmd  *exec.Cmd
	swayLog  *os.File
	binPath  string
	curW     int
	curH     int
	curScale float64
	curBG    string
}

func StartSession(opts SessionOptions) (*Session, error) {
	for _, bin := range []string{"sway", "grim", "kitty"} {
		if _, err := exec.LookPath(bin); err != nil {
			return nil, fmt.Errorf("missing required binary %q", bin)
		}
	}
	if opts.Width <= 0 {
		opts.Width = 1920
	}
	if opts.Height <= 0 {
		opts.Height = 1080
	}
	if opts.Scale <= 0 {
		opts.Scale = 1
	}
	if opts.Wallpaper == "" {
		opts.Wallpaper = "#1a1f2b"
	}
	if opts.BinPath == "" {
		self, err := os.Executable()
		if err != nil {
			return nil, err
		}
		opts.BinPath = self
	}

	// wayland socket path must stay under 108 bytes
	rtDir, err := os.MkdirTemp("", "pbp")
	if err != nil {
		return nil, err
	}
	workDir, err := os.MkdirTemp("", "pawbar-preview-")
	if err != nil {
		_ = os.RemoveAll(rtDir)
		return nil, err
	}

	cacheDir := opts.CacheDir
	if cacheDir == "" {
		if c := os.Getenv("XDG_CACHE_HOME"); c != "" {
			cacheDir = c
		} else {
			cacheDir = filepath.Join(os.Getenv("HOME"), ".cache")
		}
	}

	s := &Session{
		rtDir:    rtDir,
		workDir:  workDir,
		binPath:  opts.BinPath,
		curW:     opts.Width,
		curH:     opts.Height,
		curScale: opts.Scale,
		curBG:    opts.Wallpaper,
	}

	env := []string{
		"HOME=" + os.Getenv("HOME"),
		"PATH=" + os.Getenv("PATH"),
		"XDG_RUNTIME_DIR=" + rtDir,
		"XDG_CACHE_HOME=" + cacheDir,
		"WLR_BACKENDS=headless",
		"WLR_LIBINPUT_NO_DEVICES=1",
		"WLR_RENDERER=gles2",
		// prevents intel xe ccs dmabuf stride rejection on headless wlroots
		"INTEL_DEBUG=noccs",
	}
	if opts.Software || !hasRenderNode() {
		env = append(env, "LIBGL_ALWAYS_SOFTWARE=1")
	}

	confPath := filepath.Join(workDir, "sway.conf")
	conf := fmt.Sprintf("output HEADLESS-1 resolution %dx%d scale %s\n%s\ndefault_border none\ndefault_floating_border none\n",
		opts.Width, opts.Height, formatScale(opts.Scale), bgDirective(opts.Wallpaper))
	if err := os.WriteFile(confPath, []byte(conf), 0o644); err != nil {
		s.Close()
		return nil, err
	}

	logFile, err := os.Create(filepath.Join(workDir, "sway.log"))
	if err != nil {
		s.Close()
		return nil, err
	}
	s.swayLog = logFile

	cmd := exec.Command("sway", "-c", confPath)
	cmd.Env = env
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		s.Close()
		return nil, fmt.Errorf("start sway: %w", err)
	}
	s.swayCmd = cmd

	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(rtDir, "wayland-1")); err == nil {
			if matches, _ := filepath.Glob(filepath.Join(rtDir, "sway-ipc.*.sock")); len(matches) > 0 {
				s.swaySock = matches[0]
				break
			}
		}
		if time.Now().After(deadline) {
			logBytes, _ := os.ReadFile(filepath.Join(workDir, "sway.log"))
			s.Close()
			return nil, fmt.Errorf("headless sway did not come up:\n%s", string(logBytes))
		}
		time.Sleep(50 * time.Millisecond)
	}

	s.env = append(env,
		"WAYLAND_DISPLAY=wayland-1",
		"SWAYSOCK="+s.swaySock,
	)
	return s, nil
}

func (s *Session) Close() {
	if s == nil {
		return
	}
	if s.swayCmd != nil && s.swayCmd.Process != nil {
		_ = syscall.Kill(-s.swayCmd.Process.Pid, syscall.SIGTERM)
		done := make(chan struct{})
		go func() {
			_ = s.swayCmd.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = syscall.Kill(-s.swayCmd.Process.Pid, syscall.SIGKILL)
			<-done
		}
	}
	if s.swayLog != nil {
		_ = s.swayLog.Close()
	}
	if s.workDir != "" {
		_ = os.RemoveAll(s.workDir)
	}
	if s.rtDir != "" {
		_ = os.RemoveAll(s.rtDir)
	}
}

func (s *Session) configureOutput(w, h int, scale float64, bg string) error {
	if w <= 0 {
		w = s.curW
	}
	if h <= 0 {
		h = s.curH
	}
	if scale <= 0 {
		scale = s.curScale
	}
	if bg == "" {
		bg = s.curBG
	}
	if w == s.curW && h == s.curH && scale == s.curScale && bg == s.curBG {
		return nil
	}
	if _, err := exec.LookPath("swaymsg"); err != nil {
		return fmt.Errorf("swaymsg required to change output mid-session")
	}
	msg := fmt.Sprintf("output HEADLESS-1 resolution %dx%d scale %s; %s",
		w, h, formatScale(scale), bgDirective(bg))
	cmd := exec.Command("swaymsg", "-s", s.swaySock, msg)
	cmd.Env = s.env
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("swaymsg: %v: %s", err, out)
	}
	s.curW, s.curH, s.curScale, s.curBG = w, h, scale, bg
	time.Sleep(100 * time.Millisecond)
	return nil
}

func (s *Session) Capture(spec ShotSpec) (image.Image, error) {
	if spec.Config == "" {
		return nil, fmt.Errorf("shot requires config path")
	}
	cfgAbs, err := filepath.Abs(spec.Config)
	if err != nil {
		return nil, err
	}
	fixtureVal := "default"
	if spec.Fixture != "" && spec.Fixture != "default" {
		if abs, err := filepath.Abs(spec.Fixture); err == nil {
			fixtureVal = abs
		} else {
			fixtureVal = spec.Fixture
		}
	}

	if err := s.configureOutput(spec.Width, spec.Height, spec.Scale, spec.Wallpaper); err != nil {
		return nil, err
	}

	ctlSock := filepath.Join(s.rtDir, fmt.Sprintf("ctl-%d.sock", time.Now().UnixNano()))
	_ = os.Remove(ctlSock)
	defer func() { _ = os.Remove(ctlSock) }()

	logPath := filepath.Join(s.workDir, fmt.Sprintf("pawbar-%d.log", time.Now().UnixNano()))
	logFile, err := os.Create(logPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = logFile.Close() }()

	args := []string{"--config", cfgAbs, "--output", "HEADLESS-1", "--exit-without-monitors"}
	cmd := exec.Command(s.binPath, args...)
	cmd.Env = append(append([]string{}, s.env...),
		handshake.Handshake{
			SessionKey: fmt.Sprintf("preview-%d", time.Now().UnixNano()),
			Fixture:    fixtureVal,
			Control:    ctlSock,
		}.Environ(),
	)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start pawbar: %w", err)
	}
	stopBar := func() {
		if cmd.Process == nil {
			return
		}
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		done := make(chan struct{})
		go func() {
			_ = cmd.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			<-done
		}
	}
	defer stopBar()

	cli, err := DialControl(ctlSock, 20*time.Second)
	if err != nil {
		logBytes, _ := os.ReadFile(logPath)
		return nil, fmt.Errorf("%w\npawbar log:\n%s", err, string(logBytes))
	}
	defer cli.Close()

	info, err := cli.Do(ControlReq{Op: "ready"})
	if err != nil {
		return nil, err
	}

	// let async textrun/icon encodes and first gpu shader frame settle
	time.Sleep(350 * time.Millisecond)

	if spec.Hover != "" {
		mod, reg := splitTarget(spec.Hover)
		if _, err := cli.Do(ControlReq{Op: "hover", Module: mod, Region: reg}); err != nil {
			return nil, err
		}
	}
	if spec.Press != "" {
		mod, reg := splitTarget(spec.Press)
		if _, err := cli.Do(ControlReq{Op: "press", Module: mod, Region: reg}); err != nil {
			return nil, err
		}
	}
	if spec.Click != "" {
		mod, reg := splitTarget(spec.Click)
		if _, err := cli.Do(ControlReq{Op: "click", Module: mod, Region: reg}); err != nil {
			return nil, err
		}
	}
	waitMs := spec.WaitMs
	if waitMs == 0 && spec.Click != "" {
		waitMs = 600
	} else if waitMs == 0 && (spec.Hover != "" || spec.Press != "") {
		waitMs = 150
	}
	if waitMs > 0 {
		if _, err := cli.Do(ControlReq{Op: "wait", Ms: waitMs}); err != nil {
			return nil, err
		}
	}

	if updated, err := cli.Do(ControlReq{Op: "info"}); err == nil && updated.Height > 0 {
		info = updated
	}

	shotPath := filepath.Join(s.workDir, fmt.Sprintf("shot-%d.png", time.Now().UnixNano()))
	defer func() { _ = os.Remove(shotPath) }()

	grimArgs := []string{}
	if !spec.Full {
		logW := int(float64(s.curW)/s.curScale + 0.5)
		cropH := spec.CropHeight
		if cropH <= 0 {
			barLogH := int(float64(info.Height)/s.curScale + 0.5)
			if barLogH < 20 {
				barLogH = 36
			}
			margin := info.MarginTop
			if info.Edge == "bottom" {
				margin = info.MarginBottom
			}
			// small strip of wallpaper alongside bar so edges & transparency show
			cropH = barLogH + margin + 16
		}
		maxLogH := int(float64(s.curH)/s.curScale + 0.5)
		if cropH > maxLogH {
			cropH = maxLogH
		}
		cropY := 0
		if info.Edge == "bottom" {
			cropY = max(maxLogH-cropH, 0)
		}
		grimArgs = append(grimArgs, "-g", fmt.Sprintf("0,%d %dx%d", cropY, logW, cropH))
	}
	grimArgs = append(grimArgs, shotPath)

	grim := exec.Command("grim", grimArgs...)
	grim.Env = s.env
	if out, err := grim.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("grim: %v: %s", err, out)
	}

	_, _ = cli.Do(ControlReq{Op: "quit"})

	raw, err := os.ReadFile(shotPath)
	if err != nil {
		return nil, err
	}
	if spec.Out != "" {
		if err := os.MkdirAll(filepath.Dir(spec.Out), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(spec.Out, raw, 0o644); err != nil {
			return nil, err
		}
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	return img, nil
}

// stacks captured shots vertically into a single comparison sheet.
func ComposeSheet(imgs []image.Image) *image.RGBA {
	if len(imgs) == 0 {
		return nil
	}
	const gap = 8
	maxW, totalH := 0, gap
	for _, img := range imgs {
		b := img.Bounds()
		if b.Dx() > maxW {
			maxW = b.Dx()
		}
		totalH += b.Dy() + gap
	}
	dst := image.NewRGBA(image.Rect(0, 0, maxW, totalH))
	bg := image.NewUniform(color.RGBA{R: 0x0d, G: 0x10, B: 0x17, A: 0xff})
	draw.Draw(dst, dst.Bounds(), bg, image.Point{}, draw.Src)

	y := gap
	for _, img := range imgs {
		b := img.Bounds()
		r := image.Rect(0, y, b.Dx(), y+b.Dy())
		draw.Draw(dst, r, img, b.Min, draw.Src)
		y += b.Dy() + gap
	}
	return dst
}

func SavePNG(path string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return png.Encode(f, img)
}

func splitTarget(s string) (mod, region string) {
	if m, r, ok := strings.Cut(s, ":"); ok {
		return m, r
	}
	return s, ""
}

func formatScale(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func bgDirective(bg string) string {
	if strings.HasPrefix(bg, "#") {
		return fmt.Sprintf("output HEADLESS-1 bg %s solid_color", bg)
	}
	return fmt.Sprintf("output HEADLESS-1 bg %q fill", bg)
}

func hasRenderNode() bool {
	matches, _ := filepath.Glob("/dev/dri/renderD*")
	return len(matches) > 0
}
