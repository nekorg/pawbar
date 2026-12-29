package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigPath(t *testing.T) {
	t.Cleanup(func() { cfgFlag, example = "", nil })
	example = []byte("left: [ws]\n")
	home, xdg := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	inHome := filepath.Join(home, ".config", "pawbar", "pawbar.yaml")
	inXDG := filepath.Join(xdg, "pawbar", "pawbar.yaml")
	put := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when, want string) {
		t.Helper()
		if got := configPath(); got != want {
			t.Errorf("%s: %s, want %s", when, got, want)
		}
	}

	t.Setenv("XDG_CONFIG_HOME", "")
	check("no XDG_CONFIG_HOME", inHome)
	t.Setenv("XDG_CONFIG_HOME", "relative")
	check("relative XDG_CONFIG_HOME", inHome)
	t.Setenv("XDG_CONFIG_HOME", xdg)
	check("no file", inXDG)
	put(inHome)
	check("only in ~/.config", inHome)
	put(inXDG)
	check("in both", inXDG)
	if exampleConfig() == nil {
		t.Error("no example for the default path")
	}

	cfgFlag = "/my.yaml"
	check("--config", "/my.yaml")
	if exampleConfig() != nil {
		t.Error("--config must not create the file")
	}
}
