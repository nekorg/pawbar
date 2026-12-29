// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd
package player

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func TestPick(t *testing.T) {
	phone := func(s Status) *Player { return &Player{ID: "phone", Status: s} }
	mpd := func(s Status) *Player { return &Player{ID: "mpd", Status: s} }
	for _, c := range []struct {
		what    string
		cur     string
		players []*Player
		want    string
	}{
		{"nobody", "mpd", nil, ""},
		{"playing beats an earlier paused one", "", []*Player{phone(Paused), mpd(Playing)}, "mpd"},
		{"even if the paused one is current", "phone", []*Player{phone(Paused), mpd(Playing)}, "mpd"},
		{"current keeps the bar while it plays", "mpd", []*Player{phone(Playing), mpd(Playing)}, "mpd"},
		{"nothing playing, current stays", "mpd", []*Player{phone(Paused), mpd(Paused)}, "mpd"},
		{"also when it stopped", "mpd", []*Player{phone(Paused), mpd(Stopped)}, "mpd"},
		{"current left, paused beats stopped", "vlc", []*Player{phone(Stopped), mpd(Paused)}, "mpd"},
		{"nobody answered", "", []*Player{phone(""), mpd("")}, "phone"},
	} {
		if got := pick(c.cur, c.players); got != c.want {
			t.Errorf("%s: got %q, want %q", c.what, got, c.want)
		}
	}
}

func TestPosition(t *testing.T) {
	t0 := time.Unix(1000, 0)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	p := &Player{rate: 1}
	meta := func(track string) dbus.Variant {
		return dbus.MakeVariant(map[string]dbus.Variant{
			"mpris:trackid": dbus.MakeVariant(dbus.ObjectPath(track)),
			"mpris:length":  dbus.MakeVariant(uint64(60e6)),
		})
	}
	want := func(what string, sec int, pos time.Duration) {
		t.Helper()
		if got := p.Position(at(sec)); got != pos {
			t.Errorf("%s: at %ds got %s, want %s", what, sec, got, pos)
		}
	}
	p.apply(map[string]dbus.Variant{
		"PlaybackStatus": dbus.MakeVariant("Playing"),
		"Position":       dbus.MakeVariant(int64(10e6)),
		"Metadata":       meta("/a"),
	}, at(0))
	want("playing", 5, 15*time.Second)
	p.apply(map[string]dbus.Variant{"PlaybackStatus": dbus.MakeVariant("Paused")}, at(5))
	want("paused", 50, 15*time.Second)
	p.apply(map[string]dbus.Variant{"PlaybackStatus": dbus.MakeVariant("Playing"), "Rate": dbus.MakeVariant(2.0)}, at(50))
	want("twice as fast", 55, 25*time.Second)
	want("not past the end", 500, 60*time.Second)
	p.apply(map[string]dbus.Variant{"Metadata": meta("/b")}, at(55))
	want("next track", 55, 0)
}

// fake is a player on the test bus.
type fake struct {
	t    *testing.T
	conn *dbus.Conn
	name string

	mu    sync.Mutex
	props map[string]dbus.Variant
	calls []string
}

func newFake(t *testing.T, name, identity string, status Status) *fake {
	t.Helper()
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	f := &fake{t: t, conn: conn, name: name, props: map[string]dbus.Variant{
		"Identity": dbus.MakeVariant(identity), "PlaybackStatus": dbus.MakeVariant(string(status)),
	}}
	log := func(s string) *dbus.Error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls = append(f.calls, s)
		return nil
	}
	for iface, methods := range map[string]map[string]any{
		propsIface: {
			"GetAll": func(string) (map[string]dbus.Variant, *dbus.Error) {
				f.mu.Lock()
				defer f.mu.Unlock()
				out := map[string]dbus.Variant{}
				for k, v := range f.props {
					out[k] = v
				}
				return out, nil
			},
			"Set": func(_, prop string, v dbus.Variant) *dbus.Error { return log(fmt.Sprintf("%s=%v", prop, v.Value())) },
		},
		playerIface: {
			"PlayPause": func() *dbus.Error { return log("PlayPause") },
			"SetPosition": func(_ dbus.ObjectPath, us int64) *dbus.Error {
				time.Sleep(20 * time.Millisecond) // slow enough for seeks to pile up
				return log(fmt.Sprintf("SetPosition=%d", us))
			},
		},
		rootIface: {"Raise": func() *dbus.Error { return log("Raise") }},
	} {
		if err := conn.ExportMethodTable(methods, objPath, iface); err != nil {
			t.Fatal(err)
		}
	}
	f.own(name)
	return f
}

