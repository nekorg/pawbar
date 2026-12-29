// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package bar

import (
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"fmt"
	"io"
	"strings"
)

// docs/public/pawbar.svg at 256px, the size kitty recommends
//
//go:embed pawbar.png
var notifyIcon []byte

var notifyIconID = rand.Text()

// notify has kitty send a desktop notification.
func (l *barLoop) notify(text string) {
	l.notifyMu.Lock()
	defer l.notifyMu.Unlock()
	var icon []byte
	if !l.iconSent { // kitty keeps it from then on
		icon, l.iconSent = notifyIcon, true
	}
	if _, err := io.WriteString(l.vx.ControlWriter(), notifySeq(rand.Text(), text, icon)); err != nil {
		l.log.Error().Msgf("notify: %v", err)
	}
}

// notifySeq is a notification as OSC 99. One with the id of another would
// replace it.
func notifySeq(id, text string, icon []byte) string {
	b64 := base64.StdEncoding.EncodeToString
	var b strings.Builder
	put := func(kind string, data []byte) {
		for len(data) > 0 {
			n := min(len(data), 2048) // the most it takes at once
			fmt.Fprintf(&b, "\x1b]99;i=%s:d=0:e=1:p=%s;%s\x1b\\", id, kind, b64(data[:n]))
			data = data[n:]
		}
	}
	// clicking one would focus the bar, a=-focus stops that
	fmt.Fprintf(&b, "\x1b]99;i=%s:d=0:a=-focus:f=%s:g=%s;\x1b\\", id, b64([]byte("pawbar")), notifyIconID)
	put("icon", icon)
	put("title", []byte(text))
	fmt.Fprintf(&b, "\x1b]99;i=%s;\x1b\\", id)
	return b.String()
}
