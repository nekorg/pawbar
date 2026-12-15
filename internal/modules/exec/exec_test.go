// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package exec

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/yamlx"
)

type collector struct {
	mu  sync.Mutex
	evs []event
	log []string
}

func (c *collector) emit(ev event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.evs = append(c.evs, ev)
}

func (c *collector) logf(f string, a ...any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.log = append(c.log, fmt.Sprintf(f, a...))
}

func sh(s string) []string { return []string{"sh", "-c", s} }

func TestIntervalLastLine(t *testing.T) {
	var c collector
	run(context.Background(), sh("printf 'one\\ntwo  \\n\\n\\n'; echo oops >&2"), false, c.emit, c.logf)
	if len(c.evs) != 1 {
		t.Fatalf("want one event, got %+v", c.evs)
	}
	ev := c.evs[0]
	if !ev.done || !ev.hasLine || ev.line != "two  " || ev.code != 0 || ev.err != nil {
		t.Errorf("got %+v", ev)
	}
	if len(c.log) != 1 || !strings.Contains(c.log[0], "oops") {
		t.Errorf("stderr not logged: %q", c.log)
	}
}

func TestExitCode(t *testing.T) {
	var c collector
	run(context.Background(), sh("echo half; exit 3"), false, c.emit, c.logf)
	if ev := c.evs[0]; ev.code != 3 || ev.line != "half" || ev.err != nil {
		t.Errorf("got %+v", ev)
	}
	c = collector{}
	run(context.Background(), []string{"/nonexistent/pawbar-test"}, false, c.emit, c.logf)
	if ev := c.evs[0]; !ev.done || ev.err == nil {
		t.Errorf("missing binary: %+v", ev)
	}
}

func TestStreamLines(t *testing.T) {
	var c collector
	run(context.Background(), sh("echo a; echo b; exit 1"), true, c.emit, c.logf)
	var lines []string
	for _, ev := range c.evs[:len(c.evs)-1] {
		lines = append(lines, ev.line)
	}
	if strings.Join(lines, ",") != "a,b" {
		t.Errorf("lines %q", lines)
	}
	if last := c.evs[len(c.evs)-1]; !last.done || last.hasLine || last.code != 1 {
		t.Errorf("end %+v", last)
	}
}

// a background child holding stdout must not wedge the run past its
// timeout, and must die with the group
func TestTimeoutKillsGroup(t *testing.T) {
	pidfile := filepath.Join(t.TempDir(), "pid")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	var c collector
	begin := time.Now()
	run(ctx, sh("sleep 30 & echo $! > "+pidfile+"; echo early; wait"), false, c.emit, c.logf)
	if took := time.Since(begin); took > killAfter+time.Second {
		t.Fatalf("took %v", took)
	}
	if ev := c.evs[0]; ev.err != errTimeout || ev.line != "early" {
		t.Errorf("got %+v", ev)
	}
	b, err := os.ReadFile(pidfile)
	if err != nil {
		t.Fatal(err)
	}
	var pid int
	for _, r := range strings.TrimSpace(string(b)) {
		pid = pid*10 + int(r-'0')
	}
	deadline := time.Now().Add(time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("child %d outlived the timeout", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestOutputCapped(t *testing.T) {
	var c collector
	run(context.Background(), sh("head -c 1000000 /dev/zero | tr '\\0' 'x'; echo; echo tail"), false, c.emit, c.logf)
	ev := c.evs[0]
	if ev.code != 0 || len(ev.line) > maxOutput {
		t.Errorf("code %d, line %d bytes", ev.code, len(ev.line))
	}
}

func TestCommandForms(t *testing.T) {
	cases := map[string][]string{
		`uptime -p | sed 's/up //'`: {"sh", "-c", "uptime -p | sed 's/up //'"},
		`[cat, /proc/loadavg]`:      {"cat", "/proc/loadavg"},
	}
	for src, want := range cases {
		n, err := yamlx.Parse([]byte("command: " + src))
		if err != nil {
			t.Fatal(err)
		}
		var c Command
		if err := c.UnmarshalYAML(yamlx.Sub(n, "command")); err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if strings.Join(c, "\x00") != strings.Join(want, "\x00") {
			t.Errorf("%s: got %q", src, c)
		}
	}
	for _, src := range []string{`""`, `"  "`, `[]`} {
		n, _ := yamlx.Parse([]byte("command: " + src))
		var c Command
		if c.UnmarshalYAML(yamlx.Sub(n, "command")) == nil {
			t.Errorf("%s: accepted", src)
		}
	}
}

func TestJSONFields(t *testing.T) {
	d, err := parseJSON(`{"text": "42%", "percentage": 42, "class": ["hot", "x"], "extra": true}`)
	if err != nil {
		t.Fatal(err)
	}
	if d["output"] != "42%" || d["percentage"] != 42.0 || d["extra"] != true || d["tooltip"] != "" || d["alt"] != "" {
		t.Errorf("got %v", d)
	}
	d, _ = parseJSON(`{"text": null}`)
	if d["output"] != "" {
		t.Errorf("null text: %v", d)
	}
	d, _ = parseJSON(``)
	if d["output"] != "" || d["percentage"] != 0 {
		t.Errorf("empty line: %v", d)
	}
	if _, err := parseJSON(`not json`); err == nil {
		t.Error("accepted garbage")
	}
	if _, err := parseJSON(`[1, 2]`); err == nil {
		t.Error("accepted an array")
	}
}
