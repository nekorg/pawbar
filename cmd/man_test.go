package cmd

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/alecthomas/kong"
)

func TestManPageIsComplete(t *testing.T) {
	data, err := os.ReadFile("../packaging/pawbar.1")
	if err != nil {
		t.Fatal(err)
	}
	page := strings.ReplaceAll(string(data), `\-`, "-")
	// every command has a section with its own flags
	sections := map[string]string{}
	head, rest, _ := strings.Cut(page, ".SH COMMANDS\n")
	sections[""] = head
	commands, _, _ := strings.Cut(rest, "\n.SH ")
	for _, s := range strings.Split("\n"+commands, "\n.SS ")[1:] {
		title, body, _ := strings.Cut(s, "\n")
		title, _, _ = strings.Cut(title, ` \f`)
		sections[title] = body
	}

	var c cli
	k := newParser(&c, io.Discard, io.Discard)
	flags := func(where string, flags []*kong.Flag) {
		for _, f := range flags {
			// only sway uses it
			if f.Name == "bar-id" {
				continue
			}
			for _, want := range append([]string{"--" + f.Name}, f.Envs...) {
				if !strings.Contains(sections[where], want) {
					t.Errorf("section %q lacks %s", where, want)
				}
			}
		}
	}
	flags("", k.Model.Flags)
	known := map[string]bool{"": true}
	for _, leaf := range k.Model.Leaves(true) {
		name := strings.TrimPrefix(leaf.FullPath(), "pawbar ")
		if strings.HasPrefix(name, "dev ") {
			continue
		}
		known[name] = true
		if _, ok := sections[name]; !ok {
			t.Errorf("no section for %q", name)
			continue
		}
		flags(name, leaf.Flags)
	}
	for name := range sections {
		if !known[name] {
			t.Errorf("section for %q, which is no command", name)
		}
	}
}
