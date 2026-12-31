// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package awake

import (
	_ "embed"
	"fmt"

	"github.com/godbus/dbus/v5"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/services/bus"
)

//go:embed awake.yaml
var defaults []byte

func init() {
	module.Define(func() *idleModule { return &idleModule{} }, module.Def{
		Name:     "awake",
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
	conn       *dbus.Conn
	handle     dbus.ObjectPath
	inhibiting bool
}

func (m *idleModule) Init(ctx *module.Ctx[module.None]) error {
	m.ctx = ctx
	conn, err := bus.Session()
	if err != nil {
		return err
	}
	m.conn = conn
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
	if m.conn != nil {
		_ = m.conn.Close()
	}
}

func (m *idleModule) inhibitIdle() error {
	obj := m.conn.Object(portalBusName, dbus.ObjectPath(portalObjectPath))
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
	req := m.conn.Object(portalBusName, m.handle)
	if call := req.Call(ifaceRequest+".Close", 0); call.Err != nil {
		return fmt.Errorf("remove inhibition: %w", call.Err)
	}
	return nil
}

func (m *idleModule) Render(w *module.Writer[module.None]) {
	w.Text(module.None{})
}
