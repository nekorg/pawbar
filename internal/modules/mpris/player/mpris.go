// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package player keeps track of the media players on the session bus and which
// one of them the bar shows.
package player

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/services/bus"
)

const (
	namePrefix  = "org.mpris.MediaPlayer2."
	objPath     = dbus.ObjectPath("/org/mpris/MediaPlayer2")
	rootIface   = "org.mpris.MediaPlayer2"
	playerIface = "org.mpris.MediaPlayer2.Player"
	propsIface  = "org.freedesktop.DBus.Properties"
	busIface    = "org.freedesktop.DBus"

	// playerctld only repeats what another player says
	proxyName = namePrefix + "playerctld"

	// readTimeout bounds how long one hung player can hold up the others
	readTimeout = 500 * time.Millisecond
	callTimeout = 3 * time.Second
	maxTries    = 4
)

// retryAfter is how long to leave a player that didn't answer, some take
// their name well before they are ready.
var retryAfter = 300 * time.Millisecond

// State is every player there is, oldest first, and the one on the bar.
type State struct {
	Players []Player
	Shown   string // a Player.ID, empty with no players
}

// Get returns the player with the given id.
func (st State) Get(id string) (Player, bool) {
	for _, p := range st.Players {
		if p.ID == id {
			return p, true
		}
	}
	return Player{}, false
}

// Service watches the players. All of its state belongs to run.
type Service struct {
	conn *dbus.Conn
	sigs chan *dbus.Signal
	do   chan func()
	done chan struct{}
	stop sync.Once

	names   map[string]string // well-known name to owner
	players []*Player
	tries   map[string]int
	shown   string
	pin     pinKey
	live    int // open menus, which want exact positions

	mu        sync.Mutex
	last      State
	listeners []chan State
	seeks     map[string]*seek // by player, nil while the only one is on its way
}

type seek struct {
	track dbus.ObjectPath
	to    time.Duration
}

func (s *Service) Start() error {
	conn, err := bus.Session()
	if err != nil {
		return err
	}
	s.conn = conn
	s.sigs = make(chan *dbus.Signal, 64)
	s.do = make(chan func())
	s.done = make(chan struct{})
	s.names = make(map[string]string)
	s.tries = make(map[string]int)
	s.pin = loadPin()
	conn.Signal(s.sigs)
	for _, rule := range []string{
		"type='signal',interface='" + propsIface + "',member='PropertiesChanged',path='" + string(objPath) + "'",
		"type='signal',interface='" + playerIface + "',member='Seeked',path='" + string(objPath) + "'",
		"type='signal',sender='" + busIface + "',interface='" + busIface + "',member='NameOwnerChanged',arg0namespace='org.mpris.MediaPlayer2'",
	} {
		if err := conn.BusObject().Call(busIface+".AddMatch", 0, rule).Err; err != nil {
			_ = conn.Close()
			return err
		}
	}
	s.resync()
	s.settle()
	go s.run()
	return nil
}

func (s *Service) Stop() error {
	s.stop.Do(func() { close(s.done) })
	return s.conn.Close()
}

func (s *Service) run() {
	for {
		select {
		case <-s.done:
			return
		case fn := <-s.do:
			fn()
		case sig, ok := <-s.sigs:
			if !ok {
				logging.Log.Warn().Msg("mpris: lost the session bus")
				s.players, s.names = nil, map[string]string{}
				s.settle()
				return
			}
			s.handle(sig)
		}
		s.settle()
	}
}

// post runs fn on the service goroutine.
func (s *Service) post(fn func()) {
	select {
	case s.do <- fn:
	case <-s.done:
	}
}

// State returns the latest snapshot.
func (s *Service) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

// Resync reads everything again, for after a suspend.
func (s *Service) Resync() { go s.post(s.resync) }

// IssueListener returns a channel of snapshots, always holding the newest one
// only.
func (s *Service) IssueListener() <-chan State {
	l := make(chan State, 1)
	s.mu.Lock()
	s.listeners = append(s.listeners, l)
	s.mu.Unlock()
	return l
}

func (s *Service) RemoveListener(l <-chan State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listeners = slices.DeleteFunc(s.listeners, func(ch chan State) bool { return (<-chan State)(ch) == l })
}

