// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package bus is how modules get on D-Bus. Every connection belongs to the
// caller, who closes it.
package bus

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/nekorg/pawbar/internal/logging"
)

const addressEnv = "DBUS_SESSION_BUS_ADDRESS"

var errNoSession = errors.New("no session bus, start the compositor with dbus-run-session")

var (
	addressMu sync.Mutex

	runtimeDirs = func() []string {
		return []string{os.Getenv("XDG_RUNTIME_DIR"), "/run/user/" + strconv.Itoa(os.Getuid())}
	}
	machineIDs = []string{"/var/lib/dbus/machine-id", "/etc/machine-id"}
)

// System connects to the system bus.
func System() (*dbus.Conn, error) {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return nil, fmt.Errorf("system bus: %w", err)
	}
	return conn, nil
}

// Session connects to the session bus.
func Session() (*dbus.Conn, error) {
	addr, err := sessionAddress()
	if err != nil {
		return nil, err
	}
	conn, err := dbus.Connect(addr)
	if err != nil {
		return nil, fmt.Errorf("session bus: %w", err)
	}
	return conn, nil
}

// sessionAddress looks where glib looks, then falls back to what godbus
// does on its own: a new bus that nobody else is on.
func sessionAddress() (string, error) {
	addressMu.Lock()
	defer addressMu.Unlock()
	if addr := os.Getenv(addressEnv); addr != "" && addr != "autolaunch:" {
		return addr, nil
	}
	addr := runtimeAddress()
	if addr == "" {
		addr = autolaunch()
	}
	if addr == "" {
		var err error
		if addr, err = launch(); err != nil {
			return "", fmt.Errorf("%w (%w)", errNoSession, err)
		}
		logging.Log.Warn().Msg("no session bus found, using a private one: tray and mpris won't see other programs, " +
			"start the compositor with dbus-run-session")
	}
	// scripts and plugins inherit it
	return addr, os.Setenv(addressEnv, addr)
}

// runtimeAddress is the socket systemd listens on, or the address in the
// file older sessions leave.
func runtimeAddress() string {
	for _, dir := range runtimeDirs() {
		if dir == "" {
			continue
		}
		path := filepath.Join(dir, "bus")
		if fi, err := os.Stat(path); err == nil && fi.Mode()&os.ModeSocket != 0 {
			return "unix:path=" + dbus.EscapeBusAddressValue(path)
		}
		if b, err := os.ReadFile(filepath.Join(dir, "dbus-session")); err == nil {
			if addr := parseAddress(string(b)); addr != "" {
				return addr
			}
		}
	}
	return ""
}

// autolaunch asks for the bus noted down on the X display, dbus-launch
// starts one if there is none yet. It is often built without X.
func autolaunch() string {
	if os.Getenv("DISPLAY") == "" {
		return ""
	}
	id, err := machineID()
	if err == nil {
		var addr string
		if addr, err = launch("--autolaunch=" + id); err == nil {
			return addr
		}
	}
	logging.Log.Debug().Msgf("session bus: autolaunch: %v", err)
	return ""
}

func launch(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "dbus-launch", append(args, "--close-stderr")...)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("dbus-launch: %w", err)
	}
	if addr := parseAddress(string(out)); addr != "" {
		return addr, nil
	}
	return "", errors.New("dbus-launch gave no address")
}

func parseAddress(s string) string {
	for line := range strings.Lines(s) {
		if addr, ok := strings.CutPrefix(strings.TrimSpace(line), addressEnv+"="); ok {
			return addr
		}
	}
	return ""
}

func machineID() (string, error) {
	var err error
	for _, path := range machineIDs {
		b, e := os.ReadFile(path)
		if id := strings.TrimSpace(string(b)); id != "" {
			return id, nil
		}
		err = errors.Join(err, e)
	}
	return "", fmt.Errorf("no machine id: %w", err)
}
