// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package session

import (
	"encoding/json"
	"os"
	"sync"
)

// HandshakeEnv is the variable the handshake travels in.
const HandshakeEnv = "_PAWBAR_HARNESS"

// Handshake is what a harness (pawbar dev preview) tells the pawbar it
// spawns. It travels as one json env var and is not a user knob.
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
	return HandshakeEnv + "=" + string(b)
}

var (
	handshakeOnce sync.Once
	handshake     Handshake
	handshakeErr  error
)

// GetHandshake returns the handshake this process was started with, zero when none.
func GetHandshake() (Handshake, error) {
	handshakeOnce.Do(func() {
		if v := os.Getenv(HandshakeEnv); v != "" {
			handshakeErr = json.Unmarshal([]byte(v), &handshake)
		}
	})
	return handshake, handshakeErr
}