// Live keeps positions exact until the returned function is called. Nobody
// announces them, so they have to be asked for.
func (s *Service) Live() (release func()) {
	go s.post(func() {
		s.live++
		for _, p := range s.players {
			s.readPosition(p)
		}
	})
	return sync.OnceFunc(func() { go s.post(func() { s.live-- }) })
}

// settle works out who gets the bar and tells everyone what changed.
func (s *Service) settle() {
	s.shown = s.choose()
	st := State{Shown: s.shown, Players: make([]Player, len(s.players))}
	for i, p := range s.players {
		st.Players[i] = *p
		st.Players[i].Pinned = p.key() == s.pin
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if reflect.DeepEqual(st, s.last) {
		return
	}
	s.last = st
	for _, ch := range s.listeners {
		select {
		case <-ch:
		default:
		}
		ch <- st // only settle sends, so there is room now
	}
}

func (s *Service) choose() string {
	if s.pin != (pinKey{}) {
		pinned := slices.DeleteFunc(slices.Clone(s.players), func(p *Player) bool { return p.key() != s.pin })
		if len(pinned) > 0 {
			return pick(s.shown, pinned)
		}
	}
	return pick(s.shown, s.players)
}

func (s *Service) byID(id string) *Player {
	for _, p := range s.players {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// resync brings the player list in line with the bus and rereads all of them.
func (s *Service) resync() {
	var names []string
	if err := s.conn.BusObject().Call(busIface+".ListNames", 0).Store(&names); err != nil {
		logging.Log.Warn().Msgf("mpris: listing names: %v", err)
		return
	}
	s.names = make(map[string]string)
	for _, name := range names {
		if !isPlayer(name) {
			continue
		}
		var owner string
		if s.conn.BusObject().Call(busIface+".GetNameOwner", 0, name).Store(&owner) == nil {
			s.names[name] = owner
		}
	}
	s.sync()
	s.read(s.players...)
}

// sync matches players to s.names. vlc takes two names on one connection, and
// that is still one player. New ones are returned unread.
func (s *Service) sync() (added []*Player) {
	s.players = slices.DeleteFunc(s.players, func(p *Player) bool {
		for _, owner := range s.names {
			if owner == p.ID {
				return false
			}
		}
		delete(s.tries, p.ID)
		return true
	})
	for _, name := range slices.Sorted(maps.Keys(s.names)) {
		if s.byID(s.names[name]) == nil {
			p := &Player{ID: s.names[name], Name: strings.TrimPrefix(name, namePrefix), rate: 1}
			p.Identity = p.Name
			s.players = append(s.players, p)
			added = append(added, p)
		}
	}
	return added
}

func isPlayer(name string) bool {
	return strings.HasPrefix(name, namePrefix) && name != proxyName
}

// read asks players for everything, all at once so they share one timeout.
func (s *Service) read(players ...*Player) {
	ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
	defer cancel()
	ifaces := []string{rootIface, playerIface}
	calls := make([][]*dbus.Call, len(players))
	for i, p := range players {
		for _, iface := range ifaces {
			calls[i] = append(calls[i], s.conn.Object(p.ID, objPath).GoWithContext(ctx, propsIface+".GetAll", dbus.FlagNoAutoStart, make(chan *dbus.Call, 1), iface))
		}
	}
	for i, p := range players {
		var err error
		for _, call := range calls[i] {
			<-call.Done
			var props map[string]dbus.Variant
			if e := call.Store(&props); e != nil {
				err = e
				continue
			}
			p.apply(props, time.Now())
		}
		if err != nil {
			s.retry(p.ID, err)
			continue
		}
		delete(s.tries, p.ID)
	}
}

func (s *Service) retry(id string, err error) {
	if s.tries[id]++; s.tries[id] > maxTries {
		logging.Log.Debug().Msgf("mpris: giving up on reading %s: %v", id, err)
		return
	}
	time.AfterFunc(retryAfter<<(s.tries[id]-1), func() {
		s.post(func() {
			if p := s.byID(id); p != nil {
				s.read(p)
			}
		})
	})
}

func (s *Service) readPosition(p *Player) {
	ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
	defer cancel()
	var v dbus.Variant
	if s.conn.Object(p.ID, objPath).CallWithContext(ctx, propsIface+".Get", dbus.FlagNoAutoStart, playerIface, "Position").Store(&v) == nil {
		p.setPosition(integer(v), time.Now())
	}
}

func (s *Service) handle(sig *dbus.Signal) {
	switch sig.Name {
	case busIface + ".NameOwnerChanged":
		var name, was, now string
		if dbus.Store(sig.Body, &name, &was, &now) != nil || !isPlayer(name) {
			return
		}
		if now == "" {
			delete(s.names, name)
		} else {
			s.names[name] = now
		}
		if added := s.sync(); len(added) > 0 {
			s.read(added...)
		}

	case playerIface + ".Seeked":
		var us int64
		if p := s.byID(sig.Sender); p != nil && dbus.Store(sig.Body, &us) == nil {
			p.setPosition(us, time.Now())
		}

	case propsIface + ".PropertiesChanged":
		var iface string
		var props map[string]dbus.Variant
		var dropped []string
		p := s.byID(sig.Sender)
		if p == nil || dbus.Store(sig.Body, &iface, &props, &dropped) != nil || (iface != playerIface && iface != rootIface) {
			return
		}
		p.apply(props, time.Now())
		if len(dropped) > 0 {
			// changed, but it won't say to what
			s.read(p)
			return
		}
		_, status := props["PlaybackStatus"]
		_, track := props["Metadata"]
		if s.live > 0 && (status || track) {
			s.readPosition(p)
		}
	}
}

// SetPin gives a player the bar no matter what else plays, or takes that back.
// It outlives the player and pawbar: when they return it has the bar again.
func (s *Service) SetPin(id string, on bool) {
	go s.post(func() {
		p := s.byID(id)
		if p == nil {
			return
		}
		was := s.pin
		if on {
			s.pin = p.key()
		} else if s.pin == p.key() {
			s.pin = pinKey{}
		}
		if s.pin == was {
			return
		}
		if err := savePin(s.pin); err != nil {
			logging.Log.Warn().Msgf("mpris: the pin won't survive a restart: %v", err)
		}
	})
}

func (s *Service) PlayPause(id string) { s.call(id, playerIface+".PlayPause") }
func (s *Service) Next(id string)      { s.call(id, playerIface+".Next") }
func (s *Service) Previous(id string)  { s.call(id, playerIface+".Previous") }
func (s *Service) Raise(id string)     { s.call(id, rootIface+".Raise") }

func (s *Service) SetShuffle(id string, on bool) { s.set(id, "Shuffle", on) }
func (s *Service) SetLoop(id string, l Loop)     { s.set(id, "LoopStatus", string(l)) }
func (s *Service) SetVolume(id string, v float64) {
	s.set(id, "Volume", min(max(v, 0), 1))
}

// Seek goes to a position in the given track. A player that has moved on to
// another one ignores it. One goes out at a time and only the newest waits, or
// a drag could end on a stale one.
func (s *Service) Seek(id string, track dbus.ObjectPath, to time.Duration) {
	if !track.IsValid() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, busy := s.seeks[id]
	if s.seeks == nil {
		s.seeks = map[string]*seek{}
	}
	s.seeks[id] = &seek{track, to}
	if !busy {
		go s.sendSeeks(id)
	}
}

func (s *Service) sendSeeks(id string) {
	for {
		s.mu.Lock()
		next := s.seeks[id]
		if next == nil {
			delete(s.seeks, id)
			s.mu.Unlock()
			return
		}
		s.seeks[id] = nil
		s.mu.Unlock()
		s.callWait(id, playerIface+".SetPosition", next.track, next.to.Microseconds())
	}
}

func (s *Service) set(id, prop string, v any) {
	s.call(id, propsIface+".Set", playerIface, prop, dbus.MakeVariant(v))
}

// call doesn't wait: a player that hangs is no reason for the bar to.
func (s *Service) call(id, method string, args ...any) { go s.callWait(id, method, args...) }

func (s *Service) callWait(id, method string, args ...any) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	if err := s.conn.Object(id, objPath).CallWithContext(ctx, method, dbus.FlagNoAutoStart, args...).Err; err != nil {
		logging.Log.Warn().Msgf("mpris: %s on %s: %v", method, id, err)
	}
}
