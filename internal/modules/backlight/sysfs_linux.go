// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package backlight

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/godbus/dbus/v5"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/services/uevent"
)

// backlightRoot is a variable so tests can point it at a temporary tree.
var backlightRoot = "/sys/class/backlight"

// scanSysfs lists every backlight device the kernel exposes, dropping the
// ones that cannot answer for themselves.
func scanSysfs() []sysfsDevice {
	entries, err := os.ReadDir(backlightRoot)
	if err != nil {
		return nil
	}
	var out []sysfsDevice
	for _, e := range entries {
		dir := filepath.Join(backlightRoot, e.Name())
		max, err := readInt(filepath.Join(dir, "max_brightness"))
		if err != nil || max == 0 {
			continue
		}
		kind, err := os.ReadFile(filepath.Join(dir, "type"))
		if err != nil {
			continue
		}
		out = append(out, sysfsDevice{
			Name: e.Name(),
			Kind: strings.TrimSpace(string(kind)),
			Max:  max,
		})
	}
	return out
}

func readInt(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(b)))
}

func (b *sysfsBackend) path() string {
	return filepath.Join(backlightRoot, b.dev.Name, "brightness")
}

func (b *sysfsBackend) brightness() (int, error) { return readInt(b.path()) }

func (b *sysfsBackend) follow(ctx *module.Ctx[Options]) {
	module.On(ctx, uevent.Source("backlight"), func(struct{}) { b.read(ctx) })
}

// Reading is a file read. Writing is not, because /sys/class/backlight is
// root:video and no ACL grants the logged-in user access — so the write goes
// through logind, which lets any active session set its own backlight
// without a group, a udev rule or a polkit prompt.
func (b *sysfsBackend) writers() []writer {
	return []writer{
		{"logind", b.setViaLogind},
		{"sysfs", b.setViaSysfs},
		{"brightnessctl", b.setViaBrightnessctl},
	}
}

// setViaLogind asks logind to write the file for us. It permits any active
// session to set its own seat's backlight, so this needs no group
// membership, no udev rule and raises no polkit prompt.
func (b *sysfsBackend) setViaLogind(raw int) error {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return fmt.Errorf("system bus: %w", err)
	}
	defer func() { _ = conn.Close() }()

	// The "auto" alias resolves to the caller's own session, which beats
	// reading XDG_SESSION_ID: that is unset in plenty of session setups.
	obj := conn.Object("org.freedesktop.login1", "/org/freedesktop/login1/session/auto")
	call := obj.Call("org.freedesktop.login1.Session.SetBrightness", 0,
		"backlight", b.dev.Name, uint32(raw))
	return call.Err
}

// setViaSysfs writes the file directly, which works on non-systemd systems
// where the user is in the `video` group.
func (b *sysfsBackend) setViaSysfs(raw int) error {
	return os.WriteFile(b.path(), []byte(strconv.Itoa(raw)), 0o644)
}

// setViaBrightnessctl is the last resort: it covers a setuid brightnessctl
// on a system with neither logind nor `video` membership.
func (b *sysfsBackend) setViaBrightnessctl(raw int) error {
	path, err := exec.LookPath("brightnessctl")
	if err != nil {
		return err
	}
	cmd := exec.Command(path, "--device", b.dev.Name, "set", strconv.Itoa(raw))
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, out)
	}
	return nil
}
