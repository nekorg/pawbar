package module

import (
	"testing"

	"github.com/nekorg/pawbar/internal/yamlx"
	"go.rockorager.dev/vaxis"
)

func TestTextSizeYAMLAndString(t *testing.T) {
	var ts TextSize
	if err := yamlx.Unmarshal([]byte(`"3/4"`), &ts); err != nil {
		t.Fatalf("unmarshal fraction: %v", err)
	}
	num, den := ts.Go().Fractional()
	if num != 3 || den != 4 {
		t.Fatalf("got fraction %d/%d, want 3/4", num, den)
	}

	var ts2 TextSize
	if err := yamlx.Unmarshal([]byte(`"2x"`), &ts2); err != nil {
		t.Fatalf("unmarshal 2x: %v", err)
	}
	if ts2.Go().Scale() != 2 {
		t.Fatalf("got scale %d, want 2", ts2.Go().Scale())
	}

	var ts3 TextSize
	if err := yamlx.Unmarshal([]byte("scale: 2\nwidth: 1\nfraction: \"2/3\"\nvalign: center\nhalign: right\n"), &ts3); err != nil {
		t.Fatalf("unmarshal map: %v", err)
	}
	if ts3.Go().Scale() != 2 || ts3.Go().Width() != 1 {
		t.Fatalf("got scale=%d width=%d, want 2,1", ts3.Go().Scale(), ts3.Go().Width())
	}
	n, d := ts3.Go().Fractional()
	if n != 2 || d != 3 {
		t.Fatalf("got fraction %d/%d, want 2/3", n, d)
	}
	va, ha := ts3.Go().Alignment()
	if va != vaxis.VAlignCentre || ha != vaxis.HAlignRight {
		t.Fatalf("got align (%v,%v), want (center,right)", va, ha)
	}
}

func TestVAlignAndFontSpecYAML(t *testing.T) {
	var cfg struct {
		VAlign VAlign   `yaml:"valign"`
		Font   FontSpec `yaml:"font"`
	}
	raw := "valign: scale\nfont:\n  family: Inter\n  size: 11.5\n  weight: 600\n  proportional: true\n"
	if err := yamlx.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if cfg.VAlign != VAlignScale {
		t.Fatalf("valign = %v, want VAlignScale", cfg.VAlign)
	}
	if !cfg.Font.Active() || cfg.Font.Family != "Inter" || cfg.Font.Size != 11.5 || cfg.Font.Weight != 600 || !cfg.Font.Proportional {
		t.Fatalf("unexpected font spec: %+v", cfg.Font)
	}

	var bare FontSpec
	if err := yamlx.Unmarshal([]byte(`"JetBrains Mono"`), &bare); err != nil {
		t.Fatalf("unmarshal bare font: %v", err)
	}
	if bare.Family != "JetBrains Mono" || bare.Proportional {
		t.Fatalf("unexpected bare font spec: %+v", bare)
	}
}

func TestInlineStyleDeltaTextSize(t *testing.T) {
	d, err := ParseStyleDelta("bold size:3/4 valign:center halign:center")
	if err != nil {
		t.Fatalf("ParseStyleDelta: %v", err)
	}
	if !d.HasTextSize {
		t.Fatal("expected HasTextSize")
	}
	n, den := d.TextSize.Fractional()
	if n != 3 || den != 4 {
		t.Fatalf("fraction = %d/%d, want 3/4", n, den)
	}
	va, ha := d.TextSize.Alignment()
	if va != vaxis.VAlignCentre || ha != vaxis.HAlignCentre {
		t.Fatalf("align = (%v,%v), want (center,center)", va, ha)
	}

	d2, err := ParseStyleDelta("scale:2")
	if err != nil {
		t.Fatalf("ParseStyleDelta scale: %v", err)
	}
	if !d2.HasTextSize || d2.TextSize.Scale() != 2 {
		t.Fatalf("scale = %d (has=%v), want 2", d2.TextSize.Scale(), d2.HasTextSize)
	}

	// writer applies inline TextSize to emitted segments
	f := MustFormat("hi [size:3/4]sub[/]")
	w := NewWriterCore(func(states []string, _ string, _ P) Resolved {
		return Resolved{Formatter: f}
	})
	w.Text(P{})
	segs := w.Segments()
	if len(segs) != 2 {
		t.Fatalf("got %d segments, want 2", len(segs))
	}
	if segs[0].TextSize != 0 {
		t.Fatalf("seg 0 should have zero TextSize, got %v", segs[0].TextSize)
	}
	sn, sd := segs[1].TextSize.Fractional()
	if sn != 3 || sd != 4 {
		t.Fatalf("seg 1 fraction = %d/%d, want 3/4", sn, sd)
	}
}
