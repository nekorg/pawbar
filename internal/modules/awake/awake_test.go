// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package awake

import (
	"bufio"
	"os/exec"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"
	"github.com/nekorg/pawbar/internal/services/bus"
)

const request = dbus.ObjectPath("/org/freedesktop/portal/desktop/request/1")

type portal struct{ calls chan string }

func (p portal) Inhibit(_ string, flags uint32, _ map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	if flags == flagIdle {
		p.calls <- "inhibit"
	}
	return request, nil
}

func (p portal) Close() *dbus.Error {
	p.calls <- "close"
	return nil
}

func TestInhibit(t *testing.T) {
	bin, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("no dbus-daemon")
	}
	cmd := exec.Command(bin, "--session", "--nofork", "--print-address")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	addr, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(addr))

	srv, err := bus.Session()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Close() }()
	p := portal{make(chan string, 4)}
	if err := srv.Export(p, portalObjectPath, ifaceInhibit); err != nil {
		t.Fatal(err)
	}
	if err := srv.Export(p, request, ifaceRequest); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.RequestName(portalBusName, dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}

	m := &idleModule{}
	if err := m.Init(nil); err != nil {
		t.Fatal(err)
	}
	other := &idleModule{}
	if err := other.Init(nil); err != nil {
		t.Fatal(err)
	}
	if err := m.inhibitIdle(); err != nil {
		t.Fatal(err)
	}
	m.inhibiting = true
	m.Stop(nil)
	if a, b := <-p.calls, <-p.calls; a != "inhibit" || b != "close" {
		t.Fatalf("got %s, %s", a, b)
	}
	if m.conn.Connected() {
		t.Error("connection left open")
	}
	// one bar going away must not cut off another
	if err := other.inhibitIdle(); err != nil {
		t.Errorf("second bar: %v", err)
	}
	other.Stop(nil)
	(&idleModule{}).Stop(nil) // never got a bus
}
