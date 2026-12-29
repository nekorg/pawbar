package effects

import (
	"time"

	"github.com/nekorg/katnip/shader"
)

const (
	resendFirst = time.Second
	resendMax   = 10 * time.Second
)

// resend shows the pages again every now and then. kitty never says what it
// drew, and a page it missed (screen off, slow start) is gone for good.
type resend struct {
	at   time.Time
	gap  time.Duration
	left int
}

// before goes ahead of Store.Encode. shown says an effect reads pages this
// frame, changed that their bytes are new.
func (r *resend) before(st *shader.Store, now time.Time, shown, changed bool) {
	if !shown {
		*r = resend{}
		st.SetBackground(false)
		return
	}
	if changed || r.gap == 0 {
		r.gap = resendFirst
		if at := now.Add(r.gap); r.at.IsZero() || at.Before(r.at) {
			r.at = at
		}
	}
	if r.left == 0 && !now.Before(r.at) {
		r.left = st.Pages()
		r.gap = min(2*r.gap, resendMax)
		r.at = now.Add(r.gap)
	}
	// off and on makes the next one due now. Resend would put all of them
	// in front of new data
	st.SetBackground(false)
	st.SetBackground(r.left > 0)
}

// after goes behind Store.Encode, and reports whether pages are left to show.
func (r *resend) after(st *shader.Store, now time.Time) bool {
	if r.left == 0 {
		return false
	}
	// a repeat went out when the store wants the next one much later
	if next, ok := st.Next(now); ok && next.Sub(now) > shader.BackgroundEvery/2 {
		r.left--
	}
	if r.left == 0 {
		st.SetBackground(false)
	}
	return r.left > 0
}
