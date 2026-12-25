// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package effects

import "sync"

// pause is process wide, like the power state it follows
var pause = struct {
	sync.Mutex
	on      bool
	changed chan struct{}
}{changed: make(chan struct{})}

// SetPaused holds every Animated effect at its first frame, or lets them go.
func SetPaused(on bool) {
	pause.Lock()
	defer pause.Unlock()
	if pause.on == on {
		return
	}
	pause.on = on
	close(pause.changed)
	pause.changed = make(chan struct{})
}

func Paused() bool {
	pause.Lock()
	defer pause.Unlock()
	return pause.on
}

// PauseChanged is closed by the next change. Whoever draws effects has to
// draw again then.
func PauseChanged() <-chan struct{} {
	pause.Lock()
	defer pause.Unlock()
	return pause.changed
}
