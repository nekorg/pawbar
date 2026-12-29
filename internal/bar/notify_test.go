// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package bar

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

func TestNotifySeq(t *testing.T) {
	// a control character in the text must not end the sequence early
	text := "a\x1b\\b" + strings.Repeat("ü", 1500)
	icon := bytes.Repeat([]byte{1, 2, 3}, 2000)
	got := map[string][]byte{}
	parts := strings.SplitAfter(notifySeq("x", text, icon), "\x1b\\")
	parts = parts[:len(parts)-1]
	for i, p := range parts {
		body := strings.TrimSuffix(strings.TrimPrefix(p, "\x1b]99;"), "\x1b\\")
		meta, data, _ := strings.Cut(body, ";")
		if strings.Contains(meta, "d=0") != (i < len(parts)-1) {
			t.Errorf("part %d: d=0 belongs on all but the last: %s", i, meta)
		}
		raw, err := base64.StdEncoding.DecodeString(data)
		if err != nil || len(raw) > 2048 {
			t.Errorf("part %d: %d bytes, %v", i, len(raw), err)
		}
		_, kind, _ := strings.Cut(meta, "p=")
		got[kind] = append(got[kind], raw...)
	}
	if string(got["title"]) != text {
		t.Error("the text didn't survive")
	}
	if !bytes.Equal(got["icon"], icon) {
		t.Error("the icon didn't survive")
	}
}
