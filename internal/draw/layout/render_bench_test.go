package layout

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/draw/text"
	"github.com/nekorg/pawbar/internal/module"
	"go.rockorager.dev/vaxis"
)

func BenchmarkDesktop(b *testing.B) {
	ready := make(chan struct{})
	sh := text.New(text.Options{
		KittyCmd: os.Getenv("PAWBAR_BENCH_KITTY"), Family: os.Getenv("PAWBAR_BENCH_FONT"), FontSize: 12,
		Notify: func() { close(ready) },
	})
	sh.SetCellSize(16, 40)
	sh.Ready()
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		b.Fatal("fontset unavailable")
	}
	for _, mode := range []config.RasterMode{config.RasterOff, config.RasterComplex, config.RasterLayout, config.RasterFull} {
		b.Run(string(mode), func(b *testing.B) {
			for _, name := range []string{"Static", "Alternating", "Changing", "Hindi", "Narrow", "CellAligned"} {
				b.Run(name, func(b *testing.B) { benchDesktop(b, sh, mode, name) })
			}
		})
	}
}

func benchDesktop(b *testing.B, sh *text.Shaper, mode config.RasterMode, name string) {
	width := 180
	if name == "Narrow" {
		width = 80
	}
	win := vaxis.NewOffscreenWindowPixels(width, 1, 16, 40)
	lay := benchBar(width)
	lay.shaper, lay.term, lay.raster = sh, win.Vx, mode
	lay.SetScale(func() float64 { return 2 })
	aligned := name == "CellAligned"
	if !aligned {
		lay.sideJoin = config.Join{Gap: module.Length{Value: 3, Px: true}}
	}
	prefix := "pawbar | Neovim | internal/tui/renderer.go +"
	if name == "Hindi" {
		prefix = "नमस्ते दुनिया हिन्दी क्षितिज "
	}
	count := 1024
	switch name {
	case "Static":
		count = 1
	case "Alternating":
		count = 2
	}
	labels := make([][][]module.Segment, count)
	for i := range labels {
		parts := segs("󰖟 ", prefix+fmt.Sprintf("%04d", i))
		if !aligned {
			parts[0].PadLeftPx = 3
			parts[1].PadRightPx = 4
		}
		labels[i] = [][]module.Segment{parts}
	}
	lay.SetSnapshot(0, 1, labels[0])
	lay.Render(win)
	i := 0
	for b.Loop() {
		if count > 1 {
			i = (i + 1) % count
			lay.SetSnapshot(0, 1, labels[i])
		}
		win.Vx.BeginGraphicsFrame()
		lay.Render(win)
	}
}
