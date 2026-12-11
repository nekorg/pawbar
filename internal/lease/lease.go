// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package lease is the CBOR protocol a bar speaks to the supervisor to get
// a menu panel.
//
// Panels are pooled by the supervisor, not by the bars: kitty pins a panel
// to its output at creation, so a warm spare only ever serves the monitor it
// was warmed on, and there is only one mouse cursor to open menus with. Bars
// therefore report where the pointer is and ask for a panel when clicked;
// which output to keep spares on is the supervisor's call.
package lease

import (
	"net"
	"os"
	"sync"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/nekorg/pawbar/internal/session"
)

// SocketPath is where the supervisor listens.
func SocketPath() string { return session.RuntimePath("sock") }

type MsgType int

const (
	// bar -> supervisor
	MsgHello   MsgType = iota // which bar this connection is
	MsgPointer                // the pointer entered (On) or left this bar
	MsgAcquire                // give me a panel on my output
	MsgRelease                // done with lease ID, reclaim it (Warm: it parked itself)

	// supervisor -> bar
	MsgGranted // lease ID is yours; attach its wire at Path
	MsgDenied  // no panel: Err says why

	// bar -> supervisor
	MsgMenu // this bar has a menu that closes on outside clicks (On) or no longer does

	// both ways. from a bar: it was clicked, close menus on the other bars.
	// from the supervisor: close yours.
	MsgDismiss

	// supervisor -> bar: promote to overlay (On) or drop back to bottom
	MsgReveal

	// supervisor -> bar: this output has a fullscreen window (On)
	MsgFullscreen

	// supervisor -> bar: async shader pipeline is ready at Path
	MsgShaders
)

type Msg struct {
	Type   MsgType
	ID     uint64 `cbor:",omitempty"` // lease id (MsgGranted, MsgRelease)
	Output string `cbor:",omitempty"` // this bar's monitor (MsgHello)
	Path   string `cbor:",omitempty"` // katnip stream to attach (MsgGranted)
	Err    string `cbor:",omitempty"` // MsgDenied
	On     bool    `cbor:",omitempty"` // MsgPointer, MsgMenu, MsgReveal, MsgFullscreen
	Warm   bool    `cbor:",omitempty"` // MsgRelease: the panel parked itself and can be reused
	Origin float64 `cbor:",omitempty"` // MsgReveal: normalized 0..1 cursor x on the top strip
	Snap   bool    `cbor:",omitempty"` // MsgReveal: skip hide animation (fullscreen exited or disabled)
}

// acquireTimeout bounds a bar's wait for a panel. A warm spare answers in
// microseconds; a miss costs a kitty spawn, and past that the supervisor is
// in trouble and the bar is better off failing the click than hanging.
const acquireTimeout = 6 * time.Second

// Client is a bar's connection to the supervisor. One request is in flight
// at a time: menus open one at a time anyway.
type Client struct {
	encMu sync.Mutex
	enc   *cbor.Encoder
	conn  net.Conn

	// acqMu keeps one acquire in flight. mu guards pending, the reply slot
	// that acquire is waiting on, and dead.
	acqMu   sync.Mutex
	mu      sync.Mutex
	pending chan Msg
	dead    bool

	onDismiss    func()
	onReveal     func(on bool, origin float64, snap bool)
	onFullscreen func(on bool)
	onShaders    func(dir string)
}

// Dial connects and announces which bar this is. onDismiss runs on the
// reader goroutine whenever the supervisor says to close this bar's menu, so
// it must not block.
func Dial(output string, onDismiss func()) (*Client, error) {
	conn, err := net.Dial("unix", SocketPath())
	if err != nil {
		return nil, err
	}
	c := &Client{conn: conn, enc: cbor.NewEncoder(conn), onDismiss: onDismiss}
	if err := c.send(Msg{Type: MsgHello, Output: output}); err != nil {
		conn.Close()
		return nil, err
	}
	go c.read()
	return c, nil
}

// OnReveal sets the callback invoked on the reader goroutine when the
// supervisor asks this bar to move between bottom and overlay layers.
func (c *Client) OnReveal(fn func(on bool, origin float64, snap bool)) {
	c.mu.Lock()
	c.onReveal = fn
	c.mu.Unlock()
}

// OnFullscreen sets the callback invoked on the reader goroutine when the
// supervisor reports whether this bar's output has a fullscreen window.
func (c *Client) OnFullscreen(fn func(on bool)) {
	c.mu.Lock()
	c.onFullscreen = fn
	c.mu.Unlock()
}

