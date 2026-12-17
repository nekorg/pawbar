package cmd

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestBurstDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var l barLoop
		defer l.updateAt.stop()
		if l.deferSnapshot(time.Now()) || l.updateAt.c != nil {
			t.Fatal("first update delayed")
		}
		l.lastUpdate = time.Now()
		for range 5 {
			time.Sleep(time.Millisecond)
			if !l.deferSnapshot(time.Now()) {
				t.Fatal("burst not coalesced")
			}
		}
		time.Sleep(time.Millisecond)
		if l.deferSnapshot(time.Now()) {
			t.Fatal("spaced update delayed")
		}
		select {
		case <-l.updateAt.c:
			if elapsed := time.Since(l.lastUpdate); elapsed != 8*time.Millisecond {
				t.Fatalf("paint due after %s", elapsed)
			}
		case <-time.After(4 * time.Millisecond):
			t.Fatal("updates moved the deadline")
		}
		l.updateAt.stop()
		if l.updateAt.c != nil {
			t.Fatal("idle timer still active")
		}
	})
}
