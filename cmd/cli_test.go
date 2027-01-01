package cmd

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nekorg/pawbar/internal/app"
)

func TestCLIRouting(t *testing.T) {
	cases := map[string]string{
		"":                        "run",
		"--strict":                "run",
		"--output eDP-1":          "run",
		"-b bar-0":                "run",
		"config check":            "config check",
		"config resolved":         "config resolved",
		"config defaults clock":   "config defaults <modules>",
		"shaders warmup --all":    "shaders warmup",
		"plugin add a/b@v1":       "plugin add <source>",
		"plugin update":           "plugin update",
		"plugin remove demo":      "plugin remove <name>",
		"--config x config check": "config check",
		"config check --config x": "config check",
	}
	for in, want := range cases {
		var c cli
		ctx, err := newParser(&c, io.Discard, io.Discard).Parse(strings.Fields(in))
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if got := ctx.Command(); got != want {
			t.Errorf("%q: command %q, want %q", in, got, want)
		}
	}
}

func TestCLIEnvBindings(t *testing.T) {
	t.Setenv("PAWBAR_CONFIG", "/env/pawbar.yaml")
	t.Setenv("PAWBAR_STRICT", "1")
	t.Setenv("PAWBAR_OUTPUT", "eDP-1,DP-2")
	t.Setenv("PAWBAR_LOG_LEVEL", "debug")
	t.Setenv("PAWBAR_KITTY_PERSIST", "0")
	t.Setenv("PAWBAR_KITTY_CMD", "/env/kitty")
	var c cli
	if _, err := newParser(&c, io.Discard, io.Discard).Parse(nil); err != nil {
		t.Fatal(err)
	}
	if c.Config != "/env/pawbar.yaml" || !c.Run.Strict || len(c.Run.Output) != 2 || c.LogLevel != "debug" || c.KittyCmd != "/env/kitty" || c.KittyPersist != app.PersistOff {
		t.Errorf("env not applied: %+v", c)
	}

	var f cli
	if _, err := newParser(&f, io.Discard, io.Discard).Parse([]string{"--config", "/flag.yaml"}); err != nil {
		t.Fatal(err)
	}
	if f.Config != "/flag.yaml" {
		t.Errorf("flag should beat env, got %q", f.Config)
	}
}

func TestCLIExitCodes(t *testing.T) {
	t.Cleanup(func() { cfgFlag = "" })
	var out, errb bytes.Buffer
	if code := run([]string{"--help"}, &out, &errb); code != 0 || !strings.Contains(out.String(), "config") {
		t.Errorf("--help: code %d, out %q", code, out.String())
	}
	if code := run([]string{"--no-such-flag"}, io.Discard, io.Discard); code != 2 {
		t.Errorf("unknown flag: code %d, want 2", code)
	}
	if code := run([]string{"--kitty-persist", "yes", "config", "check"}, io.Discard, io.Discard); code != 2 {
		t.Errorf("bad persist value: code %d, want 2", code)
	}

	dir := t.TempDir()
	good := filepath.Join(dir, "good.yaml")
	bad := filepath.Join(dir, "bad.yaml")
	_ = os.WriteFile(good, []byte("left: []\n"), 0o644)
	_ = os.WriteFile(bad, []byte("bar:\n  nope: 1\n"), 0o644)
	if code := run([]string{"config", "check", "--config", good}, io.Discard, io.Discard); code != 0 {
		t.Errorf("good config: code %d", code)
	}
	if code := run([]string{"config", "check", "--config", bad}, io.Discard, io.Discard); code != 1 {
		t.Errorf("bad config: code %d, want 1", code)
	}
}

func TestOutputFlagSelection(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{nil, "<nil>"},
		{[]string{"--output", "eDP-1"}, "[eDP-1]"},
		{[]string{"--output", "eDP-1,HDMI-A-1"}, "[eDP-1, HDMI-A-1]"},
		{[]string{"--output", "eDP-1", "--output", "HDMI-A-1"}, "[eDP-1, HDMI-A-1]"},
		{[]string{"--output", "all"}, "all"},
		{[]string{"--output", "none"}, "none"},
		{[]string{"run", "--output=eDP-1"}, "[eDP-1]"},
	}
	for _, c := range cases {
		var cl cli
		if _, err := newParser(&cl, io.Discard, io.Discard).Parse(c.args); err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		got := "<nil>"
		if sel := outputList(cl.Run.Output).sel(); sel != nil {
			got = sel.String()
		}
		if got != c.want {
			t.Errorf("--output %v = %s, want %s", c.args, got, c.want)
		}
	}
}
