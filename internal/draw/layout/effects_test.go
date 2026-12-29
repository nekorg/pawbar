package layout

import (
	"image"
	"testing"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/module"
	"go.rockorager.dev/vaxis"
)

func TestSpanAndHoverGlowRespectRegions(t *testing.T) {
	lay := New(nil, nil, 20, config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"right", "left", "middle"}}}, config.Join{})
	lay.SetSlotCounts(2, 0, 0)

	off := &module.EffectSpec{Off: true}
	half := &module.EffectSpec{Params: map[string]module.EffectVal{"amount": {Nums: []float64{0.5}}}}

	// slot 0: multi-unit module like tray (icon "0", gap "", icon "1")
	lay.SetSnapshot(0, 0, [][]module.Segment{{
		{Content: module.Text{S: "AA"}, Region: "0", HoverGlow: half},
		{Content: module.Text{S: " "}},
		{Content: module.Text{S: "BB"}, Region: "1", HoverGlow: off},
	}})
	// slot 1: single-unit module with two segments and no regions
	lay.SetSnapshot(0, 1, [][]module.Segment{{
		{Content: module.Text{S: "X"}},
		{Content: module.Text{S: "YY"}},
	}})
	lay.layout()

	// region "0" spans only cols 0..2 and carries half glow
	c0, c1, ok := lay.Span(Hit{Side: 0, Index: 0, Region: "0"})
	if !ok || c0 != 0 || c1 != 2 {
		t.Fatalf("region 0 span = [%d,%d) ok=%v, want [0,2)", c0, c1, ok)
	}
	if g := lay.HoverGlow(Hit{Side: 0, Index: 0, Region: "0"}); g == nil || g.Params["amount"].Nums[0] != 0.5 {
		t.Fatalf("region 0 glow = %+v", g)
	}

	// gap inside a regioned module is not an interactive unit
	if _, _, ok := lay.Span(Hit{Side: 0, Index: 0, Region: ""}); ok {
		t.Fatal("gap in regioned module should not return a span")
	}

	// region "1" spans cols 3..5 and has glow off
	c0, c1, ok = lay.Span(Hit{Side: 0, Index: 0, Region: "1"})
	if !ok || c0 != 3 || c1 != 5 {
		t.Fatalf("region 1 span = [%d,%d) ok=%v, want [3,5)", c0, c1, ok)
	}
	if g := lay.HoverGlow(Hit{Side: 0, Index: 0, Region: "1"}); g == nil || !g.Off {
		t.Fatalf("region 1 glow = %+v, want off", g)
	}

	// single-unit module spans all its segments (cols 5..8)
	c0, c1, ok = lay.Span(Hit{Side: 0, Index: 1})
	if !ok || c0 != 5 || c1 != 8 {
		t.Fatalf("single-unit span = [%d,%d) ok=%v, want [5,8)", c0, c1, ok)
	}

	for hit, want := range map[Hit]image.Rectangle{
		{Index: 0, Region: "1"}: image.Rect(30, 0, 50, 20),
		{Index: 0}:              image.Rect(0, 0, 50, 20), // the gap, so the module
		{Index: 1}:              image.Rect(50, 0, 80, 20),
		{Index: 7}:              {},
	} {
		if b := lay.BoxPx(hit, 10, 20); b != want {
			t.Errorf("box of %+v = %v, want %v", hit, b, want)
		}
	}
}

func TestShrunkEllipsisKeepsSingleEffectRun(t *testing.T) {
	lay := New(nil, nil, 14, config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"right", "left", "middle"}, Ellipsis: config.Toggle[config.Ellipsis]{On: true, Val: config.Ellipsis{Text: "…"}}, ShrinkMin: 3}}, config.Join{})
	lay.SetSlotCounts(1, 0, 0)

	// two elastic/rigid segments with the same hover glow; the first shrinks
	// and gets an ellipsis, which must inherit hit/glow/fx instead of splitting
	glow := &module.EffectSpec{Params: map[string]module.EffectVal{"amount": {Nums: []float64{0.8}}}}
	lay.SetSnapshot(0, 0, [][]module.Segment{{
		{Content: module.Text{S: "long song title", Shrink: 1}, HoverGlow: glow, Effects: []module.Applied{{}}},
		{Content: module.Text{S: " - artist"}, HoverGlow: glow, Effects: []module.Applied{{}}},
	}})
	lay.layout()

	runs := lay.EffectRuns()
	if len(runs) != 1 {
		t.Fatalf("expected 1 continuous effect run across ellipsis, got %d: %+v", len(runs), runs)
	}
	if runs[0].C0 != 0 || runs[0].C1 != 14 {
		t.Fatalf("run span = [%d,%d), want [0,14)", runs[0].C0, runs[0].C1)
	}
}

func TestWholeModuleEffectAndGlow(t *testing.T) {
	glow, off := &module.EffectSpec{}, &module.EffectSpec{Off: true}
	w := module.NewWriterCore(func(_ []string, region string, _ module.P) module.Resolved {
		if region == "b" {
			return module.Resolved{Glow: off}
		}
		return module.Resolved{}
	})
	w.SetFrame(module.Resolved{Glow: glow}, []module.Applied{{}})
	w.SetGap([]module.Segment{{Content: testGap("|")}})
	w.Raw("aa", module.Region("a"))
	w.Raw("bb", module.Region("b"))
	lay := vpadLayout(1, w.Segments()...)
	if runs := lay.EffectRuns(); len(runs) != 1 || runs[0].C0 != 0 || runs[0].C1 != 5 || runs[0].Hit.Region != "" {
		t.Fatalf("whole effect = %+v", runs)
	}
	for _, tc := range []struct {
		region string
		glow   *module.EffectSpec
		x0     int
	}{{"a", glow, 0}, {"", glow, 0}, {"b", off, 30}} {
		h := Hit{Region: tc.region}
		if x0, x1, ok := lay.GlowSpanPx(h, 10); !ok || x0 != tc.x0 || x1 != 50 || lay.HoverGlow(h) != tc.glow {
			t.Errorf("glow %q = [%d,%d), %v, %+v", tc.region, x0, x1, ok, lay.HoverGlow(h))
		}
	}
}

func TestDimInk(t *testing.T) {
	lay := New(nil, nil, 20, config.BarSettings{}, config.Join{})
	st := vaxis.Style{Foreground: vaxis.RGBColor(1, 2, 3)}
	if got := lay.fgOf(st).A; got != 255 {
		t.Errorf("normal ink has alpha %d", got)
	}
	st.Attribute = vaxis.AttrDim
	if got := lay.iconPalette(st, false).Foreground.A; got != dimAlpha {
		t.Errorf("dim icon has alpha %d, want %d", got, dimAlpha)
	}
}
