// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package pawbar

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// Menu is a menu that was opened with [Verb.Menu].
type Menu struct {
	bar    *Bar
	open   int
	closed atomic.Bool
}

// Menu opens a menu with these rows and returns it. The verb requires `menu:
// true` in `plugin.yaml`.
func (v Verb) Menu(rows ...Row) *Menu {
	m := &Menu{bar: v.bar, open: v.Open}
	if !v.opens("Menu") {
		m.closed.Store(true)
		return m
	}
	v.bar.mu.Lock()
	v.bar.menus[v.Open] = m
	v.bar.mu.Unlock()
	m.Update(rows...)
	return m
}

func (v Verb) opens(what string) bool {
	if v.Open == 0 {
		v.bar.Error(fmt.Sprintf("%s: the verb %q needs menu: true in plugin.yaml", what, v.Name))
	}
	return v.Open != 0
}

// Update replaces the rows. Has no effect on a closed menu.
func (m *Menu) Update(rows ...Row) {
	if !m.closed.Load() {
		m.bar.send("menu", menuMsg{Open: m.open, Items: append([]Row{}, rows...)})
	}
}

// Close closes the menu.
func (m *Menu) Close() {
	if !m.closed.Load() {
		m.bar.send("menu_close", menuCloseMsg{Open: m.open})
	}
}

// Closed reports whether the menu was closed.
func (m *Menu) Closed() bool { return m.closed.Load() }

// readyAfter is how long a menu may draw before it is shown regardless.
const readyAfter = 400 * time.Millisecond

// Canvas is the terminal of a custom menu that was opened with [Verb.Draw].
type Canvas struct {
	bar    *Bar
	open   int
	paint  func(*Canvas)
	ctx    context.Context
	cancel context.CancelFunc
	file   *os.File
	ready  sync.Once
	change chan struct{}

	mu  sync.Mutex
	now menuTTYMsg
}

// Draw opens a custom menu. The size is in cells, without the padding of the
// menu theme. `paint` is called in its own goroutine when the terminal is
// ready, and the menu is closed when it returns. It has to return when
// [Canvas.Context] is canceled. `Draw` itself returns immediately. The verb
// requires `menu: true` in `plugin.yaml`.
func (v Verb) Draw(width, height int, paint func(*Canvas)) {
	if !v.opens("Draw") {
		return
	}
	c := &Canvas{bar: v.bar, open: v.Open, paint: paint, change: make(chan struct{}, 1)}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	v.bar.mu.Lock()
	v.bar.drawn[v.Open] = c
	v.bar.mu.Unlock()
	c.Resize(width, height)
}

// lent is a menu_tty, the first or a later one.
func (c *Canvas) lent(m menuTTYMsg) error {
	c.mu.Lock()
	c.now = m
	c.mu.Unlock()
	if c.file != nil {
		select {
		case c.change <- struct{}{}:
		default:
		}
		// libraries wait for this one, and the kernel doesn't send it
		return syscall.Kill(os.Getpid(), syscall.SIGWINCH)
	}
	f, err := os.OpenFile(m.Path, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		c.Close()
		return err
	}
	c.file = f
	go func() {
		late := time.AfterFunc(readyAfter, c.Ready)
		c.paint(c)
		late.Stop()
		c.Close()
		c.cancel()
		f.Close()
	}()
	return nil
}

// Context returns a context that is canceled when the menu is closed.
func (c *Canvas) Context() context.Context { return c.ctx }

// File returns the opened terminal, for reading and writing.
func (c *Canvas) File() *os.File { return c.file }

// Path returns the path of the terminal device.
func (c *Canvas) Path() string { c.mu.Lock(); defer c.mu.Unlock(); return c.now.Path }

// Size returns the size of the terminal in cells, with the padding.
func (c *Canvas) Size() (width, height int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now.Width, c.now.Height
}

// Pixels returns the size of the terminal in pixels.
func (c *Canvas) Pixels() (width, height int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now.PxWidth, c.now.PxHeight
}

// Theme returns the theme of the menus in the config, with the padding that
// has to be left empty.
func (c *Canvas) Theme() Theme { c.mu.Lock(); defer c.mu.Unlock(); return c.now.Theme }

// Keyboard reports whether the menu has the keyboard. A menu that was opened
// by hovering only has it after a click.
func (c *Canvas) Keyboard() bool { c.mu.Lock(); defer c.mu.Unlock(); return c.now.Keyboard }

// Changed returns a channel that receives a value when the size, the theme or
// [Canvas.Keyboard] has changed.
func (c *Canvas) Changed() <-chan struct{} { return c.change }

// Ready shows the menu, after the first frame was drawn. Without this call,
// it's shown after 0.4 seconds.
func (c *Canvas) Ready() {
	c.ready.Do(func() { c.send("menu_ready", menuReadyMsg{Open: c.open}) })
}

// Resize changes the size in cells, without the padding.
func (c *Canvas) Resize(width, height int) {
	c.send("menu_draw", menuDrawMsg{Open: c.open, Width: width, Height: height})
}

// Pointer reports whether the pointer is over the menu. A menu that was opened
// by hovering is closed when the pointer leaves. In mouse mode 1016, kitty
// then sends an event with bit 256 set in the button.
func (c *Canvas) Pointer(in bool) { c.send("menu_pointer", menuPointerMsg{Open: c.open, In: in}) }

// Focus reports whether the terminal has the keyboard focus, which kitty sends
// in mode 1004.
func (c *Canvas) Focus(in bool) { c.send("menu_focus", menuFocusMsg{Open: c.open, In: in}) }

// Close closes the menu, like returning from `paint`.
func (c *Canvas) Close() { c.send("menu_close", menuCloseMsg{Open: c.open}) }

func (c *Canvas) send(kind string, v any) {
	if c.ctx.Err() == nil {
		c.bar.send(kind, v)
	}
}

// Raw turns off echo and line editing. TUI libraries do this themselves.
func (c *Canvas) Raw() error {
	raw, err := c.file.SyscallConn()
	if err != nil {
		return err
	}
	var errno syscall.Errno
	ioctl := func(fd uintptr, req uintptr, t *syscall.Termios) bool {
		_, _, errno = syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(unsafe.Pointer(t)))
		return errno == 0
	}
	err = raw.Control(func(fd uintptr) {
		var t syscall.Termios
		if !ioctl(fd, syscall.TCGETS, &t) {
			return
		}
		t.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP |
			syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON
		t.Oflag &^= syscall.OPOST
		t.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
		t.Cflag = t.Cflag&^(syscall.CSIZE|syscall.PARENB) | syscall.CS8
		t.Cc[syscall.VMIN], t.Cc[syscall.VTIME] = 1, 0
		ioctl(fd, syscall.TCSETS, &t)
	})
	if err == nil && errno != 0 {
		err = errno
	}
	return err
}
