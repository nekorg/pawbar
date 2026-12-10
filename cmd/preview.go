package cmd

import (
	"flag"
	"fmt"
	"image"
	"os"
	"strconv"
	"strings"

	"github.com/nekorg/pawbar/internal/preview"
	"gopkg.in/yaml.v3"
)

func runPreviewCmd(args []string) int {
	fs := flag.NewFlagSet("preview", flag.ContinueOnError)
	cfg := fs.String("config", configPath(), "config file path")
	out := fs.String("out", "pawbar-preview.png", "output PNG path")
	fixture := fs.String("fixture", "default", "fixture YAML path or 'default'")
	res := fs.String("resolution", "1920x1080", "virtual output resolution WxH")
	scale := fs.Float64("scale", 1, "virtual output scale factor")
	wallpaper := fs.String("wallpaper", "#1a1f2b", "background hex (#rrggbb) or image path")
	hover := fs.String("hover", "", "simulate hover on module or module:region")
	press := fs.String("press", "", "simulate press on module or module:region")
	click := fs.String("click", "", "simulate click (press+release) on module or module:region")
	waitMs := fs.Int("wait", 0, "milliseconds to wait after hover/press/click before capture")
	cropH := fs.Int("height", 0, "crop height in logical pixels (0 = auto bar height + margin)")
	full := fs.Bool("full", false, "capture full virtual output instead of cropping to bar")
	software := fs.Bool("software", false, "force software GL (llvmpipe)")
	batchPath := fs.String("batch", "", "YAML manifest of shots to capture in one headless sway session")
	sheetOut := fs.String("sheet", "", "optional vertical contact sheet PNG for --batch")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	w, h, err := parseRes(*res)
	if err != nil {
		fmt.Fprintf(os.Stderr, "preview: %v\n", err)
		return 2
	}

	sess, err := preview.StartSession(preview.SessionOptions{
		Width:     w,
		Height:    h,
		Scale:     *scale,
		Wallpaper: *wallpaper,
		Software:  *software,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "preview: %v\n", err)
		return 1
	}
	defer sess.Close()

	if *batchPath != "" {
		return runBatchPreview(sess, *batchPath, *sheetOut)
	}

	if _, err := sess.Capture(preview.ShotSpec{
		Config:     *cfg,
		Fixture:    *fixture,
		Out:        *out,
		Width:      w,
		Height:     h,
		Scale:      *scale,
		Wallpaper:  *wallpaper,
		Hover:      *hover,
		Press:      *press,
		Click:      *click,
		WaitMs:     *waitMs,
		CropHeight: *cropH,
		Full:       *full,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "preview: %v\n", err)
		return 1
	}
	fmt.Println(*out)
	return 0
}

func runBatchPreview(sess *preview.Session, path, sheetOverride string) int {
	raw, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "preview batch: %v\n", err)
		return 1
	}
	var bf preview.BatchFile
	if err := yaml.Unmarshal(raw, &bf); err != nil {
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
