// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package sessioncontrols

import (
	"errors"
	"testing"

	"github.com/godbus/dbus/v5"
)

type fakeManager struct {
	dbus.BusObject
	id string
}

func (f *fakeManager) Call(method string, _ dbus.Flags, args ...any) *dbus.Call {
	if method != "org.freedesktop.login1.Manager.GetSession" {
		return &dbus.Call{Err: errors.New(method)}
	}
	f.id = args[0].(string)
	return &dbus.Call{Body: []any{dbus.ObjectPath("/session/" + f.id)}}
}

func TestOwnSession(t *testing.T) {
	for env, want := range map[string]string{"": "auto", "3": "3"} {
		t.Setenv("XDG_SESSION_ID", env)
		f := &fakeManager{}
		if path, err := ownSession(f); err != nil || f.id != want || path != dbus.ObjectPath("/session/"+want) {
			t.Errorf("%q: asked for %q, got %v, %v", env, f.id, path, err)
		}
	}
}
