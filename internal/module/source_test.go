package module

import (
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nekorg/pawbar/internal/menus/menu"
)

func TestChanSourceDeliversAndStops(t *testing.T) {
	ch := make(chan int, 4)
	src := Chan(ch)

	got := make(chan any, 4)
	conn, err := src.open(func(v int) { got <- v })
	if err != nil {
		t.Fatal(err)
	}
	ch <- 7
	select {
	case v := <-got:
		if v.(int) != 7 {
			t.Errorf("got %v", v)
		}
	case <-time.After(time.Second):
		t.Fatal("no delivery")
	}

	conn.Stop()
	conn.Stop() // double-stop must not panic
	ch <- 8
	select {
	case v := <-got:
		t.Errorf("delivery after stop: %v", v)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestTickerEmits(t *testing.T) {
	tk := NewTicker(10 * time.Millisecond)
	got := make(chan time.Time, 8)
	conn, err := tk.Source().open(func(v time.Time) { got <- v })
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Stop()

	for range 2 {
		select {
		case <-got:
		case <-time.After(time.Second):
			t.Fatal("tick did not fire")
		}
	}
}

func TestTickerSingleSubscription(t *testing.T) {
	tk := NewTicker(time.Hour)
	conn, err := tk.Source().open(func(time.Time) {})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Stop()
	if _, err := tk.Source().open(func(time.Time) {}); err == nil {
		t.Fatal("second subscription should fail")
	}
}

func TestTickerSetReschedules(t *testing.T) {
	tk := NewTicker(time.Hour)
	got := make(chan time.Time, 8)
	conn, err := tk.Source().open(func(v time.Time) { got <- v })
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Stop()

	select {
	case <-got:
		t.Fatal("hour ticker should not fire immediately")
	case <-time.After(30 * time.Millisecond):
	}

	tk.Set(10 * time.Millisecond)
	select {
	case <-got:
	case <-time.After(time.Second):
		t.Fatal("Set did not reschedule the pending tick")
	}
}

func TestAlignedTickerBoundary(t *testing.T) {
	interval := 250 * time.Millisecond
	tk := NewAlignedTicker(interval)
	got := make(chan time.Time, 8)
	conn, err := tk.Source().open(func(v time.Time) { got <- v })
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Stop()

	select {
	case ts := <-got:
		off := ts.Sub(ts.Truncate(interval))
		if off > 100*time.Millisecond {
			t.Errorf("tick %v off boundary by %v", ts, off)
		}
	case <-time.After(time.Second):
		t.Fatal("aligned tick did not fire")
	}
}

func TestOnSubscriptionPlumbing(t *testing.T) {
	host := &fakeHost{}
	ctx := NewCtxCore(host, nil)

	ch := make(chan string, 1)
	var delivered []string
	sub := On(ctx, Chan(ch), func(s string) { delivered = append(delivered, s) })

	if len(host.subs) != 1 || host.subs[0] != sub {
		t.Fatal("On must hand the subscription to the host")
	}

	emitted := make(chan any, 1)
	if err := sub.Open(func(v any) { emitted <- v }); err != nil {
		t.Fatal(err)
	}
	ch <- "hi"
	select {
	case v := <-emitted:
		sub.Deliver(v)
	case <-time.After(time.Second):
		t.Fatal("no emit")
	}
	if len(delivered) != 1 || delivered[0] != "hi" {
		t.Errorf("delivered %v", delivered)
	}
	sub.Close()
	sub.Close() // idempotent
}

type fakeHost struct {
	subs   []*Subscription
	states []string
}

func (h *fakeHost) Name() string                      { return "fake" }
func (h *fakeHost) Logf(string, ...any)               {}
func (h *fakeHost) SetState(string, bool)             {}
func (h *fakeHost) States() []string                  { return h.states }
func (h *fakeHost) Block() Block                      { return Block{} }
func (h *fakeHost) Refresh()                          {}
func (h *fakeHost) Go(fn func())                      { fn() }
func (h *fakeHost) SubscriptionAdded(s *Subscription) { h.subs = append(h.subs, s) }
func (h *fakeHost) Menus() menu.Menus                 { return nil }
func (h *fakeHost) Monitor() Monitor                  { return Monitor{} }
func (h *fakeHost) IconBox(int, string) int           { return 0 }
func (h *fakeHost) CellSize() (float64, float64)      { return 0, 0 }

func TestChanWakeRunsItsHandlerOnResume(t *testing.T) {
	ch := make(chan int, 1)
	var woke atomic.Int32

	conn, err := ChanWake(ch, func() { woke.Add(1) }).Open(func(int) {})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer conn.Stop()

	conn.Wake()
	if got := woke.Load(); got != 1 {
		t.Errorf("wake handler ran %d times, want 1", got)
	}
}

func TestChanWakeToleratesNoHandler(t *testing.T) {
	ch := make(chan int, 1)
	conn, err := Chan(ch).Open(func(int) {})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer conn.Stop()
	conn.Wake() // a plain Chan has no wake handler; must not panic
}

// ticksOf records when a ticker opened after delay goes off.
func ticksOf(t *testing.T, delay, d, span time.Duration) map[time.Duration]bool {
	t.Helper()
	start := time.Now()
	time.Sleep(delay)
	var mu sync.Mutex
	at := map[time.Duration]bool{}
	conn, err := NewTicker(d).Source().Open(func(time.Time) {
		mu.Lock()
		at[time.Since(start)] = true
		mu.Unlock()
	})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(span - delay)
	conn.Stop()
	synctest.Wait()
	return at
}

func TestTickersLineUp(t *testing.T) {
	const s = time.Second
	run := func(delay, d time.Duration) (at map[time.Duration]bool) {
		// every bubble starts at the same time
		synctest.Test(t, func(t *testing.T) { at = ticksOf(t, delay, d, 141*s) })
		return at
	}
	shared := func(a, b map[time.Duration]bool) (n int) {
		for at := range a {
			if b[at] {
				n++
			}
		}
		return n
	}
	five := run(300*time.Millisecond, 5*s)
	ten := run(3700*time.Millisecond, 10*s)
	seven := run(1100*time.Millisecond, 7*s)
	minute := run(2300*time.Millisecond, time.Minute)
	if len(ten) < 13 || shared(ten, five) != len(ten) {
		t.Errorf("%d of %d 10s ticks came with a 5s one, want all", shared(ten, five), len(ten))
	}
	if n := shared(seven, five); n != len(seven)/5 && n != len(seven)/5+1 {
		t.Errorf("%d of %d 7s ticks came with a 5s one, want every fifth", n, len(seven))
	}
	if len(minute) != 2 || shared(minute, ten) != 2 {
		t.Errorf("1m ticks %v, want both with a 10s one", minute)
	}
}

func TestLineUpKeepsTheInterval(t *testing.T) {
	base := time.Date(2026, 12, 25, 13, 7, 0, 0, time.UTC)
	for _, d := range []time.Duration{time.Second, 3 * time.Second, 7 * time.Second, 90 * time.Second, time.Minute, 30 * time.Minute, time.Hour} {
		off := min(d/2, 30*time.Second)
		if d%time.Minute != 0 {
			off = d / 2
		}
		for i := range 100 {
			now := base.Add(time.Duration(i) * 617 * time.Millisecond)
			first := lineUp(now, d)
			if wait := first.Sub(now); wait < d-off || wait > d+off {
				t.Fatalf("%v ticker first goes off after %v", d, wait)
			}
			// a timer can be a little late, or early when the clock is adjusted
			for _, late := range []time.Duration{0, 5 * time.Millisecond, -5 * time.Millisecond} {
				if next := lineUp(first.Add(late), d); next.Sub(first) != d {
					t.Fatalf("%v ticker goes on after %v", d, next.Sub(first))
				}
			}
		}
	}
}

func TestBoundaryIsLocal(t *testing.T) {
	ist := time.FixedZone("IST", 5*3600+1800)
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip(err)
	}
	for _, c := range []struct {
		now  time.Time
		d    time.Duration
		want time.Time
	}{
		{time.Date(2026, 12, 28, 17, 20, 0, 0, ist), 24 * time.Hour, time.Date(2026, 12, 29, 0, 0, 0, 0, ist)},
		{time.Date(2026, 12, 28, 17, 20, 0, 0, ist), time.Hour, time.Date(2026, 12, 28, 18, 0, 0, 0, ist)},
		{time.Date(2026, 12, 28, 17, 20, 7, 5, ist), time.Minute, time.Date(2026, 12, 28, 17, 21, 0, 0, ist)},
		{time.Date(2026, 12, 28, 0, 0, 0, 0, ist), 24 * time.Hour, time.Date(2026, 12, 29, 0, 0, 0, 0, ist)},
		// the day the clocks change has 23 hours
		{time.Date(2026, 3, 29, 1, 0, 0, 0, berlin), 24 * time.Hour, time.Date(2026, 3, 30, 0, 0, 0, 0, berlin)},
	} {
		if got := boundary(c.now, c.d); !got.Equal(c.want) {
			t.Errorf("%v every %v: %v, want %v", c.now, c.d, got, c.want)
		}
	}
}

func TestAlignedTickerTicksOnWake(t *testing.T) {
	got := make(chan time.Time, 1)
	conn, err := NewAlignedTicker(24 * time.Hour).Source().open(func(v time.Time) { got <- v })
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Stop()
	conn.Wake()
	select {
	case <-got:
	case <-time.After(time.Second):
		t.Fatal("no tick after a resume")
	}
}
