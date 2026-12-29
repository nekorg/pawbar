//go:build dev

package cmd

import (
	"fmt"
	"image"
	"os"
	"strconv"
	"strings"

	"github.com/nekorg/pawbar/internal/preview"
	"github.com/nekorg/pawbar/internal/yamlx"
)

type previewCmd struct {
	Out        string  `help:"output PNG path" default:"pawbar-preview.png" placeholder:"PATH"`
	Fixture    string  `help:"fixture YAML path or 'default'" default:"default" placeholder:"PATH"`
	Resolution string  `help:"virtual output resolution WxH" default:"1920x1080"`
	Scale      float64 `help:"virtual output scale factor" default:"1"`
	Wallpaper  string  `help:"background hex (#rrggbb) or image path" default:"#1a1f2b"`
	Hover      string  `help:"simulate hover on module or module:region" placeholder:"TARGET"`
	Press      string  `help:"simulate press on module or module:region" placeholder:"TARGET"`
	Click      string  `help:"simulate click (press+release) on module or module:region" placeholder:"TARGET"`
	Wait       int     `help:"milliseconds to wait after hover/press/click before capture" placeholder:"MS"`
	Height     int     `help:"crop height in logical pixels (0 = auto bar height + margin)"`
	Full       bool    `help:"capture the full virtual output instead of cropping to the bar"`
	Software   bool    `help:"force software GL (llvmpipe)"`
	Batch      string  `help:"YAML manifest of shots to capture in one headless sway session" placeholder:"PATH"`
	Sheet      string  `help:"optional vertical contact sheet PNG for --batch" placeholder:"PATH"`
}

func (c *previewCmd) Run() error { return exit(c.run()) }

func (c *previewCmd) run() int {
	w, h, err := parseRes(c.Resolution)
	if err != nil {
		fmt.Fprintf(os.Stderr, "preview: %v\n", err)
		return 2
	}

	sess, err := preview.StartSession(preview.SessionOptions{
		Width:     w,
		Height:    h,
		Scale:     c.Scale,
		Wallpaper: c.Wallpaper,
		Software:  c.Software,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "preview: %v\n", err)
		return 1
	}
	defer sess.Close()

	if c.Batch != "" {
		return runBatchPreview(sess, c.Batch, c.Sheet)
	}

	if _, err := sess.Capture(preview.ShotSpec{
		Config:     configPath(),
		Fixture:    c.Fixture,
		Out:        c.Out,
		Width:      w,
		Height:     h,
		Scale:      c.Scale,
		Wallpaper:  c.Wallpaper,
		Hover:      c.Hover,
		Press:      c.Press,
		Click:      c.Click,
		WaitMs:     c.Wait,
		CropHeight: c.Height,
		Full:       c.Full,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "preview: %v\n", err)
		return 1
	}
	fmt.Println(c.Out)
	return 0
}

func runBatchPreview(sess *preview.Session, path, sheetOverride string) int {
	raw, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "preview batch: %v\n", err)
		return 1
	}
	var bf preview.BatchFile
	if err := yamlx.Unmarshal(raw, &bf); err != nil {
		fmt.Fprintf(os.Stderr, "preview batch: %v\n", err)
		return 1
	}
	if len(bf.Shots) == 0 {
		fmt.Fprintln(os.Stderr, "preview batch: no shots declared")
		return 1
	}

	var imgs []image.Image
	for i, shot := range bf.Shots {
		img, err := sess.Capture(shot)
		if err != nil {
			label := shot.Name
			if label == "" {
				label = fmt.Sprintf("shot[%d]", i)
			}
			fmt.Fprintf(os.Stderr, "preview batch %s: %v\n", label, err)
			return 1
		}
		imgs = append(imgs, img)
		if shot.Out != "" {
			fmt.Println(shot.Out)
		}
	}

	sheet := sheetOverride
	if sheet == "" {
		sheet = bf.Sheet
	}
	if sheet != "" {
		if err := preview.SavePNG(sheet, preview.ComposeSheet(imgs)); err != nil {
			fmt.Fprintf(os.Stderr, "preview sheet: %v\n", err)
			return 1
		}
		fmt.Println(sheet)
	}
	return 0
}

func parseRes(s string) (int, int, error) {
	ws, hs, ok := strings.Cut(strings.ToLower(strings.TrimSpace(s)), "x")
	if !ok {
		return 0, 0, fmt.Errorf("invalid resolution %q, want WxH", s)
	}
	w, err1 := strconv.Atoi(ws)
	h, err2 := strconv.Atoi(hs)
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
		return 0, 0, fmt.Errorf("invalid resolution %q, want positive WxH", s)
	}
	return w, h, nil
}
