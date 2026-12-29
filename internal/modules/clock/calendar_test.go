package clock

import "testing"

func TestMix(t *testing.T) {
	for _, c := range []struct {
		a, b uint32
		k    float64
		want uint32
	}{
		{0x000000, 0xffffff, 0.35, 0x595959},
		{0x102030, 0x102030, 0.5, 0x102030},
		{0xff0000, 0x0000ff, 1, 0x0000ff},
	} {
		if got := mix(c.a, c.b, c.k); got != c.want {
			t.Errorf("mix(%06x, %06x, %v) = %06x, want %06x", c.a, c.b, c.k, got, c.want)
		}
	}
}
