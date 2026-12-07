// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/nekorg/katnip"
	"github.com/nekorg/pawbar/internal/lease"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/pkg/menus"
	"github.com/rs/zerolog"
)

// panelBroker serves the menu panels for every bar. Bars do not pool panels
// themselves: a panel is pinned to one output for its whole life, so the pool
// has to be spread across the monitors by intent, which only something that
// sees every bar can do.
type panelBroker struct {
	log      zerolog.Logger
	listener net.Listener
	broker   *menus.Broker
	catchers *menus.Catchers

	mu   sync.Mutex
	bars map[*barConn]struct{}
}

// barConn is one bar's connection. the session goroutine is not its only
// writer: a dismissal can come from any bar or from a catcher.
type barConn struct {
	mu     sync.Mutex
	enc    *cbor.Encoder
	output string
	// menu says the bar has a menu up that outside clicks close. guarded by
	// panelBroker.mu
	menu bool
}

func (c *barConn) send(m lease.Msg) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.enc.Encode(m)
}

// startBroker begins serving panels. A supervisor that cannot listen keeps
// running: bars fall back to spawning their own panels, which is slower but
// not broken.
//
// shared says panels live in one kitty instance, which the first bar has yet
// to start. The pool waits for it rather than spawning a process per spare,
// which is the thing the instance exists to avoid.
func startBroker(log zerolog.Logger, shared bool, pool menus.PoolSettings) *panelBroker {
	l, err := lease.Listen()
	if err != nil {
		log.Warn().Msgf("menus: cannot serve menu panels (%v); each bar will spawn its own", err)
		return nil
	}
	b := &panelBroker{log: log, listener: l, broker: menus.NewBroker(pool), bars: make(map[*barConn]struct{})}
	b.catchers = menus.NewCatchers(b.caught)
	logging.Go("supervisor.broker", b.serve)
	if shared {
		b.broker.Rehost(nil)
		b.catchers.Rehost(nil)
	}
	return b
}

// rehost points the pool and the catchers at a new shared instance, or at
// none: nil suspends them until there is an instance to put a panel in again.
// persist says the instance's pipeline uses kitty's persist texture, which
// catchers that covered their output keep at that size until recycled.
func (b *panelBroker) rehost(host *katnip.Host, persist bool) {
	if b == nil {
		return
	}
	if host == nil {
		b.catchers.SetRecycle(0)
		b.broker.Rehost(nil)
		b.catchers.Rehost(nil)
		return
	}
	var recycle time.Duration
	if persist {
		recycle = menus.RecycleAfter
	}
	b.catchers.SetRecycle(recycle)
	b.broker.Rehost(menus.Spawner(host))
	b.catchers.Rehost(menus.CatcherSpawner(host))
}

// setMenu records whether c has a menu up, and keeps the catchers on screen
// exactly while any bar does.
func (b *panelBroker) setMenu(c *barConn, on bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	c.menu = on
	up := false
	for bar := range b.bars {
		up = up || bar.menu
	}
	// under the lock, or two reports racing could show the older state last
	b.catchers.Show(up)
}

// dismiss closes the menus on every bar but from, which closed its own.
func (b *panelBroker) dismiss(from *barConn) {
	b.mu.Lock()
	var to []*barConn
	for bar := range b.bars {
		if bar != from && bar.menu {
			to = append(to, bar)
		}
	}
	b.mu.Unlock()
	for _, bar := range to {
		if err := bar.send(lease.Msg{Type: lease.MsgDismiss}); err != nil {
			b.log.Debug().Msgf("menus: dismissing on %s: %v", label(bar.output), err)
		}
	}
}

// caught is a click on a catcher. the catchers go now rather than when the
// bars report back, so a slow bar cannot leave the screen eating clicks.
func (b *panelBroker) caught() {
	b.catchers.Show(false)
	b.dismiss(nil)
}

func (b *panelBroker) serve() {
	for {
		conn, err := b.listener.Accept()
		if err != nil {
			return // the listener was closed
		}
		go b.session(conn)
	}
}

// session serves one bar until its connection drops, which is also how a
// dead bar's panels are reclaimed.
func (b *panelBroker) session(conn net.Conn) {
	var held []uint64
	bar := &barConn{enc: cbor.NewEncoder(conn)}
	b.mu.Lock()
	b.bars[bar] = struct{}{}
	b.mu.Unlock()
	defer func() {
		conn.Close()
		b.setMenu(bar, false)
		b.mu.Lock()
		delete(b.bars, bar)
		b.mu.Unlock()
		if len(held) > 0 {
			b.log.Debug().Msgf("menus: %s went away holding %d panel(s), reclaiming", label(bar.output), len(held))
			b.broker.ReleaseAll(held)
		}
	}()

	dec := cbor.NewDecoder(conn)
	for {
		var m lease.Msg
		if err := dec.Decode(&m); err != nil {
			if !errors.Is(err, io.EOF) {
				b.log.Debug().Msgf("menus: %s connection: %v", label(bar.output), err)
			}
			return
		}

		switch m.Type {
		case lease.MsgHello:
			bar.output = m.Output

		case lease.MsgPointer:
			b.log.Debug().Msgf("menus: pointer %s %s", map[bool]string{true: "entered", false: "left"}[m.On], label(bar.output))
			if m.On {
				b.broker.WarmFor(bar.output)
			}

		case lease.MsgMenu:
			b.setMenu(bar, m.On)

		case lease.MsgDismiss:
			b.dismiss(bar)

		case lease.MsgAcquire:
			id, path, err := b.broker.Acquire(bar.output)
			if err != nil {
				b.log.Warn().Msgf("menus: no panel for %s: %v", label(bar.output), err)
				bar.send(lease.Msg{Type: lease.MsgDenied, Err: err.Error()})
				continue
			}
			if err := bar.send(lease.Msg{Type: lease.MsgGranted, ID: id, Path: path}); err != nil {
				b.broker.Release(id, false)
				return
			}
			held = append(held, id)

		case lease.MsgRelease:
			b.broker.Release(m.ID, m.Warm)
			held = remove(held, m.ID)
		}
	}
}

// setOutputs tells the pool which monitors have a bar, which is what it
// spreads the spares over. Spares anywhere else are reclaimed: the monitor is
// gone, or nobody can click the bar that would open them.
func (b *panelBroker) setOutputs(names []string) {
	if b != nil {
		b.broker.SetOutputs(names)
		b.catchers.SetOutputs(names)
	}
}

func (b *panelBroker) stop() {
	if b == nil {
		return
	}
	b.listener.Close()
	b.catchers.Close()
	b.broker.Close()
}

func remove(ids []uint64, id uint64) []uint64 {
	for i, held := range ids {
		if held == id {
			return append(ids[:i], ids[i+1:]...)
		}
	}
	return ids
}
