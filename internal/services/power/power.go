// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package power tells when the machine should go easy on the battery.
package power

import (
	"context"

	"github.com/godbus/dbus/v5"
	"github.com/nekorg/pawbar/internal/logging"
)

// When picks what counts as saving. Either one is enough.
type When struct {
	Battery bool // running on battery, says upower
	Saver   bool // the power-saver profile, says power-profiles-daemon
}

// source is one property on the bus and the value that means saving.
type source struct {
	name, prop string // the interface has the bus name
	path       dbus.ObjectPath
	want       any
}

var (
	battery = source{"org.freedesktop.UPower", "OnBattery", "/org/freedesktop/UPower", true}
	saver   = source{"org.freedesktop.UPower.PowerProfiles", "ActiveProfile", "/org/freedesktop/UPower/PowerProfiles", "power-saver"}
)

const (
	propsChanged = "org.freedesktop.DBus.Properties.PropertiesChanged"
	ownerChanged = "org.freedesktop.DBus.NameOwnerChanged"
	sleepChanged = "org.freedesktop.login1.Manager.PrepareForSleep"
)

// Watch reports whether the machine is saving, now and after each change,
// until ctx ends. A daemon that is not there is not saving.
func Watch(ctx context.Context, when When) <-chan bool {
	out := make(chan bool)
	go func() {
		defer close(out)
		conn, err := dbus.ConnectSystemBus()
		if err != nil {
			logging.Log.Warn().Msgf("power: system bus: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		watch(ctx, conn, when, out)
	}()
	return out
}

func watch(ctx context.Context, conn *dbus.Conn, when When, out chan<- bool) {
	var sources []source
	if when.Battery {
		sources = append(sources, battery)
	}
	if when.Saver {
		sources = append(sources, saver)
	}

	sigs := make(chan *dbus.Signal, 16)
	conn.Signal(sigs)
	rules := []string{"type='signal',sender='org.freedesktop.login1',interface='org.freedesktop.login1.Manager',member='PrepareForSleep'"}
	for _, s := range sources {
		rules = append(rules,
			"type='signal',sender='"+s.name+"',path='"+string(s.path)+"',interface='org.freedesktop.DBus.Properties',member='PropertiesChanged'",
			"type='signal',sender='org.freedesktop.DBus',interface='org.freedesktop.DBus',member='NameOwnerChanged',arg0='"+s.name+"'")
	}
	for _, r := range rules {
		if err := conn.BusObject().Call("org.freedesktop.DBus.AddMatch", 0, r).Err; err != nil {
			logging.Log.Warn().Msgf("power: watch: %v", err)
		}
	}

	on := make([]bool, len(sources))
	readAll := func() {
		for i, s := range sources {
			on[i] = s.read(ctx, conn)
		}
	}
	readAll()

	first, last := true, false
	for {
		now := false
		for _, v := range on {
			now = now || v
		}
		if first || now != last {
			first, last = false, now
			select {
			case out <- now:
			case <-ctx.Done():
				return
			}
		}

		select {
		case <-ctx.Done():
			return
		case sig, ok := <-sigs:
			if !ok {
				// nobody will say when to resume, so do it now
				if last {
					select {
					case out <- false:
					case <-ctx.Done():
					}
				}
				return
			}
			switch sig.Name {
			case sleepChanged:
				// the plug can move while nobody is awake to say so
				if len(sig.Body) == 1 && sig.Body[0] == false {
					readAll()
				}
			case propsChanged:
				for i, s := range sources {
					if sig.Path == s.path {
						on[i] = s.read(ctx, conn)
					}
				}
			case ownerChanged:
				if len(sig.Body) != 3 {
					continue
				}
				for i, s := range sources {
					if sig.Body[0] == s.name {
						// asking a daemon that left would start it again
						on[i] = sig.Body[2] != "" && s.read(ctx, conn)
					}
				}
			}
		}
	}
}

func (s source) read(ctx context.Context, conn *dbus.Conn) bool {
	var v dbus.Variant
	err := conn.Object(s.name, s.path).CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, s.name, s.prop).Store(&v)
	if err != nil {
		logging.Log.Debug().Msgf("power: %s: %v", s.prop, err)
		return false
	}
	return v.Value() == s.want
}
