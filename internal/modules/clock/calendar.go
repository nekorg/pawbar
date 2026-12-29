package clock

import (
	"fmt"
	"strings"
	"time"

	"github.com/nekorg/pawbar/internal/menus"
	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/menus/wire"
	"go.rockorager.dev/vaxis"
)

func init() {
	menus.Register("calendar", calendarApp)
}

func calendarSpec() menu.Spec {
	return menu.Spec{Name: "calendar", Width: 20, Height: 8}
}

// view is the month on show; every open starts on today's.
type view struct {
	today time.Time
	year  int
	month time.Month
}

func (v *view) step(n int) {
	t := time.Date(v.year, v.month+time.Month(n), 1, 0, 0, 0, 0, time.Local)
	v.year, v.month = t.Year(), t.Month()
}

func calendarApp(s *menus.Session) int {
	now := time.Now()
	v := &view{today: now, year: now.Year(), month: now.Month()}

	var (
		frameTicker *time.Ticker
		frameTick   <-chan time.Time
		todaySince  time.Time
	)
	stopTicker := func() {
		if frameTicker != nil {
			frameTicker.Stop()
			frameTicker, frameTick = nil, nil
		}
	}
	defer stopTicker()

	draw := func() {
		theme := s.Theme()
		padX, padY := max(theme.Pad.Left, 0), max(theme.Pad.Top, 0)
		win := s.Window()
		base := menus.ApplyStyle(vaxis.Style{}, theme.MenuStyle)
		win.Fill(vaxis.Cell{Character: vaxis.Character{Grapheme: " ", Width: 1}, Style: base})
		col, row, ok := printMonthCal(win.New(padX, padY, -1, -1), v, theme, base)

		var g *menus.Glow
		if ok {
			if todaySince.IsZero() {
				todaySince = time.Now()
			}
			if sz := s.Vx().Size(); sz.Cols > 0 && sz.Rows > 0 {
				cw, ch := sz.XPixel/sz.Cols, sz.YPixel/sz.Rows
				x, y := (padX+col)*cw, (padY+row)*ch
				g = &menus.Glow{X0: x, X1: x + 2*cw, Y0: y, Y1: y + ch, Since: time.Since(todaySince)}
			}
		} else {
			todaySince = time.Time{}
		}
		moving := s.DrawThemeEffects(g)
		if moving && frameTicker == nil {
			frameTicker = time.NewTicker(16 * time.Millisecond)
			frameTick = frameTicker.C
		} else if !moving && frameTicker != nil {
			stopTicker()
		}
		s.Render()
	}
	draw()

	for {
		select {
		case <-frameTick:
			draw()
		case ev, ok := <-s.Events():
			if !ok {
				return 0
			}
			switch ev := ev.(type) {
			case vaxis.Key:
				if ev.EventType == vaxis.EventPress {
					switch ev.Keycode {
					case vaxis.KeyLeft, vaxis.KeyUp:
						v.step(-1)
						draw()
					case vaxis.KeyRight, vaxis.KeyDown:
						v.step(1)
						draw()
					}
				}
			case vaxis.Mouse:
				switch ev.Button {
				case vaxis.MouseWheelDown:
					v.step(1)
					draw()
				case vaxis.MouseWheelUp:
					v.step(-1)
					draw()
				}
			case vaxis.Resize, vaxis.Redraw:
				draw()
			}
		}
	}
}

// printMonthCal draws v's month in six full weeks, the neighbouring
// months' days dimmed, and returns the cell today sits in, if it is on show.
func printMonthCal(win vaxis.Window, v *view, theme wire.MenuTheme, base vaxis.Style) (int, int, bool) {
	const width = 20
	title := fmt.Sprintf("%s %d", v.month, v.year)
	win.Println(0, vaxis.Segment{Text: center(title, width), Style: base})
	win.Println(1, vaxis.Segment{Text: "Su Mo Tu We Th Fr Sa", Style: base})

	todayStyle := menus.HoverStyle(theme, base, false)
	dim := menus.DisabledStyle(theme, base)
	sameDay := sameDayStyle(theme, base)
	first := time.Date(v.year, v.month, 1, 0, 0, 0, 0, time.Local)
	d := first.AddDate(0, 0, -int(first.Weekday()))
	ty, tm, td := v.today.Date()
	tc, tr, shown := 0, 0, false
	for week := range 6 {
		var segs []vaxis.Segment
		for weekday := range 7 {
			y, m, day := d.Date()
			style := base
			switch {
			case m != v.month:
				style = dim
			case y == ty && m == tm && day == td:
				style = todayStyle
				tc, tr, shown = weekday*3, 2+week, true
			case day == td:
				style = sameDay
			}
			segs = append(segs, vaxis.Segment{Text: fmt.Sprintf("%2d", day), Style: style})
			if weekday < 6 {
				segs = append(segs, vaxis.Segment{Text: " ", Style: base})
			}
			d = d.AddDate(0, 0, 1)
		}
		win.Println(2+week, segs...)
	}
	return tc, tr, shown
}

// sameDayStyle is today's highlight faded into the panel, with the panel's
// own text, for today's day number in other months. without two colors to
// blend it only dims.
func sameDayStyle(t wire.MenuTheme, base vaxis.Style) vaxis.Style {
	st := menus.HoverStyle(t, base, false)
	if !t.HasBg || !t.Hover.HasBg {
		st.Attribute |= vaxis.AttrDim
		return st
	}
	st.Background = vaxis.HexColor(mix(t.Bg, t.Hover.Bg, 0.35))
	st.Foreground = base.Foreground
	return st
}

// mix is k of the way from 0xRRGGBB a to b.
func mix(a, b uint32, k float64) uint32 {
	var out uint32
	for sh := 0; sh <= 16; sh += 8 {
		ca, cb := float64(a>>sh&0xff), float64(b>>sh&0xff)
		out |= uint32(ca+(cb-ca)*k+0.5) << sh
	}
	return out
}

func center(s string, width int) string {
	if len(s) >= width {
		return s
	}
	left := (width - len(s)) / 2
	return strings.Repeat(" ", left) + s
}
