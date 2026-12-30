// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package hold

import (
	"bytes"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestImageIsNative(t *testing.T) {
	if !Native(image) {
		t.Fatalf("embedded pawbar-hold is not an executable for this machine")
	}
	if Native([]byte("\x7fELF")) || Native(nil) {
		t.Fatal("short input reported native")
	}
}

// the holder reports its stdin path even outside kitty.
func TestImageRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pawbar-hold")
	if err := os.WriteFile(path, image, 0o700); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	cmd := exec.Command(path)
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }()
	time.Sleep(50 * time.Millisecond)
	ps := func(column string) string {
		// clean linux builders have no ps
		if stat, err := os.ReadFile("/proc/" + strconv.Itoa(cmd.Process.Pid) + "/stat"); err == nil {
			comm, state, _ := strings.Cut(string(stat[bytes.IndexByte(stat, '(')+1:]), ") ")
			return map[string]string{"comm": comm, "state": state[:1]}[column]
		}
		out, err := exec.Command("ps", "-o", column+"=", "-p", strconv.Itoa(cmd.Process.Pid)).Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	if comm := ps("comm"); comm != "pawbar-hold" {
		t.Fatalf("comm %q", comm)
	}
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTSTP} {
		_ = cmd.Process.Signal(sig)
	}
	time.Sleep(50 * time.Millisecond)
	// a zombie or a stopped process would both be a failure here
	if state := ps("state"); state == "" || strings.ContainsAny(state[:1], "ZT") {
		t.Fatalf("after ^C ^\\ ^Z the holder is %q, want sleeping", state)
	}
	_ = cmd.Process.Signal(syscall.SIGHUP)
	if err := cmd.Wait(); err == nil || !strings.Contains(err.Error(), "hangup") {
		t.Fatalf("SIGHUP: %v", err)
	}
	want := "\x1b[?25l\x1b]1337;SetUserVar=katnip_tty=" + base64.StdEncoding.EncodeToString([]byte(os.DevNull)) + "\a"
	if runtime.GOOS != "linux" {
		want = "" // ttyname only knows terminals there
	}
	if got := out.String(); got != want {
		t.Fatalf("startup sequence = %q, want %q", got, want)
	}
}
