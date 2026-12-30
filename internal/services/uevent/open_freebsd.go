// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package uevent

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// open connects to devd, which passes the kernel's events on.
func open() (*os.File, error) {
	fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("devd socket: %w", err)
	}
	if err := unix.Connect(fd, &unix.SockaddrUnix{Name: "/var/run/devd.seqpacket.pipe"}); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("devd: %w", err)
	}
	if err := unix.SetNonblock(fd, true); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	return os.NewFile(uintptr(fd), "devd"), nil
}

// decoder returns a function that waits for an event and says its subsystem,
// by the name linux has for it.
func decoder(f *os.File) func() (string, error) {
	buf := make([]byte, 1<<13)
	return func() (string, error) {
		n, err := f.Read(buf)
		if err != nil {
			return "", err
		}
		return subsystem(string(buf[:n])), nil
	}
}

// subsystem reads a line like
//
//	!system=ACPI subsystem=ACAD type=\\_SB_.PCI0.AC0_ notify=0x01
func subsystem(line string) string {
	line, ok := strings.CutPrefix(line, "!")
	if !ok {
		return ""
	}
	kv := map[string]string{}
	for _, f := range strings.Fields(line) {
		k, v, _ := strings.Cut(f, "=")
		kv[k] = v
	}
	if kv["system"] == "ACPI" && (kv["subsystem"] == "ACAD" || kv["subsystem"] == "CMBAT") {
		return "power_supply"
	}
	return strings.ToLower(kv["subsystem"])
}
