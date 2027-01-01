// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package exec

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	osexec "os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/nekorg/pawbar/internal/module"
)

const (
	maxOutput = 64 << 10
	killAfter = 2 * time.Second
)

// event is one thing a run reports back: a line of output, its end, or both
type event struct {
	gen     int
	line    string
	hasLine bool
	done    bool
	code    int
	err     error
	lived   time.Duration
}

var errTimeout = errors.New("timed out")

// run starts c in its own process group and reports through emit until
// it ends. stream sends every stdout line, otherwise the last non-empty one
// rides along with the end. cancelling ctx sends the group SIGTERM, then
// SIGKILL if it lingers
func run(ctx context.Context, c module.Command, stream bool, emit func(event), logf func(string, ...any)) {
	start := time.Now()
	cmd := c.Cmd()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		emit(event{done: true, code: -1, err: err})
		return
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		emit(event{done: true, code: -1, err: err})
		return
	}
	if err := cmd.Start(); err != nil {
		emit(event{done: true, code: -1, err: err})
		return
	}
	pgid := cmd.Process.Pid

	var mu sync.Mutex
	reaped := false
	kill := func(sig syscall.Signal) {
		mu.Lock()
		defer mu.Unlock()
		if !reaped {
			_ = syscall.Kill(-pgid, sig)
		}
	}
	stop := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			kill(syscall.SIGTERM)
			t := time.NewTimer(killAfter)
			defer t.Stop()
			select {
			case <-t.C:
				kill(syscall.SIGKILL)
			case <-stop:
			}
		case <-stop:
		}
	}()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 4096), maxOutput)
		for sc.Scan() {
			logf("stderr: %.300s", sc.Text())
		}
		_, _ = io.Copy(io.Discard, stderr)
	}()

	var last string
	if stream {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 4096), maxOutput)
		for sc.Scan() {
			emit(event{line: string(bytes.TrimRight(sc.Bytes(), "\r")), hasLine: true})
		}
		if sc.Err() != nil {
			logf("stdout: %v", sc.Err())
		}
	} else {
		buf, _ := io.ReadAll(io.LimitReader(stdout, maxOutput))
		last = lastLine(buf)
	}
	// past the cap, or a line too long: keep the pipe drained so the
	// command doesn't block on write
	_, _ = io.Copy(io.Discard, stdout)
	wg.Wait()

	err = cmd.Wait()
	mu.Lock()
	reaped = true
	mu.Unlock()
	close(stop)

	ev := event{done: true, lived: time.Since(start)}
	if !stream {
		ev.line, ev.hasLine = last, true
	}
	var exit *osexec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		ev.code, ev.err = -1, errTimeout
	case errors.As(err, &exit):
		ev.code = exit.ExitCode()
		if ev.code < 0 {
			ev.err = err
		}
	case err != nil:
		ev.code, ev.err = -1, err
	}
	emit(ev)
}

func lastLine(b []byte) string {
	for {
		i := bytes.LastIndexByte(b, '\n')
		line := bytes.TrimRight(b[i+1:], "\r")
		if len(bytes.TrimSpace(line)) > 0 {
			return string(line)
		}
		if i < 0 {
			return ""
		}
		b = b[:i]
	}
}
