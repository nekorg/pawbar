// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package idleinhibitor

import (
	_ "embed"
	"fmt"

	"github.com/godbus/dbus/v5"
	"github.com/nekorg/pawbar/internal/module"
)

//go:embed idleinhibitor.yaml
var defaults []byte

func init() {
	module.Define(func() *idleModule { return &idleModule{} }, module.Def{
		Name:     "idleinhibitor",
		Doc:      "keep the system awake via the desktop portal",
		States:   []module.StateDef{inhibiting},
		Defaults: defaults,
	}, module.Verb("toggle", "toggle idle inhibition", (*idleModule).toggle))
}

var inhibiting = module.State("inhibiting", "idle is currently inhibited")

const (
	portalBusName    = "org.freedesktop.portal.Desktop"
	portalObjectPath = "/org/freedesktop/portal/desktop"
	ifaceInhibit     = "org.freedesktop.portal.Inhibit"
	ifaceRequest     = "org.freedesktop.portal.Request"
	flagIdle         = 8
)

type idleModule struct {
	ctx        *module.Ctx[module.None]
	bus        *dbus.Conn
	handle     dbus.ObjectPath
	inhibiting bool
}

func (m *idleModule) Init(ctx *module.Ctx[module.None]) error {
	m.ctx = ctx
	bus, err := dbus.SessionBus()
	if err != nil {
		return fmt.Errorf("session bus: %w", err)
	}
	m.bus = bus
	return nil
}

func (m *idleModule) toggle(module.VerbArgs) error {
	if m.inhibiting {
		if err := m.closeRequest(); err != nil {
			return err
		}
	} else {
		if err := m.inhibitIdle(); err != nil {
			return err
		}
	}
	m.inhibiting = !m.inhibiting
	inhibiting.Set(m.ctx, m.inhibiting)
	return nil
}

func (m *idleModule) Stop(ctx *module.Ctx[module.None]) {
	if m.inhibiting {
		if err := m.closeRequest(); err != nil {
			ctx.Log("releasing idle inhibition: %v", err)
		}
	}
}

func (m *idleModule) inhibitIdle() error {
	obj := m.bus.Object(portalBusName, dbus.ObjectPath(portalObjectPath))
	call := obj.Call(ifaceInhibit+".Inhibit", 0, "", uint32(flagIdle), map[string]dbus.Variant{})
	if call.Err != nil {
		return fmt.Errorf("inhibit call failed: %w", call.Err)
	}
	var handle dbus.ObjectPath
	if err := call.Store(&handle); err != nil {
		return fmt.Errorf("parse inhibit handle: %w", err)
	}
	m.handle = handle
	return nil
}

func (m *idleModule) closeRequest() error {
	req := m.bus.Object(portalBusName, m.handle)
	if call := req.Call(ifaceRequest+".Close", 0); call.Err != nil {
		return fmt.Errorf("remove inhibition: %w", call.Err)
	}
	return nil
}

func (m *idleModule) Render(w *module.Writer[module.None]) {
	w.Text(module.None{})
}
