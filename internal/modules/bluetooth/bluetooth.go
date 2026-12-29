// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package bluetooth

import (
	"cmp"
	"fmt"

	"github.com/godbus/dbus/v5"
	"github.com/nekorg/pawbar/internal/module"
)

type bluetoothModule struct {
	conn    *dbus.Conn
	powered bool
	// path is the shown device's, "" when none is connected
	path   dbus.ObjectPath
	device string
}

func (m *bluetoothModule) Init(ctx *module.Ctx[module.None]) error {
	// Private connection: Stop closes it, and closing the shared
	// dbus.SystemBus() connection would break every other consumer.
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return fmt.Errorf("system bus: %w", err)
	}
	rule := "type='signal',sender='org.bluez',interface='org.freedesktop.DBus.Properties',member='PropertiesChanged'"
	if call := conn.BusObject().Call("org.freedesktop.DBus.AddMatch", 0, rule); call.Err != nil {
		return fmt.Errorf("add match rule: %w", call.Err)
	}
	ch := make(chan *dbus.Signal, 10)
	conn.Signal(ch)
	m.conn = conn

	if err := m.initState(); err != nil {
		return err
	}
	m.applyStates(ctx)

	// bluez may have dropped or picked up a connection while asleep, and
	// the PropertiesChanged for it never reached us.
	wake := func() {
		if err := m.initState(); err != nil {
			ctx.Log("resync after resume: %v", err)
			return
		}
		m.applyStates(ctx)
	}
	module.On(ctx, module.ChanWake(ch, wake), func(sig *dbus.Signal) {
		if err := m.handleSignal(sig); err != nil {
			ctx.Log("%v", err)
			return
		}
		m.applyStates(ctx)
	})
	return nil
}

func (m *bluetoothModule) Stop(ctx *module.Ctx[module.None]) {
	if m.conn != nil {
		_ = m.conn.Close()
	}
}

func (m *bluetoothModule) applyStates(ctx *module.Ctx[module.None]) {
	off.Set(ctx, !m.powered)
	disconnected.Set(ctx, m.powered && m.path == "")
}

type objects = map[dbus.ObjectPath]map[string]map[string]dbus.Variant

func (m *bluetoothModule) initState() error {
	mgr := m.conn.Object("org.bluez", dbus.ObjectPath("/"))
	var objs objects
	if err := mgr.Call(
		"org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0,
	).Store(&objs); err != nil {
		return fmt.Errorf("GetManagedObjects failed: %w", err)
	}
	return m.read(objs)
}

// read takes the state from bluez's objects. of several connected devices
// the shown one stays, otherwise it's the first by name.
func (m *bluetoothModule) read(objs objects) error {
	adapter, powered := false, false
	var path dbus.ObjectPath
	var name string
	for p, ifaces := range objs {
		if props, ok := ifaces["org.bluez.Adapter1"]; ok {
			adapter = true
			on, _ := props["Powered"].Value().(bool)
			powered = powered || on
		}
		props, ok := ifaces["org.bluez.Device1"]
		if !ok {
			continue
		}
		if on, _ := props["Connected"].Value().(bool); !on {
			continue
		}
		n, _ := props["Name"].Value().(string)
		if n == "" {
			n, _ = props["Alias"].Value().(string)
		}
		switch {
		case path == "", p == m.path:
		case path == m.path, cmp.Or(cmp.Compare(name, n), cmp.Compare(path, p)) < 0:
			continue
		}
		path, name = p, n
	}
	if !adapter {
		return fmt.Errorf("no org.bluez.Adapter1 found in managed objects")
	}
	m.powered, m.path, m.device = powered, path, name
	return nil
}

func (m *bluetoothModule) handleSignal(sig *dbus.Signal) error {
	if len(sig.Body) < 3 {
		return fmt.Errorf("invalid signal")
	}
	iface, ok := sig.Body[0].(string)
	if !ok {
		return fmt.Errorf("invalid interface value")
	}
	changed, ok := sig.Body[1].(map[string]dbus.Variant)
	if !ok {
		return fmt.Errorf("signal body is not a property map")
	}

	switch iface {
	case "org.bluez.Device1":
		v, ok := changed["Connected"]
		if !ok {
			return nil
		}
		if on, _ := v.Value().(bool); on {
			m.path = sig.Path // the newest one is shown
		}
	case "org.bluez.Adapter1":
		if _, ok := changed["Powered"]; !ok {
			return nil
		}
	default:
		return nil
	}
	return m.initState()
}

func (m *bluetoothModule) Render(w *module.Writer[data]) {
	w.Text(data{Device: m.device})
}
