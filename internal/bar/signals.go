// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package bar

import (
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/sys/unix"
)

func setupUserSignals() <-chan os.Signal {
	chSig := make(chan os.Signal, 2)
	signal.Notify(chSig, syscall.SIGUSR1, syscall.SIGUSR2)
	return chSig
}

// SignalName is the SIG name of s, empty when it has none.
func SignalName(s os.Signal) string {
	n, ok := s.(syscall.Signal)
	if !ok {
		return ""
	}
	return unix.SignalName(n)
}