// OnShaders sets the callback invoked on the reader goroutine when the
// supervisor finishes compiling async shaders and loads them into kitty.
func (c *Client) OnShaders(fn func(dir string)) {
	c.mu.Lock()
	c.onShaders = fn
	c.mu.Unlock()
}

func (c *Client) send(m Msg) error {
	c.encMu.Lock()
	defer c.encMu.Unlock()
	return c.enc.Encode(m)
}

// read is the only reader of the connection: replies go to whoever is
// acquiring, dismissals to the callback.
func (c *Client) read() {
	dec := cbor.NewDecoder(c.conn)
	for {
		var m Msg
		if err := dec.Decode(&m); err != nil {
			c.mu.Lock()
			c.dead = true
			if c.pending != nil {
				close(c.pending)
				c.pending = nil
			}
			c.mu.Unlock()
			return
		}
		switch m.Type {
		case MsgGranted, MsgDenied:
			c.mu.Lock()
			ch := c.pending
			c.pending = nil
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			} else if m.Type == MsgGranted {
				// the acquire that asked for this gave up waiting. the panel
				// never got touched, so it goes back warm.
				c.Release(m.ID, true)
			}
		case MsgDismiss:
			if c.onDismiss != nil {
				c.onDismiss()
			}
		case MsgReveal:
			c.mu.Lock()
			fn := c.onReveal
			c.mu.Unlock()
			if fn != nil {
				fn(m.On, m.Origin, m.Snap)
			}
		case MsgFullscreen:
			c.mu.Lock()
			fn := c.onFullscreen
			c.mu.Unlock()
			if fn != nil {
				fn(m.On)
			}
		case MsgShaders:
			c.mu.Lock()
			fn := c.onShaders
			c.mu.Unlock()
			if fn != nil {
				fn(m.Path)
			}
		}
	}
}

// Pointer reports that the pointer entered or left this bar, which is how
// the supervisor decides where to keep the spares.
func (c *Client) Pointer(on bool) error { return c.send(Msg{Type: MsgPointer, On: on}) }

// Menu reports whether this bar has a menu open that outside clicks close.
func (c *Client) Menu(on bool) error { return c.send(Msg{Type: MsgMenu, On: on}) }

// Dismiss reports a click on this bar, which closes menus on every other bar.
func (c *Client) Dismiss() error { return c.send(Msg{Type: MsgDismiss}) }

// Release hands a leased panel back. warm says the panel answered MsgClose by
// parking itself, so the supervisor can put it straight back in the pool;
// without it the panel is in an unknown state and gets killed.
func (c *Client) Release(id uint64, warm bool) error {
	return c.send(Msg{Type: MsgRelease, ID: id, Warm: warm})
}

// Acquire leases a panel for this bar's output and returns its id and the
// katnip stream path to attach to.
func (c *Client) Acquire() (uint64, string, error) {
	c.acqMu.Lock()
	defer c.acqMu.Unlock()

	ch := make(chan Msg, 1)
	c.mu.Lock()
	if c.dead {
		c.mu.Unlock()
		return 0, "", net.ErrClosed
	}
	c.pending = ch
	c.mu.Unlock()

	if err := c.send(Msg{Type: MsgAcquire}); err != nil {
		c.abandon(ch)
		return 0, "", err
	}

	t := time.NewTimer(acquireTimeout)
	defer t.Stop()
	select {
	case m, ok := <-ch:
		if !ok {
			return 0, "", net.ErrClosed
		}
		if m.Type != MsgGranted {
			return 0, "", &Error{m.Err}
		}
		return m.ID, m.Path, nil
	case <-t.C:
		c.abandon(ch)
		return 0, "", os.ErrDeadlineExceeded
	}
}

// abandon stops waiting on ch, so a late grant is handed straight back.
func (c *Client) abandon(ch chan Msg) {
	c.mu.Lock()
	if c.pending == ch {
		c.pending = nil
	}
	c.mu.Unlock()
	// the reader may have taken the slot just before we cleared it
	select {
	case m, ok := <-ch:
		if ok && m.Type == MsgGranted {
			c.Release(m.ID, true)
		}
	default:
	}
}

func (c *Client) Close() error { return c.conn.Close() }

// Error is a refusal from the supervisor.
type Error struct{ Msg string }

func (e *Error) Error() string {
	if e.Msg == "" {
		return "no panel available"
	}
	return e.Msg
}

// Listen opens the supervisor's socket, replacing a stale one left by a
// pawbar that died. Safe because the caller holds the session lock: nothing
// else may be listening.
func Listen() (net.Listener, error) {
	path := SocketPath()
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	os.Chmod(path, 0o600)
	return l, nil
}
