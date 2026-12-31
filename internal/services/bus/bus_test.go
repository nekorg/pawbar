// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package bus

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// setup hides the real session and puts a fake dbus-launch on the PATH,
// calls returns the arguments of every run of it.
func setup(t *testing.T, script string) (runtime string, calls func() []string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	id := filepath.Join(dir, "machine-id")
	write := func(path, s string, mode os.FileMode) {
		if err := os.WriteFile(path, []byte(s), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(id, "abc123\n", 0o600)
	write(filepath.Join(dir, "dbus-launch"), "#!/bin/sh\necho \"$*\" >> '"+log+"'\n"+script+"\n", 0o700)

	// short, a socket path has about 100 bytes
	runtime, err := os.MkdirTemp("", "bus")
	if err != nil {
		t.Fatal(err)
	}
	oldDirs, oldIDs := runtimeDirs, machineIDs
	runtimeDirs = func() []string { return []string{"", runtime} }
	machineIDs = []string{filepath.Join(dir, "missing"), id}
	t.Cleanup(func() {
		runtimeDirs, machineIDs = oldDirs, oldIDs
		_ = os.RemoveAll(runtime)
	})
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	t.Setenv(addressEnv, "")
	t.Setenv("DISPLAY", ":7")
	return runtime, func() []string {
		b, _ := os.ReadFile(log)
		return strings.Fields(strings.ReplaceAll(string(b), " ", "+"))
	}
}

const launches = "echo DBUS_SESSION_BUS_ADDRESS=unix:path=/tmp/shared,guid=1\necho DBUS_SESSION_BUS_PID=1"

func TestAddressFromEnv(t *testing.T) {
	_, calls := setup(t, launches)
	t.Setenv(addressEnv, "unix:path=/tmp/mine")
	if a, err := sessionAddress(); err != nil || a != "unix:path=/tmp/mine" {
		t.Fatalf("got %q, %v", a, err)
	}
	if c := calls(); len(c) != 0 {
		t.Fatalf("ran dbus-launch: %v", c)
	}
}

func TestAddressFromRuntimeDir(t *testing.T) {
	dir, calls := setup(t, launches)
	l, err := net.Listen("unix", filepath.Join(dir, "bus"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	a, err := sessionAddress()
	if err != nil || !strings.HasSuffix(a, "/bus") || os.Getenv(addressEnv) != a {
		t.Fatalf("got %q, %v, env %q", a, err, os.Getenv(addressEnv))
	}
	if c := calls(); len(c) != 0 {
		t.Fatalf("ran dbus-launch: %v", c)
	}
}

// tray and mpris start at the same time, and used to get a bus each
func TestAutolaunchOnce(t *testing.T) {
	_, calls := setup(t, "sleep 0.1\n"+launches)
	t.Setenv(addressEnv, "autolaunch:")
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if a, err := sessionAddress(); err != nil || a != "unix:path=/tmp/shared,guid=1" {
				t.Errorf("got %q, %v", a, err)
			}
		})
	}
	wg.Wait()
	if c := calls(); len(c) != 1 || c[0] != "--autolaunch=abc123+--close-stderr" {
		t.Fatalf("dbus-launch runs: %v", c)
	}
	if a := os.Getenv(addressEnv); a != "unix:path=/tmp/shared,guid=1" {
		t.Fatalf("env is %q", a)
	}
}

func TestAddressFromFile(t *testing.T) {
	dir, calls := setup(t, launches)
	if err := os.WriteFile(filepath.Join(dir, "dbus-session"), []byte(addressEnv+"=unix:abstract=/tmp/old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if a, err := sessionAddress(); err != nil || a != "unix:abstract=/tmp/old" {
		t.Fatalf("got %q, %v", a, err)
	}
	if c := calls(); len(c) != 0 {
		t.Fatalf("ran dbus-launch: %v", c)
	}
}

// a bus of our own is still good for services dbus can start, and all
// modules have to share it
func TestOwnBus(t *testing.T) {
	const noX = `case "$*" in *autolaunch*) exit 1;; esac` + "\n" + launches
	for name, c := range map[string]struct {
		display string
		runs    int
	}{"no display": {"", 1}, "no x support": {":7", 2}} {
		t.Run(name, func(t *testing.T) {
			_, calls := setup(t, noX)
			t.Setenv("DISPLAY", c.display)
			for range 3 {
				if a, err := sessionAddress(); err != nil || a != "unix:path=/tmp/shared,guid=1" {
					t.Fatalf("got %q, %v", a, err)
				}
			}
			if got := calls(); len(got) != c.runs || got[c.runs-1] != "--close-stderr" {
				t.Fatalf("dbus-launch runs: %v", got)
			}
		})
	}
}

func TestNoSession(t *testing.T) {
	for name, script := range map[string]string{"launch fails": "exit 1", "no address": "echo hello"} {
		t.Run(name, func(t *testing.T) {
			setup(t, script)
			if conn, err := Session(); !errors.Is(err, errNoSession) {
				t.Fatalf("got %v, %v", conn, err)
			}
			if a := os.Getenv(addressEnv); a != "" {
				t.Fatalf("env is %q", a)
			}
		})
	}
}
