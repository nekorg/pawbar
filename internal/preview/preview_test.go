package preview

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefaultFixtureAndOverride(t *testing.T) {
	f, err := LoadFixture("default")
	if err != nil {
		t.Fatalf("LoadFixture default: %v", err)
	}
	if _, ok := f.Modules["clock"].Data["time"].(time.Time); !ok {
		t.Fatalf("clock.time is not time.Time: %T", f.Modules["clock"].Data["time"])
	}
	if len(f.Modules["ws"].Segments) != 5 {
		t.Fatalf("ws segments = %d, want 5", len(f.Modules["ws"].Segments))
	}

	dir := t.TempDir()
	overPath := filepath.Join(dir, "fixture.yaml")
	yamlData := `modules:
  clock:
    data:
      time: "2026-01-02 09:05:00"
  battery:
    states: [charging]
    data:
      icon: "󰂄"
      percent: 99
`
	if err := os.WriteFile(overPath, []byte(yamlData), 0o644); err != nil {
		t.Fatal(err)
	}
	f2, err := LoadFixture(overPath)
	if err != nil {
		t.Fatalf("LoadFixture override: %v", err)
	}
	tm, ok := f2.Modules["clock"].Data["time"].(time.Time)
	if !ok || tm.Hour() != 9 || tm.Minute() != 5 {
		t.Fatalf("overridden clock.time = %#v", f2.Modules["clock"].Data["time"])
	}
	if f2.Modules["battery"].Data["percent"] != 99 {
		t.Fatalf("overridden percent = %v", f2.Modules["battery"].Data["percent"])
	}
	if _, ok := f2.Modules["volume"]; !ok {
		t.Fatal("default volume fixture was lost on override")
	}
}

func TestControlRoundTrip(t *testing.T) {
	dir, err := os.MkdirTemp("", "pbctl")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	sock := filepath.Join(dir, "ctl.sock")

	srv, err := ListenControl(sock)
	if err != nil {
		t.Fatalf("ListenControl: %v", err)
	}
	defer srv.Close()

	go func() {
		call := <-srv.Calls()
		call.Reply <- ControlResp{OK: true, Width: 1920, Height: 28, Cols: 160, Rows: 1}
	}()

	cli, err := DialControl(sock, 2*time.Second)
	if err != nil {
		t.Fatalf("DialControl: %v", err)
	}
	defer cli.Close()

	resp, err := cli.Do(ControlReq{Op: "info"})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if resp.Width != 1920 || resp.Height != 28 {
		t.Fatalf("resp = %+v", resp)
	}
}

func TestComposeSheet(t *testing.T) {
	a := image.NewRGBA(image.Rect(0, 0, 100, 20))
	b := image.NewRGBA(image.Rect(0, 0, 140, 30))
	a.SetRGBA(5, 5, color.RGBA{R: 255, A: 255})
	b.SetRGBA(5, 5, color.RGBA{G: 255, A: 255})

	sheet := ComposeSheet([]image.Image{a, b})
	if sheet.Bounds().Dx() != 140 || sheet.Bounds().Dy() != 20+30+24 {
		t.Fatalf("sheet bounds = %v", sheet.Bounds())
	}
	if sheet.RGBAAt(5, 8+5).R != 255 {
		t.Fatal("first image pixel missing")
	}
	if sheet.RGBAAt(5, 8+20+8+5).G != 255 {
		t.Fatal("second image pixel missing")
	}
}
