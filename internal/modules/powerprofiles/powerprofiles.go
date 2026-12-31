// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package powerprofiles

import (
	_ "embed"
	"fmt"
	"slices"

	"github.com/godbus/dbus/v5"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/services/bus"
)

//go:embed powerprofiles.yaml
var defaults []byte

func init() {
	module.Define(func() *ppModule { return &ppModule{} }, module.Def{
		Name:     "powerprofiles",
		Doc:      "power profile via upower power-profiles-daemon",
		States:   profiles,
		Defaults: defaults,
	},
		module.Verb("next", "switch to the next profile; args: [wrap] to go round", (*ppModule).next, module.WrapArg),
		module.Verb("prev", "switch to the previous profile; args: [wrap] to go round", (*ppModule).prev, module.WrapArg),
		module.Verb("menu", "open the power profile menu at the pointer", (*ppModule).menu, module.Menu),
	)
}

type data struct {
	Profile string `ph:"profile" doc:"active profile name"`
}

// one state per profile, named after it
var profiles = []module.StateDef{
	module.State("performance", "performance profile active"),
	module.State("balanced", "balanced profile active"),
	module.State("power-saver", "power-saver profile active"),
}

const (
	ppIface = "org.freedesktop.UPower.PowerProfiles"
	ppPath  = "/org/freedesktop/UPower/PowerProfiles"
)

type ppModule struct {
	ctx     *module.Ctx[module.None]
	conn    *dbus.Conn
	obj     dbus.BusObject
	profile string
	// have is the profiles this machine has, in the order of the menu
	have []string
}

func (m *ppModule) Init(ctx *module.Ctx[module.None]) error {
	m.ctx = ctx
	conn, err := bus.System()
	if err != nil {
		return err
	}
	m.conn = conn
	m.obj = conn.Object(ppIface, ppPath)

	rule := "type='signal',sender='" + ppIface + "',interface='org.freedesktop.DBus.Properties',member='PropertiesChanged'"
	if call := conn.BusObject().Call("org.freedesktop.DBus.AddMatch", 0, rule); call.Err != nil {
		_ = conn.Close()
		return fmt.Errorf("add match rule: %w", call.Err)
	}
	ch := make(chan *dbus.Signal, 10)
	conn.Signal(ch)

	profile, err := m.getProfile()
	if err != nil {
		_ = conn.Close()
		return err
	}
	m.setProfileState(ctx, profile)
	m.have = m.getProfiles()

	// A suspend can land the machine on a different profile than it left
	// on, and the PropertiesChanged for it never reached us.
	wake := func() {
		profile, err := m.getProfile()
		if err != nil {
			ctx.Log("resync after resume: %v", err)
			return
		}
		m.setProfileState(ctx, profile)
		m.have = m.getProfiles()
	}
	module.On(ctx, module.ChanWake(ch, wake), func(sig *dbus.Signal) {
		if len(sig.Body) < 2 {
			return
		}
		iface, _ := sig.Body[0].(string)
		changed, ok := sig.Body[1].(map[string]dbus.Variant)
		if iface != ppIface || !ok {
			return
		}
		if v, ok := changed["Profiles"]; ok {
			m.have = available(v)
		}
		if v, ok := changed["ActiveProfile"]; ok {
			if s, ok := v.Value().(string); ok {
				m.setProfileState(ctx, s)
			}
		}
	})
	return nil
}

func (m *ppModule) next(a module.VerbArgs) error { return m.step(a, 1) }
func (m *ppModule) prev(a module.VerbArgs) error { return m.step(a, -1) }

func (m *ppModule) step(a module.VerbArgs, dir int) error {
	cur := slices.Index(m.have, m.profile)
	i, err := module.StepIn(a, cur, len(m.have), dir)
	if err != nil || i == cur {
		return err
	}
	return m.setProfile(m.have[i])
}

func (m *ppModule) menu(a module.VerbArgs) error {
	return m.ctx.Menus().OpenList(a.Anchor(), profileMenu(m.profile, m.setProfile))
}

func (m *ppModule) Stop(ctx *module.Ctx[module.None]) {
	if m.conn != nil {
		_ = m.conn.Close()
	}
}

func (m *ppModule) setProfileState(ctx *module.Ctx[module.None], profile string) {
	m.profile = profile
	for _, s := range profiles {
		s.Set(ctx, s.Name == profile)
	}
}

func (m *ppModule) getProfiles() []string {
	v, err := m.obj.GetProperty(ppIface + ".Profiles")
	if err != nil {
		m.ctx.Log("get Profiles: %v", err)
	}
	return available(v)
}

// available reads the Profiles property, all of them when it says nothing.
func available(v dbus.Variant) []string {
	list, _ := v.Value().([]map[string]dbus.Variant)
	var all, have []string
	for _, p := range profiles {
		all = append(all, p.Name)
		if slices.ContainsFunc(list, func(e map[string]dbus.Variant) bool { return e["Profile"].Value() == p.Name }) {
			have = append(have, p.Name)
		}
	}
	if len(have) == 0 {
		return all
	}
	return have
}

func (m *ppModule) getProfile() (string, error) {
	var v dbus.Variant
	if err := m.obj.Call("org.freedesktop.DBus.Properties.Get", 0,
		ppIface, "ActiveProfile").Store(&v); err != nil {
		return "", fmt.Errorf("get ActiveProfile: %w", err)
	}
	s, _ := v.Value().(string)
	return s, nil
}

func (m *ppModule) setProfile(profile string) error {
	call := m.obj.Call("org.freedesktop.DBus.Properties.Set", 0,
		ppIface, "ActiveProfile", dbus.MakeVariant(profile))
	if call.Err != nil {
		return fmt.Errorf("set ActiveProfile: %w", call.Err)
	}
	return nil
}

func (m *ppModule) Render(w *module.Writer[data]) {
	w.Text(data{Profile: m.profile})
}
