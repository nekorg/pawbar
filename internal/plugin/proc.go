// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	osexec "os/exec"
	"sync"
	"syscall"
	"time"
)

const (
	maxLine   = 1 << 20
	maxStderr = 4 << 10
	// a plugin that never reads fills this, and then loses messages
	sendQueue = 256
	killAfter = 2 * time.Second
	// how long output may still trickle in once the program is gone
	drainFor = 500 * time.Millisecond
)

// proc is one run of a plugin's program, in its own process group.
type proc struct {
	cmd   *osexec.Cmd
	stdin *os.File
	out   chan []byte
	ev    procEvents

	stopOnce sync.Once
	stopping chan struct{}
	exited   chan struct{}
	// done closes when nothing more will be reported
	done chan struct{}

	mu     sync.Mutex
	reaped bool
	reason error
	full   bool
}

// procEvents are called from the proc's own goroutines. exit is last.
type procEvents struct {
	sent   func(line []byte)
	line   func(line []byte)
	stderr func(line string)
	note   func(format string, args ...any)
	exit   func(err error, lived time.Duration)
}

func startProc(m *Manifest, ev procEvents) (*proc, error) {
	cmd := m.argv().Cmd()
	cmd.Dir = m.Dir
	// menus are kitty, whatever the bar was started from
	cmd.Env = append(os.Environ(), "TERM=xterm-kitty", "COLORTERM=truecolor")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	// plain pipes and not cmd.StdoutPipe: Wait would close those under the
	// readers and lose the last lines
	var files []*os.File
	pipe := func() (r, w *os.File, err error) {
		if r, w, err = os.Pipe(); err == nil {
			files = append(files, r, w)
		}
		return r, w, err
	}
	inR, inW, err1 := pipe()
	outR, outW, err2 := pipe()
	errR, errW, err3 := pipe()
	err := errors.Join(err1, err2, err3)
	if err == nil {
		cmd.Stdin, cmd.Stdout, cmd.Stderr = inR, outW, errW
		err = cmd.Start()
	}
	if err != nil {
		for _, f := range files {
			_ = f.Close()
		}
		return nil, err
	}
	_, _, _ = inR.Close(), outW.Close(), errW.Close()

	p := &proc{
		cmd: cmd, stdin: inW, ev: ev,
		out:      make(chan []byte, sendQueue),
		stopping: make(chan struct{}),
		exited:   make(chan struct{}),
		done:     make(chan struct{}),
	}
	start := time.Now()
	var readers sync.WaitGroup
	readers.Go(func() { p.readStdout(outR) })
	readers.Go(func() { p.readStderr(errR) })
	go p.write()
	go p.reap()
	go func() {
		err := cmd.Wait()
		lived := time.Since(start)
		// a shell dies of the SIGTERM right away, and the program it
		// started may still be cleaning up
		p.awaitGroup()
		// whatever it left running goes with it
		p.signal(syscall.SIGKILL)
		p.mu.Lock()
		p.reaped = true
		if p.reason != nil {
			err = p.reason
		}
		p.mu.Unlock()
		close(p.exited)
		_ = p.stdin.Close()

		drained := make(chan struct{})
		go func() { readers.Wait(); close(drained) }()
		select {
		case <-drained:
		case <-time.After(drainFor):
		}
		_, _ = outR.Close(), errR.Close()
		<-drained
		ev.exit(err, lived)
		close(p.done)
	}()
	return p, nil
}

// send queues a message. It never blocks: a plugin is free not to read.
func (p *proc) send(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		go p.ev.note("cannot send %T: %v", v, err)
		return
	}
	select {
	case p.out <- append(b, '\n'):
	default:
		p.mu.Lock()
		first := !p.full
		p.full = true
		p.mu.Unlock()
		if first {
			// not from here, the sender holds the lock a note takes
			go p.ev.note("not reading its stdin, dropping messages to it")
		}
	}
}

func (p *proc) write() {
	for {
		select {
		case b := <-p.out:
			if _, err := p.stdin.Write(b); err != nil {
				// closed its end, which it may. keep emptying the queue
				p.drop()
				return
			}
			if p.ev.sent != nil {
				p.ev.sent(b[:len(b)-1])
			}
		case <-p.stopping:
			return
		case <-p.exited:
			return
		}
	}
}

func (p *proc) drop() {
	for {
		select {
		case <-p.out:
		case <-p.stopping:
			return
		case <-p.exited:
			return
		}
	}
}

func (p *proc) readStdout(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 4096), maxLine)
	for sc.Scan() {
		p.ev.line(sc.Bytes())
	}
	if errors.Is(sc.Err(), bufio.ErrTooLong) {
		p.fail(fmt.Errorf("sent a line over %d MiB", maxLine>>20))
		_, _ = io.Copy(io.Discard, r)
	}
}

func (p *proc) readStderr(r io.Reader) {
	br := bufio.NewReaderSize(r, maxStderr)
	for {
		line, long, err := br.ReadLine()
		if err != nil {
			return
		}
		p.ev.stderr(string(line))
		for long && err == nil {
			_, long, err = br.ReadLine()
		}
	}
}

// fail stops the plugin with err as the reason it exited.
func (p *proc) fail(err error) {
	p.mu.Lock()
	if p.reason == nil {
		p.reason = err
	}
	p.mu.Unlock()
	p.stop()
}

// kill is fail without the time to clean up, for a plugin that takes
// something down with it.
func (p *proc) kill(err error) {
	p.fail(err)
	p.signal(syscall.SIGKILL)
}

// stop asks the plugin to exit: stdin closes, SIGTERM, and SIGKILL when it
// takes too long. It does not wait, done says when it is gone.
func (p *proc) stop() { p.stopOnce.Do(func() { close(p.stopping) }) }

func (p *proc) reap() {
	select {
	case <-p.exited:
		return
	case <-p.stopping:
	}
	_ = p.stdin.Close()
	p.signal(syscall.SIGTERM)
	select {
	case <-p.exited:
	case <-time.After(killAfter):
		p.ev.note("did not exit in %v, killing it", killAfter)
		p.signal(syscall.SIGKILL)
	}
}

// awaitGroup gives a plugin that was asked to stop until reap's SIGKILL.
func (p *proc) awaitGroup() {
	select {
	case <-p.stopping:
	default:
		return
	}
	for syscall.Kill(-p.cmd.Process.Pid, 0) == nil {
		time.Sleep(5 * time.Millisecond)
	}
}

func (p *proc) signal(sig syscall.Signal) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.reaped {
		_ = syscall.Kill(-p.cmd.Process.Pid, sig)
	}
}
