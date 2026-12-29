// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"

	"github.com/nekorg/pawbar/internal/app"
	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/plugin"
	"golang.org/x/sys/unix"
)

type pluginAddCmd struct {
	Source string `arg:"" help:"author/project on GitHub or any git URL; @VERSION at the end keeps it on that tag or commit" placeholder:"SOURCE"`
}

type pluginListCmd struct{}

type pluginUpdateCmd struct {
	Name []string `arg:"" optional:"" help:"plugins to update; none updates all" placeholder:"NAME"`
}

type pluginRemoveCmd struct {
	Name string `arg:"" help:"the plugin to delete" placeholder:"NAME"`
}

const pickup = "a running bar picks this up the next time the config is saved"

func installer() (*plugin.Installer, context.Context, func()) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	return plugin.NewInstaller(func(format string, args ...any) {
		fmt.Fprintln(os.Stderr, strings.TrimSpace(fmt.Sprintf(format, args...)))
	}), ctx, stop
}

func (c *pluginAddCmd) Run() error {
	src, err := plugin.ParseSource(c.Source)
	if err != nil {
		return err
	}
	in, ctx, stop := installer()
	defer stop()
	ch, err := in.Add(ctx, src)
	if err != nil {
		return cancelled(err)
	}
	m := ch.Manifest
	switch {
	case ch.Same():
		fmt.Printf("%s is already at %s\n", m.Name, ch.Record.Version)
		return nil
	case ch.Old != nil:
		showMove(m.Name, ch)
		fmt.Println(pickup)
		return nil
	}
	fmt.Printf("installed %s %s from %s\n", m.Name, ch.Record.Version, src)
	if m.Doc != "" {
		fmt.Printf("  %s\n", m.Doc)
	}
	fmt.Printf("  %s\n  in %s\n", m.Kind(ch.Record), tilde(m.Dir))
	if err := m.Runnable(); err != nil {
		fmt.Printf("  %v\n", err)
	}
	for _, f := range plugin.List(configPath()) {
		if f.Dir == m.Dir && f.Hidden != "" {
			fmt.Printf("  not used: %s has a %s too, and comes first\n", tilde(f.Hidden), m.Name)
		}
	}
	fmt.Printf("nothing runs until %s names it: put `- %s` in left, middle or right.\nit can do anything you can, so read it first.\n", tilde(configPath()), m.Name)
	return nil
}

func (pluginListCmd) Run() error {
	all := plugin.List(configPath())
	if len(all) == 0 {
		fmt.Println("no plugins")
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	var notes []string
	for _, f := range all {
		version, from := f.Manifest.Version, tilde(f.Dir)
		if r := f.Record; r != nil {
			version, from = r.Version, r.Source().String()
			if r.Fixed {
				from += "  (fixed)"
			}
		}
		if version == "" {
			version = "-"
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", f.Name, version, from)
		err := f.Err
		if err == nil {
			err = f.Manifest.Runnable()
		}
		switch {
		case f.Hidden != "":
			notes = append(notes, fmt.Sprintf("%s in %s is not used, the one in %s comes first", f.Name, tilde(f.Dir), tilde(f.Hidden)))
		case err != nil:
			notes = append(notes, fmt.Sprintf("%s: %v", f.Name, err))
		}
	}
	_ = w.Flush()
	for _, n := range notes {
		fmt.Println(n)
	}
	return nil
}

func (c *pluginUpdateCmd) Run() error {
	in, ctx, stop := installer()
	defer stop()
	names := c.Name
	if len(names) == 0 {
		if names = in.Installed(); len(names) == 0 {
			fmt.Println("no plugins installed with plugin add")
			return nil
		}
	}
	failed, moved := false, false
	for _, name := range names {
		ch, err := in.Update(ctx, name)
		switch {
		case ctx.Err() != nil:
			return cancelled(ctx.Err())
		case err != nil:
			failed = true
			fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		case ch.Record.Fixed:
			fmt.Printf("%s stays at %s. to move it: pawbar plugin add %s@VERSION\n", name, ch.Record.Version, ch.Record.Source())
		case ch.Same():
			fmt.Printf("%s is up to date at %s\n", name, ch.Record.Version)
		default:
			moved = true
			showMove(name, ch)
		}
	}
	if moved {
		fmt.Println(pickup)
	}
	if failed {
		return exit(1)
	}
	return nil
}

func showMove(name string, ch *plugin.Change) {
	from, to := ch.Old.Version, ch.Record.Version
	if from == to {
		// the tag was moved
		from, to = from+" at "+ch.Old.Commit[:7], to+" at "+ch.Record.Commit[:7]
	}
	fmt.Printf("%s: %s -> %s\n", name, from, to)
	if ch.Record.Binary != "" {
		fmt.Printf("  %s\n", ch.Manifest.Kind(ch.Record))
	}
	if err := ch.Manifest.Runnable(); err != nil {
		fmt.Printf("  %v\n", err)
	}
}

func (c *pluginRemoveCmd) Run() error {
	in, ctx, stop := installer()
	defer stop()
	files, err := in.Local(ctx, c.Name)
	if err != nil {
		return cancelled(err)
	}
	if len(files) > 0 {
		q := fmt.Sprintf("%s has files that are not part of it, or were edited: %s", c.Name, strings.Join(files, ", "))
		if _, err := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TCGETS); err != nil {
			return fmt.Errorf("%s. run this in a terminal to delete them too", q)
		}
		fmt.Printf("%s\ndelete them too? [y/N] ", q)
		answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			fmt.Println("kept it")
			return exit(1)
		}
	}
	used := configUses(c.Name)
	if err := in.Remove(c.Name); err != nil {
		return err
	}
	fmt.Printf("removed %s\n", c.Name)
	if used {
		for _, f := range plugin.List(configPath()) {
			if f.Name == c.Name && f.Hidden == "" {
				return nil // another one takes over
			}
		}
		fmt.Printf("%s still names it, take it out there too\n", tilde(configPath()))
	}
	return nil
}

// configUses reports whether any bar has the module.
func configUses(name string) bool {
	f, _ := app.ReadConfig(configPath())
	files := []*config.File{f}
	for _, o := range f.OutputNames() {
		files = append(files, f.For(o))
	}
	for _, f := range files {
		bar, _ := config.Compile(f)
		for _, side := range [][]*config.Instance{bar.Left, bar.Middle, bar.Right} {
			if slices.ContainsFunc(side, func(i *config.Instance) bool { return i.Name == name }) {
				return true
			}
		}
	}
	return false
}

func cancelled(err error) error {
	if errors.Is(err, context.Canceled) {
		return errors.New("stopped, nothing was changed")
	}
	return err
}

// tilde shortens a path in the home folder for showing.
func tilde(p string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	if rel, err := filepath.Rel(home, p); err == nil && filepath.IsLocal(rel) {
		return "~/" + rel
	}
	return p
}
