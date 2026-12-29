// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package sni

import (
	"bufio"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// testService runs the watcher on a bus of its own.
func testService(t *testing.T) *Service {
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
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(addr))

	old := recheckAfter
	recheckAfter = 50 * time.Millisecond
	s := &Service{}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Stop(); recheckAfter = old })
	return s
}

// app is a tray app with one item.
type app struct {
	t     *testing.T
	conn  *dbus.Conn
	title atomic.Value
	busy  atomic.Bool
	// gate holds back every answer until it is closed
	gate chan struct{}
}

func newApp(t *testing.T) *app {
	t.Helper()
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	a := &app{t: t, conn: conn}
	a.title.Store("one")
	return a
}

func (a *app) export() {
	a.t.Helper()
	err := a.conn.ExportMethodTable(map[string]any{
		"Get": func(_, name string) (dbus.Variant, *dbus.Error) {
			if a.gate != nil {
				<-a.gate
			}
			switch {
			case a.busy.Load():
				return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.Failed", nil)
			case name == "Id":
				return dbus.MakeVariant("app"), nil
			case name == "Title":
				return dbus.MakeVariant(a.title.Load()), nil
			}
			return dbus.Variant{}, errPropNotFound
		},
	}, "/StatusNotifierItem", ifaceProps)
	if err != nil {
		a.t.Fatal(err)
	}
}

func (a *app) unexport() {
	a.t.Helper()
	if err := a.conn.ExportMethodTable(nil, "/StatusNotifierItem", ifaceProps); err != nil {
		a.t.Fatal(err)
	}
}

func (a *app) register(name string) {
	a.t.Helper()
	if err := a.conn.Object(nameWatcher, pathWatcher).Call(ifaceWatcher+".RegisterStatusNotifierItem", 0, name).Err; err != nil {
		a.t.Fatal(err)
	}
}

func titles(s *Service) string {
	var out []string
	for _, it := range s.Items() {
		out = append(out, it.Title)
	}
	return strings.Join(out, ",")
}

func eventually(t *testing.T, s *Service, want string) {
	t.Helper()
	for range 200 {
		if titles(s) == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("items = %q, want %q", titles(s), want)
}

func TestItemGoesWithItsApp(t *testing.T) {
	s := testService(t)
	a, b := newApp(t), newApp(t)
	b.title.Store("two")
	a.export()
	b.export()
	a.register(a.conn.Names()[0])
	const name = "org.freedesktop.StatusNotifierItem-1-1"
	if _, err := b.conn.RequestName(name, 0); err != nil {
		t.Fatal(err)
	}
	b.register(name)
	eventually(t, s, "one,two")

	// letting go of the name is how electron takes one icon away
	if _, err := b.conn.ReleaseName(name); err != nil {
		t.Fatal(err)
	}
	eventually(t, s, "one")
	_ = a.conn.Close()
	eventually(t, s, "")
}

func TestItemOfAnAppAlreadyGone(t *testing.T) {
	s := testService(t)
	a := newApp(t)
	a.register(":1.9999")
	for range 200 {
		s.mu.RLock()
		n := len(s.items)
		s.mu.RUnlock()
		if n == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("kept an item of an app that is not on the bus")
}

func TestCheckDropsAnIconTakenAway(t *testing.T) {
	s := testService(t)
	a := newApp(t)
	a.export()
	a.register(a.conn.Names()[0])
	eventually(t, s, "one")

	a.unexport()
	time.Sleep(100 * time.Millisecond)
	if titles(s) != "one" {
		t.Fatal("removed without a check, this test proves nothing")
	}
	s.Check()
	eventually(t, s, "")
}

func TestCheckForgivesABusyApp(t *testing.T) {
	s := testService(t)
	a := newApp(t)
	a.export()
	a.register(a.conn.Names()[0])
	eventually(t, s, "one")

	misses := map[string]int{}
	a.busy.Store(true)
	for range healthMisses - 1 {
		if !s.checkItems(misses) {
			t.Fatal("a miss was not tried again")
		}
	}
	a.busy.Store(false)
	if s.checkItems(misses) || len(misses) != 0 {
		t.Fatalf("misses %v survived an answer", misses)
	}
	if titles(s) != "one" {
		t.Fatal("a busy app lost its icon")
	}

	a.busy.Store(true)
	s.Check()
	eventually(t, s, "")
}

func TestCheckWaitsForALateItem(t *testing.T) {
	s := testService(t)
	a := newApp(t)
	a.register(a.conn.Names()[0])
	time.Sleep(50 * time.Millisecond)
	if !s.checkItems(map[string]int{}) || len(s.Items()) != 1 {
		t.Fatal("an app that has yet to export its item was removed")
	}
}

func TestItemShowsUpOnceItIsRead(t *testing.T) {
	s := testService(t)
	events := s.IssueListener()
	a := newApp(t)
	a.gate = make(chan struct{})
	a.export()
	a.register(a.conn.Names()[0])
	if got := s.Items(); len(got) != 0 {
		t.Fatalf("an item without its name and icon is listed: %+v", got)
	}
	if n := len(s.getRegisteredItems()); n != 1 {
		t.Fatalf("%d registered items, want 1", n)
	}
	close(a.gate)
	for ev := range events {
		if ev.Kind == ItemAdded {
			break
		}
	}
	if got := titles(s); got != "one" {
		t.Fatalf("items = %q when it was announced, want one", got)
	}
}

func TestReregisteringRefreshesTheItem(t *testing.T) {
	s := testService(t)
	a := newApp(t)
	a.export()
	a.register(a.conn.Names()[0])
	eventually(t, s, "one")
	a.unexport()
	a.title.Store("two")
	a.export()
	a.register(a.conn.Names()[0])
	eventually(t, s, "two")
}
