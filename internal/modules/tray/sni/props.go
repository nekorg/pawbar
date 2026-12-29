// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package sni

import (
	"sync"

	"github.com/godbus/dbus/v5"
)

const ifaceProps = "org.freedesktop.DBus.Properties"

var (
	errIfaceNotFound = dbus.NewError(ifaceProps+".Error.InterfaceNotFound", nil)
	errPropNotFound  = dbus.NewError(ifaceProps+".Error.PropertyNotFound", nil)
	errReadOnly      = dbus.NewError(ifaceProps+".Error.ReadOnly", nil)
)

// watcherProps serves the watcher's read-only properties. godbus/prop would do
// this, but prop.Export goes through conn.Export, whose reflect method lookup
// turns off the linker's dead method elimination for the whole binary.
type watcherProps struct {
	conn *dbus.Conn
	mu   sync.RWMutex
	vals map[string]any
	emit map[string]bool
}

func exportWatcherProps(conn *dbus.Conn, vals map[string]any, emit map[string]bool) (*watcherProps, error) {
	p := &watcherProps{conn: conn, vals: vals, emit: emit}
	err := conn.ExportMethodTable(map[string]any{
		"Get":    p.Get,
		"GetAll": p.GetAll,
		"Set":    p.Set,
	}, pathWatcher, ifaceProps)
	return p, err
}

func (p *watcherProps) Get(iface, name string) (dbus.Variant, *dbus.Error) {
	if iface != ifaceWatcher {
		return dbus.Variant{}, errIfaceNotFound
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	v, ok := p.vals[name]
	if !ok {
		return dbus.Variant{}, errPropNotFound
	}
	return dbus.MakeVariant(v), nil
}

func (p *watcherProps) GetAll(iface string) (map[string]dbus.Variant, *dbus.Error) {
	if iface != ifaceWatcher {
		return nil, errIfaceNotFound
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make(map[string]dbus.Variant, len(p.vals))
	for k, v := range p.vals {
		out[k] = dbus.MakeVariant(v)
	}
	return out, nil
}

func (p *watcherProps) Set(iface, name string, _ dbus.Variant) *dbus.Error {
	if iface != ifaceWatcher {
		return errIfaceNotFound
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if _, ok := p.vals[name]; !ok {
		return errPropNotFound
	}
	return errReadOnly
}

// set stores a value and, for emitting properties, announces it even when
// unchanged, same as prop.SetMust did.
func (p *watcherProps) set(name string, v any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.vals[name] = v
	if p.emit[name] {
		_ = p.conn.Emit(pathWatcher, ifaceProps+".PropertiesChanged",
			ifaceWatcher, map[string]dbus.Variant{name: dbus.MakeVariant(v)}, []string{})
	}
}

// exportIntrospect serves a fixed introspection document at path.
func exportIntrospect(conn *dbus.Conn, path dbus.ObjectPath, xml string) error {
	return conn.ExportMethodTable(map[string]any{
		"Introspect": func() (string, *dbus.Error) { return xml, nil },
	}, path, "org.freedesktop.DBus.Introspectable")
}
