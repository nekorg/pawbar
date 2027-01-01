package app

import (
	"os"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// leashed sets the environment up like sway does and returns sway's end.
func leashed(t *testing.T) (gone <-chan struct{}, letGo func()) {
	t.Helper()
	ends, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("WAYLAND_SOCKET", strconv.Itoa(ends[1]))
	gone = takeLeash()
	if gone == nil {
		t.Fatal("no leash")
	}
	if v, ok := os.LookupEnv("WAYLAND_SOCKET"); ok {
		t.Errorf("WAYLAND_SOCKET=%s is left for the children", v)
	}
	return gone, func() { _ = syscall.Close(ends[0]) }
}

func TestLeash(t *testing.T) {
	gone, letGo := leashed(t)
	select {
	case <-gone:
		t.Fatal("gone while sway still holds it")
	case <-time.After(50 * time.Millisecond):
	}
	letGo()
	select {
	case <-gone:
	case <-time.After(5 * time.Second):
		t.Fatal("sway let go and nobody noticed")
	}

	for _, v := range []string{"", "x", "-1", "9999"} {
		t.Setenv("WAYLAND_SOCKET", v)
		if takeLeash() != nil {
			t.Errorf("WAYLAND_SOCKET=%q is a leash", v)
		}
	}
}

func TestHandover(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("WAYLAND_DISPLAY", "wayland-test")
	old, _, err := acquireLock()
	if err != nil {
		t.Fatal(err)
	}
	if _, pid, err := awaitLock(nil); err == nil || pid != os.Getpid() {
		t.Errorf("without a leash: pid %d, %v", pid, err)
	}

	gone, letGo := leashed(t)
	time.AfterFunc(100*time.Millisecond, func() { _ = old.Close() })
	next, _, err := awaitLock(gone)
	if err != nil {
		t.Fatalf("the old one left: %v", err)
	}
	defer func() { _ = next.Close() }()

	letGo()
	start := time.Now()
	if _, _, err := awaitLock(gone); err == nil || time.Since(start) > handover/2 {
		t.Errorf("replaced while waiting: %v after %s", err, time.Since(start))
	}
}
