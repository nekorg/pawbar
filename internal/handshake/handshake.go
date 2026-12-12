// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package handshake carries what a harness (pawbar dev preview) tells the
// pawbar it spawns. It travels as one json env var and is not a user knob.
package handshake

import (
	"encoding/json"
	"os"
	"sync"
)

// Env is the variable the handshake travels in.
const Env = "_PAWBAR_HARNESS"

type Handshake struct {
	// SessionKey replaces the compositor-derived session key, so runtime
	// paths and the lock don't collide with the user's own bar
	SessionKey string `json:"session_key,omitempty"`
	// Fixture is a fixture yaml path or "default"
	Fixture string `json:"fixture,omitempty"`
	// Control is the preview control socket
	Control string `json:"control,omitempty"`
}

// Environ returns h as a KEY=VALUE entry for exec.Cmd.Env.
func (h Handshake) Environ() string {
	b, _ := json.Marshal(h)
	return Env + "=" + string(b)
}

var (
	once sync.Once
	cur  Handshake
	err  error
)

// Get returns the handshake this process was started with, zero when none.
func Get() (Handshake, error) {
	once.Do(func() {
		if v := os.Getenv(Env); v != "" {
			err = json.Unmarshal([]byte(v), &cur)
		}
	})
	return cur, err
}
