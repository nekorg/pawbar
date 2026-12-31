// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package power tells when the machine should go easy on the battery.
package power

import (
	"context"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/services/bus"
)

// When picks what counts as saving. Either one is enough.
type When struct {
	Battery bool // running on battery, says upower or else the kernel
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
// until ctx ends. Without upower it reads sysfs, a missing
// power-profiles-daemon is not saving.
func Watch(ctx context.Context, when When) <-chan bool {
	out := make(chan bool)
	go func() {
		defer close(out)
		conn, err := bus.System()
		if err != nil {
			logging.Log.Warn().Msgf("power: %v", err)
			conn = nil
		} else {
			defer func() { _ = conn.Close() }()
		}
		watch(ctx, conn, when, out)
	}()
	return out
}

// watch takes a nil conn when there is no system bus.
func watch(ctx context.Context, conn *dbus.Conn, when When, out chan<- bool) {
	var sources []source
	if when.Battery {
		sources = append(sources, battery)
	}
	if when.Saver {
		sources = append(sources, saver)
	}

	var sigs chan *dbus.Signal
	if conn != nil {
		sigs = make(chan *dbus.Signal, 16)
		conn.Signal(sigs)
		subscribe(conn, sources)
	}

	on := make([]bool, len(sources))
	var k *kernel // set while upower is missing
	var events <-chan struct{}
	var ticks <-chan time.Time
	defer func() {
		if k != nil {
			k.stop()
		}
	}()
	// set takes a daemon's answer, ok false when there was none
	set := func(i int, v, ok bool) {
		on[i] = v
		if sources[i] != battery {
			return
		}
		switch {
		case !ok && k == nil:
			logging.Log.Debug().Msg("power: no upower, reading sysfs")
			k = watchKernel()
			events, ticks = k.events, k.ticker.C
		case ok && k != nil:
			k.stop()
			k, events, ticks = nil, nil, nil
		}
		if !ok {
			on[i] = onBattery()
		}
	}
	read := func(i int) {
		v, ok := sources[i].read(ctx, conn)
		set(i, v, ok)
	}
	readAll := func() {
		for i := range sources {
			read(i)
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
		case <-events:
			set(0, false, false) // battery comes first
		case <-ticks:
			set(0, false, false)
		case sig, ok := <-sigs:
			if !ok {
				conn, sigs = nil, nil
				readAll()
				continue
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
						read(i)
					}
				}
			case ownerChanged:
				if len(sig.Body) != 3 {
					continue
				}
				for i, s := range sources {
					switch {
					case sig.Body[0] != s.name:
					case sig.Body[2] == "":
						// asking a daemon that left would start it again
						set(i, false, false)
					default:
						read(i)
					}
				}
			}
		}
	}
}

func subscribe(conn *dbus.Conn, sources []source) {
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
}

// read asks the daemon, ok is false when it did not answer.
func (s source) read(ctx context.Context, conn *dbus.Conn) (saving, ok bool) {
	if conn == nil {
		return false, false
	}
	var v dbus.Variant
	err := conn.Object(s.name, s.path).CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, s.name, s.prop).Store(&v)
	if err != nil {
		logging.Log.Debug().Msgf("power: %s: %v", s.prop, err)
		return false, false
	}
	return v.Value() == s.want, true
}
