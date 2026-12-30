// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package wifi

import (
	nm "github.com/Wifx/gonetworkmanager/v3"
	"github.com/godbus/dbus/v5"
)

type event = *dbus.Signal

// source is NetworkManager.
type source struct {
	nmgr   nm.NetworkManager
	events <-chan event
}

func open() (*source, error) {
	nmgr, err := nm.NewNetworkManager()
	if err != nil {
		return nil, err
	}
	return &source{nmgr: nmgr, events: nmgr.Subscribe()}, nil
}

func (s *source) close() { s.nmgr.Unsubscribe() }

// relevant reports whether an adapter connected, disconnected, came or went.
func relevant(sig event) bool {
	switch sig.Name {
	case nm.NetworkManagerInterface + ".DeviceAdded", nm.NetworkManagerInterface + ".DeviceRemoved":
		return true
	case "org.freedesktop.DBus.Properties.PropertiesChanged":
		if len(sig.Body) < 2 {
			return false
		}
		iface, _ := sig.Body[0].(string)
		changes, _ := sig.Body[1].(map[string]dbus.Variant)
		_, ok := changes["ActiveAccessPoint"]
		return ok && iface == nm.DeviceWirelessInterface
	}
	return false
}

// adapters lists the wifi adapters. One that fails to answer is on its way
// out and left out.
func (s *source) adapters() ([]adapter, error) {
	devs, err := s.nmgr.GetDevices()
	if err != nil {
		return nil, err
	}
	var out []adapter
	for _, d := range devs {
		if t, err := d.GetPropertyDeviceType(); err != nil || t != nm.NmDeviceTypeWifi {
			continue
		}
		a := adapter{id: string(d.GetPath())}
		if a.iface, err = d.GetPropertyInterface(); err != nil {
			continue
		}
		if w, err := nm.NewDeviceWireless(d.GetPath()); err == nil {
			if ap, err := w.GetPropertyActiveAccessPoint(); err == nil && ap != nil && ap.GetPath() != "/" {
				if ssid, err := ap.GetPropertySSID(); err == nil {
					a.ssid = ssid
					a.signal = func() (int, error) {
						s, err := ap.GetPropertyStrength()
						return int(s), err
					}
				}
			}
		}
		out = append(out, a)
	}
	return out, nil
}
