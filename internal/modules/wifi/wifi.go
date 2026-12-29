// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package wifi

import (
	"errors"
	"fmt"
	"path"
	"time"

	nm "github.com/Wifx/gonetworkmanager/v3"
	"github.com/godbus/dbus/v5"
	"github.com/nekorg/pawbar/internal/module"
)

type wifiModule struct {
	opts *Options

	nmgr nm.NetworkManager
	// devicePath is the adapter shown, "" without one
	devicePath dbus.ObjectPath

	ssid      string
	iface     string
	ap        nm.AccessPoint
	strength  int
	connected bool

	ticker *module.Ticker
}

func (m *wifiModule) Init(ctx *module.Ctx[Options]) error {
	m.opts = ctx.Options()
	if m.opts.Interface == "" {
		return errors.New("interface is empty: use auto, a name or a glob")
	}
	if _, err := path.Match(m.opts.Interface, ""); err != nil {
		return fmt.Errorf("interface %q: %w", m.opts.Interface, err)
	}

	nmgr, err := nm.NewNetworkManager()
	if err != nil {
		return err
	}
	m.nmgr = nmgr

	if err := m.refreshConnection(); err != nil {
		return err
	}
	m.refreshStrength(ctx)

	sigs := nmgr.Subscribe()
	// The link may have come up, gone down or moved network while asleep.
	wake := func() {
		if err := m.refreshConnection(); err != nil {
			ctx.Log("resync after resume: %v", err)
		}
		m.refreshStrength(ctx)
	}
	module.On(ctx, module.ChanWake(sigs, wake), func(sig *dbus.Signal) {
		if m.handleSignal(sig) {
			m.refreshStrength(ctx)
		}
	})

	m.ticker = module.NewTicker(m.opts.Tick.Go())
	module.On(ctx, m.ticker.Source(), func(time.Time) { m.refreshStrength(ctx) })
	return nil
}

func (m *wifiModule) OnState(ctx *module.Ctx[Options]) {
	prev := m.opts.Interface
	m.opts = ctx.Options()
	m.ticker.Set(m.opts.Tick.Go())
	if m.opts.Interface != prev {
		if err := m.refreshConnection(); err != nil {
			ctx.Log("%v", err)
		}
		m.refreshStrength(ctx)
	}
}

func (m *wifiModule) Stop(ctx *module.Ctx[Options]) {
	if m.nmgr != nil {
		m.nmgr.Unsubscribe()
	}
}

// handleSignal reacts to an adapter that connects, disconnects, or comes
// and goes; returns true when the connection state may have changed.
func (m *wifiModule) handleSignal(sig *dbus.Signal) bool {
	switch sig.Name {
	case nm.NetworkManagerInterface + ".DeviceAdded", nm.NetworkManagerInterface + ".DeviceRemoved":
	case "org.freedesktop.DBus.Properties.PropertiesChanged":
		if len(sig.Body) < 2 {
			return false
		}
		iface, _ := sig.Body[0].(string)
		changes, _ := sig.Body[1].(map[string]dbus.Variant)
		if _, ok := changes["ActiveAccessPoint"]; !ok || iface != nm.DeviceWirelessInterface {
			return false
		}
	default:
		return false
	}
	_ = m.refreshConnection()
	return true
}

type adapter struct {
	path  dbus.ObjectPath
	iface string
	ssid  string
	ap    nm.AccessPoint
}

// adapters lists the wifi adapters. One that fails to answer is on its way
// out and left out.
func (m *wifiModule) adapters() ([]adapter, error) {
	devs, err := m.nmgr.GetDevices()
	if err != nil {
		return nil, err
	}
	var out []adapter
	for _, d := range devs {
		if t, err := d.GetPropertyDeviceType(); err != nil || t != nm.NmDeviceTypeWifi {
			continue
		}
		a := adapter{path: d.GetPath()}
		if a.iface, err = d.GetPropertyInterface(); err != nil {
			continue
		}
		if w, err := nm.NewDeviceWireless(a.path); err == nil {
			if ap, err := w.GetPropertyActiveAccessPoint(); err == nil && ap != nil && ap.GetPath() != "/" {
				if ssid, err := ap.GetPropertySSID(); err == nil {
					a.ap, a.ssid = ap, ssid
				}
			}
		}
		out = append(out, a)
	}
	return out, nil
}

// pick chooses the adapter to show: the one shown before while it is
// connected, else the first connected one, else the first.
func pick(list []adapter, want string, shown dbus.ObjectPath) adapter {
	var first, connected adapter
	for _, a := range list {
		if ok, _ := path.Match(want, a.iface); !ok && want != "auto" {
			continue
		}
		if a.ssid != "" && a.path == shown {
			return a
		}
		if first.path == "" {
			first = a
		}
		if a.ssid != "" && connected.path == "" {
			connected = a
		}
	}
	if connected.path != "" {
		return connected
	}
	return first
}

func (m *wifiModule) refreshConnection() error {
	list, err := m.adapters()
	if err != nil {
		return err
	}
	a := pick(list, m.opts.Interface, m.devicePath)
	m.devicePath, m.iface, m.ssid, m.ap = a.path, a.iface, a.ssid, a.ap
	return nil
}

func (m *wifiModule) refreshStrength(ctx *module.Ctx[Options]) {
	m.connected = m.ssid != ""
	disconnected.Set(ctx, !m.connected)
	if !m.connected || m.ap == nil || m.ap.GetPath() == "/" {
		m.strength = 0
		return
	}
	if s, err := m.ap.GetPropertyStrength(); err == nil {
		m.strength = int(s)
	}
}

func (m *wifiModule) Render(w *module.Writer[data]) {
	icon := ""
	if len(m.opts.Icons) > 0 {
		idx := max(0, min(m.strength*len(m.opts.Icons)/100, len(m.opts.Icons)-1))
		icon = m.opts.Icons[idx]
	}
	w.Text(data{Icon: icon, SSID: m.ssid, Interface: m.iface, Percent: m.strength})
}
