package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

func TestWatchConfigSignalsOnChange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pawbar.yaml")
	if err := os.WriteFile(path, []byte("right: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	defer close(done)
	ch, err := WatchConfig(done, path, zerolog.New(zerolog.NewTestWriter(t)))
	if err != nil {
		t.Fatal(err)
	}

	// In-place write.
	if err := os.WriteFile(path, []byte("left: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatal("no signal after write")
	}

	// Editor-style rename-replace.
	tmp := filepath.Join(dir, "pawbar.yaml.new")
	if err := os.WriteFile(tmp, []byte("middle: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatal("no signal after rename-replace")
	}

	// Unrelated files stay quiet.
	if err := os.WriteFile(filepath.Join(dir, "other.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ch:
		t.Fatal("signal for unrelated file")
	case <-time.After(400 * time.Millisecond):
	}
}

func TestWatchConfigFollowsSymlink(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"conf", "dusk", "signal"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	dusk := filepath.Join(root, "dusk", "pawbar.yaml")
	signal := filepath.Join(root, "signal", "pawbar.yaml")
	for _, f := range []string{dusk, signal} {
		if err := os.WriteFile(f, []byte("right: []\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(root, "conf", "pawbar.yaml")
	if err := os.Symlink(dusk, link); err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	defer close(done)
	ch, err := WatchConfig(done, link, zerolog.New(zerolog.NewTestWriter(t)))
	if err != nil {
		t.Fatal(err)
	}
	expect := func(what string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(3 * time.Second):
			t.Fatal("no signal after " + what)
		}
	}

	if err := os.WriteFile(dusk, []byte("left: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	expect("writing the target")

	tmp := dusk + ".new"
	if err := os.WriteFile(tmp, []byte("middle: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, dusk); err != nil {
		t.Fatal(err)
	}
	expect("rename-replacing the target")

	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(signal, link); err != nil {
		t.Fatal(err)
	}
	expect("retargeting the link")

	if err := os.WriteFile(signal, []byte("left: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	expect("writing the new target")
}
