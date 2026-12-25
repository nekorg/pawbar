// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package power

import (
	"bufio"
	"context"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func testBus(t *testing.T) (dial func() *dbus.Conn) {
	t.Helper()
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
	return func() *dbus.Conn {
		conn, err := dbus.Connect(strings.TrimSpace(addr))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}
}

// daemon plays upower or power-profiles-daemon.
type daemon struct {
	t    *testing.T
	conn *dbus.Conn
	s    source
	v    atomic.Value
}

func newDaemon(t *testing.T, conn *dbus.Conn, s source, v any) *daemon {
	t.Helper()
	d := &daemon{t: t, conn: conn, s: s}
	d.v.Store(v)
	err := conn.ExportMethodTable(map[string]any{
		"Get": func(_, _ string) (dbus.Variant, *dbus.Error) { return dbus.MakeVariant(d.v.Load()), nil },
	}, s.path, "org.freedesktop.DBus.Properties")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.RequestName(s.name, 0); err != nil {
		t.Fatal(err)
	}
	return d
}

func (d *daemon) set(v any) {
	d.t.Helper()
	d.v.Store(v)
	err := d.conn.Emit(d.s.path, propsChanged, d.s.name, map[string]dbus.Variant{d.s.prop: dbus.MakeVariant(v)}, []string{})
	if err != nil {
		d.t.Fatal(err)
	}
}

func startWatch(t *testing.T, conn *dbus.Conn, when When) <-chan bool {
	ctx, cancel := context.WithCancel(context.Background())
	out := make(chan bool)
	done := make(chan struct{})
	go func() { defer close(done); watch(ctx, conn, when, out) }()
	t.Cleanup(func() { cancel(); <-done })
	return out
}

func want(t *testing.T, ch <-chan bool, v bool, after string) {
	t.Helper()
	select {
	case got := <-ch:
		if got != v {
			t.Fatalf("%s: saving = %v, want %v", after, got, v)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: nothing reported, want %v", after, v)
	}
}

func quiet(t *testing.T, ch <-chan bool, after string) {
	t.Helper()
	select {
	case got := <-ch:
		t.Fatalf("%s: reported %v, want nothing", after, got)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestEitherIsEnough(t *testing.T) {
	dial := testBus(t)
	up := newDaemon(t, dial(), battery, false)
	pp := newDaemon(t, dial(), saver, "balanced")
	ch := startWatch(t, dial(), When{Battery: true, Saver: true})
	want(t, ch, false, "plugged in, balanced")
	up.set(true)
	want(t, ch, true, "unplugged")
	pp.set("power-saver")
	quiet(t, ch, "power-saver on battery")
	up.set(false)
	quiet(t, ch, "plugged in, still power-saver")
	pp.set("performance")
	want(t, ch, false, "performance")
}

func TestOnlyWhatWasAskedFor(t *testing.T) {
	dial := testBus(t)
	up := newDaemon(t, dial(), battery, true)
	pp := newDaemon(t, dial(), saver, "balanced")
	ch := startWatch(t, dial(), When{Saver: true})
	want(t, ch, false, "on battery, profile only")
	up.set(false)
	up.set(true)
	quiet(t, ch, "plug moved, profile only")
	pp.set("power-saver")
	want(t, ch, true, "power-saver")
}

func TestDaemonComesAndGoes(t *testing.T) {
	dial := testBus(t)
	ch := startWatch(t, dial(), When{Battery: true})
	want(t, ch, false, "no upower")
	up := newDaemon(t, dial(), battery, true)
	want(t, ch, true, "upower started on battery")
	_ = up.conn.Close()
	want(t, ch, false, "upower left")
}

func TestReadsAgainAfterSleep(t *testing.T) {
	dial := testBus(t)
	up := newDaemon(t, dial(), battery, false)
	login := dial()
	if _, err := login.RequestName("org.freedesktop.login1", 0); err != nil {
		t.Fatal(err)
	}
	ch := startWatch(t, dial(), When{Battery: true})
	want(t, ch, false, "plugged in")
	up.v.Store(true) // unplugged asleep, no signal
	if err := login.Emit("/org/freedesktop/login1", sleepChanged, false); err != nil {
		t.Fatal(err)
	}
	want(t, ch, true, "woke up on battery")
}

func TestLostBusResumes(t *testing.T) {
	dial := testBus(t)
	newDaemon(t, dial(), battery, true)
	conn := dial()
	ch := startWatch(t, conn, When{Battery: true})
	want(t, ch, true, "on battery")
	_ = conn.Close()
	want(t, ch, false, "bus gone")
}
