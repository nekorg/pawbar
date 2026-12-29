package clock

import (
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/module"
)

func TestTipInterval(t *testing.T) {
	tip := func(f string) *module.TooltipSpec { return &module.TooltipSpec{Format: module.MustFormat(f)} }
	for _, c := range []struct {
		name    string
		tip     *module.TooltipSpec
		hovered bool
		want    time.Duration
	}{
		{"seconds", tip("{time:%H:%M:%S}"), true, time.Second},
		{"minutes", tip("{time:%H:%M}"), true, time.Minute},
		{"no codes", tip("{time}"), true, time.Minute},
		{"not hovered", tip("{time:%S}"), false, tipIdle},
		{"no tooltip", nil, true, tipIdle},
		{"removed", &module.TooltipSpec{Clear: true}, true, tipIdle},
	} {
		if got := tipInterval(c.tip, c.hovered); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
