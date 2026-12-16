package core

import (
	"bytes"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/rs/zerolog"
	"go.rockorager.dev/vaxis"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestVerticalPaddingWarnsOnce(t *testing.T) {
	testRegister()
	for _, c := range []struct {
		rows int
		want string
	}{
		{1, "a one-row bar can't move text"},
		{2, "takes all 2 rows"},
		{3, ""},
	} {
		t.Run(fmt.Sprint(c.rows), func(t *testing.T) {
			src := fmt.Sprintf("bar: {layout: {rows: %d}}\nleft:\n  - coretest: {padding: [1, 0]}\n", c.rows)
			f, issues := config.Load([]byte(src), "test.yaml")
			bar, ci := config.Compile(f)
			if issues = append(issues, ci...); len(issues) > 0 {
				t.Fatalf("config issues: %v", issues.Err())
			}
			var log syncBuf
			e := New(bar, zerolog.New(&log), Env{})
			e.Start()
			t.Cleanup(e.Stop)
			waitUpdate(t, e, 2*time.Second)
			e.Mouse(Left, 0, "r1", vaxis.Mouse{EventType: vaxis.EventMotion}, true)
			waitUpdate(t, e, 2*time.Second)
			got := log.String()
			if c.want == "" {
				if strings.Contains(got, "vertical padding") {
					t.Fatalf("unexpected warning: %s", got)
				}
				return
			}
			if n := strings.Count(got, c.want); n != 1 {
				t.Fatalf("warning %q logged %d times, want once: %s", c.want, n, got)
			}
		})
	}
}

func TestPixelPaddingLeavesOneLine(t *testing.T) {
	testRegister()
	f, issues := config.Load([]byte("bar: {layout: {rows: 2}, text: {rasterize: full}}\nleft:\n  - coretest: {padding: [3px, 0]}\n"), "test.yaml")
	bar, ci := config.Compile(f)
	if issues = append(issues, ci...); len(issues) > 0 {
		t.Fatalf("config: %v", issues.Err())
	}
	var log syncBuf
	e := New(bar, zerolog.New(&log), Env{CellSize: func() (float64, float64) { return 9, 20 }})
	e.Start()
	t.Cleanup(e.Stop)
	waitUpdate(t, e, 2*time.Second)
	if got := log.String(); strings.Contains(got, "vertical padding") {
		t.Fatalf("34px still fits a 20px line: %s", got)
	}
}
