package module

import "testing"

func TestTooltipData(t *testing.T) {
	r := Resolved{Formatter: MustFormat("{n}"), Tooltip: &TooltipSpec{Format: MustFormat("{n}")}}
	w := NewWriterCore(func([]string, string, P) Resolved { return r })
	w.Text(P{"n": 1}, TooltipData(P{"n": 2}))
	seg := w.ops[0].levels[0][0]
	if got := seg.Content.(Text).S; got != "1" {
		t.Errorf("text is %q, want 1", got)
	}
	if got := seg.Tooltip.Lines[0][0].Text; got != "2" {
		t.Errorf("tooltip is %q, want 2", got)
	}
}
