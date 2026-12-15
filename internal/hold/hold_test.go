// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package hold

import (
	"os"
	"os/exec"
	"path/filepath"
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

// run outside kitty: no tty on stdin, so it announces nothing, and it must
// still name itself and sit until a signal it does not ignore
func TestImageRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pawbar-hold")
	if err := os.WriteFile(path, image, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(path)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }()
	time.Sleep(50 * time.Millisecond)
	comm, err := os.ReadFile("/proc/" + strconv.Itoa(cmd.Process.Pid) + "/comm")
	if err != nil || strings.TrimSpace(string(comm)) != "pawbar-hold" {
		t.Fatalf("comm %q %v", comm, err)
	}
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTSTP} {
		_ = cmd.Process.Signal(sig)
	}
	time.Sleep(50 * time.Millisecond)
	// a zombie or a stopped process would both be a failure here
	stat, _ := os.ReadFile("/proc/" + strconv.Itoa(cmd.Process.Pid) + "/stat")
	if f := strings.Fields(string(stat)); len(f) < 3 || f[2] != "S" {
		t.Fatalf("after ^C ^\\ ^Z the holder is %q, want sleeping", f)
	}
	_ = cmd.Process.Signal(syscall.SIGHUP)
	if err := cmd.Wait(); err == nil || !strings.Contains(err.Error(), "hangup") {
		t.Fatalf("SIGHUP: %v", err)
	}
}