func (f *fake) own(name string) {
	f.t.Helper()
	if _, err := f.conn.RequestName(namePrefix+name, 0); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fake) set(s Status) {
	f.mu.Lock()
	f.props["PlaybackStatus"] = dbus.MakeVariant(string(s))
	f.mu.Unlock()
	if err := f.conn.Emit(objPath, propsIface+".PropertiesChanged", playerIface,
		map[string]dbus.Variant{"PlaybackStatus": dbus.MakeVariant(string(s))}, []string{}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fake) called(want string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls) > 0 && f.calls[len(f.calls)-1] == want
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 300 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("never happened: %s", what)
}

// testBus points the session bus at a private one.
func testBus(t *testing.T) {
	t.Helper()
	// or the pins of whoever runs this are gone
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	bin, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("no dbus-daemon")
	}
	cmd := exec.Command(bin, "--session", "--nofork", "--print-address")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	addr, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(addr))
}

func TestService(t *testing.T) {
	testBus(t)
	phone := newFake(t, "kdeconnect.mpris_1", "Pixel", Paused)
	mpd := newFake(t, "mpd", "MPD", Playing)
	s := &Service{}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Stop() })

	shows := func(what, name string) {
		t.Helper()
		eventually(t, what, func() bool {
			st := s.State()
			p, _ := st.Get(st.Shown)
			return p.Name == name
		})
	}
	id := func(f *fake) string { return f.conn.Names()[0] }

	shows("the playing one is shown", "mpd")
	phone.set(Playing)
	mpd.set(Paused)
	shows("moves on when it pauses", "kdeconnect.mpris_1")

	// vlc's way of having two names
	vlc := newFake(t, "vlc", "VLC", Stopped)
	vlc.own("vlc.instance7")
	eventually(t, "vlc shows up", func() bool { return len(s.State().Players) == 3 })
	time.Sleep(50 * time.Millisecond)
	if n := len(s.State().Players); n != 3 {
		t.Errorf("%d players, want 3", n)
	}

	s.SetPin(id(mpd), true)
	shows("a pinned player takes the bar while another plays", "mpd")
	mpd.set(Stopped)
	time.Sleep(50 * time.Millisecond)
	shows("and keeps it when stopped", "mpd")

	s.SetPin(id(phone), true)
	shows("one pin at a time", "kdeconnect.mpris_1")
	mpd.set(Playing)
	_ = phone.conn.Close()
	shows("the pinned one left", "mpd")
	newFake(t, "kdeconnect.mpris_2", "Pixel", Paused)
	shows("it came back under another name", "kdeconnect.mpris_2")

	_ = s.Stop()
	s = &Service{}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	shows("still pinned after a restart", "kdeconnect.mpris_2")

	s.SetPin(s.State().Shown, false)
	shows("unpinned", "mpd")
	if k := loadPin(); k != (pinKey{}) {
		t.Errorf("%+v is still saved", k)
	}

	s.PlayPause(id(mpd))
	eventually(t, "play-pause", func() bool { return mpd.called("PlayPause") })
	s.Raise(id(mpd))
	eventually(t, "raise", func() bool { return mpd.called("Raise") })
	s.SetVolume(id(mpd), 1.5)
	eventually(t, "volume is capped", func() bool { return mpd.called("Volume=1") })

	mpd.mu.Lock()
	mpd.calls = nil
	mpd.mu.Unlock()
	for i := range 50 {
		s.Seek(id(mpd), "/a", time.Duration(i)*time.Second)
	}
	eventually(t, "the last seek arrives", func() bool { return mpd.called("SetPosition=49000000") })
	time.Sleep(60 * time.Millisecond)
	mpd.mu.Lock()
	defer mpd.mu.Unlock()
	if n := len(mpd.calls); n > 3 || mpd.calls[n-1] != "SetPosition=49000000" {
		t.Errorf("50 seeks in a row sent %v", mpd.calls)
	}
}

func TestPinFile(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", filepath.Join(t.TempDir(), "not", "there", "yet"))
	if k := loadPin(); k != (pinKey{}) {
		t.Errorf("a pin out of nowhere: %+v", k)
	}
	if err := savePin(pinKey{}); err != nil {
		t.Errorf("unpinning nothing: %v", err)
	}
	want := pinKey{"firefox", "Mozilla \"Firefox\" 日本"}
	for range 2 {
		if err := savePin(want); err != nil {
			t.Fatal(err)
		}
	}
	if got := loadPin(); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if ls, _ := os.ReadDir(filepath.Dir(pinPath())); len(ls) != 1 {
		t.Errorf("left something behind: %v", ls)
	}
	if err := os.WriteFile(pinPath(), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if k := loadPin(); k != (pinKey{}) {
		t.Errorf("read %+v out of garbage", k)
	}
}
