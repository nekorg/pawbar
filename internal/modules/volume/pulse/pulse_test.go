// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package pulse

import (
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/codelif/pulseaudio"
)

func TestInteresting(t *testing.T) {
	for _, op := range []uint32{pulseaudio.EvNew, pulseaudio.EvChange, pulseaudio.EvRemove} {
		for _, f := range []uint32{pulseaudio.EvSink, pulseaudio.EvServer, pulseaudio.EvCard} {
			if !interesting(pulseaudio.Event{Facility: f, Op: op}) {
				t.Errorf("facility %#x op %#x should be interesting", f, op)
			}
		}
	}
	// a stream's own volume says nothing about the default sink.
	for _, f := range []uint32{pulseaudio.EvSinkInput, pulseaudio.EvSource, pulseaudio.EvClient} {
		if interesting(pulseaudio.Event{Facility: f, Op: pulseaudio.EvChange}) {
			t.Errorf("facility %#x should be ignored", f)
		}
	}
}

func TestVolumePct(t *testing.T) {
	for _, c := range []struct {
		in   pulseaudio.Cvolume
		want float64
	}{
		{nil, 0},
		{pulseaudio.Cvolume{0}, 0},
		{pulseaudio.Cvolume{0xffff, 0xffff}, 100},
		{pulseaudio.Cvolume{0x7fff}, 49.999237048905165},
	} {
		if got := volumePct(c.in); got != c.want {
			t.Errorf("volumePct(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestDefaultSink(t *testing.T) {
	st := State{Connected: true, Default: "b", Sinks: []SinkInfo{
		{Name: "a", Label: "Speakers"},
		{Name: "b", Volume: 40},
	}}
	s, ok := st.DefaultSink()
	if !ok || s.Name != "b" || s.Volume != 40 {
		t.Fatalf("DefaultSink() = %+v, %v", s, ok)
	}

	if _, ok := (State{Default: "gone"}).DefaultSink(); ok {
		t.Error("DefaultSink() found a sink that is not in the list")
	}
}

func TestSinkLabel(t *testing.T) {
	card := "Core Ultra 200H/200V Series Processors HD Audio"
	for _, c := range []struct {
		what string
		sink pulseaudio.Sink
		want string
	}{
		{
			"pipewire nick wins",
			pulseaudio.Sink{
				Name:        "alsa_output.hdmi1",
				Description: card + " HDMI / DisplayPort 1 Output",
				PropList: map[string]string{
					"node.nick":                  "LG FHD",
					"device.description":         card,
					"device.profile.description": "HDMI / DisplayPort 1 Output",
				},
			},
			"LG FHD",
		},
		{
			"no nick: card prefix is stripped",
			pulseaudio.Sink{
				Name:        "alsa_output.hdmi1",
				Description: card + " HDMI / DisplayPort 1 Output",
				PropList:    map[string]string{"device.description": card},
			},
			"HDMI / DisplayPort 1 Output",
		},
		{
			// classic pulseaudio bluetooth: the card name IS the useful
			// name, so stripping it must not leave an empty label.
			"description that is only the card name survives",
			pulseaudio.Sink{
				Name:        "bluez_output.WH_1000XM4",
				Description: "WH-1000XM4",
				PropList:    map[string]string{"device.description": "WH-1000XM4"},
			},
			"WH-1000XM4",
		},
		{
			"blank nick is ignored",
			pulseaudio.Sink{
				Name:        "x",
				Description: "Some Sink",
				PropList:    map[string]string{"node.nick": "  "},
			},
			"Some Sink",
		},
		{
			"nothing but a name",
			pulseaudio.Sink{Name: "null-sink"},
			"null-sink",
		},
	} {
		if got := sinkLabel(c.sink); got != c.want {
			t.Errorf("%s: sinkLabel() = %q, want %q", c.what, got, c.want)
		}
	}
}

func TestSinkAvailable(t *testing.T) {
	sink := func(avail ...uint32) pulseaudio.Sink {
		s := pulseaudio.Sink{}
		for _, a := range avail {
			s.Ports = append(s.Ports, pulseaudio.SinkPort{Available: a})
		}
		return s
	}

	for _, c := range []struct {
		what string
		sink pulseaudio.Sink
		want bool
	}{
		{"unplugged hdmi", sink(pulseaudio.PortAvailableNo), false},
		{"monitor plugged in", sink(pulseaudio.PortAvailableYes), true},
		{"no jack detection", sink(pulseaudio.PortAvailableUnknown), true},
		{"virtual sink has no ports", sink(), true},
		// one analog sink, headphones out but speakers still there.
		{"any usable port keeps it", sink(pulseaudio.PortAvailableNo, pulseaudio.PortAvailableUnknown), true},
		{"every port dead", sink(pulseaudio.PortAvailableNo, pulseaudio.PortAvailableNo), false},
	} {
		if got := sinkAvailable(c.sink); got != c.want {
			t.Errorf("%s: sinkAvailable() = %v, want %v", c.what, got, c.want)
		}
	}
}

// A wedged server must never reach the caller. send drops commands
// instead of blocking; that is what keeps a stalled pulse off the module
// goroutine and out of the bar's main loop.
func TestSendNeverBlocks(t *testing.T) {
	p := &PulseService{exit: make(chan struct{}), cmds: make(chan command, 2)}

	if err := p.AdjustVolume(5); err != nil {
		t.Fatalf("AdjustVolume: %v", err)
	}
	if err := p.SetMute(true); err != nil {
		t.Fatalf("SetMute: %v", err)
	}

	done := make(chan error, 1)
	go func() { done <- p.SetDefaultSink("x") }()
	select {
	case err := <-done:
		if !errors.Is(err, errBusy) {
			t.Fatalf("send on a full queue = %v, want errBusy", err)
		}
	case <-time.After(time.Second):
		t.Fatal("send blocked on a full queue")
	}
}

// Rapid scrolls must accumulate: each step is computed from the value
// the previous one already echoed back, not from the pre-scroll reading.
func TestAdjustVolumeAccumulatesAndClamps(t *testing.T) {
	p := &PulseService{}
	p.state = State{Connected: true, Default: "a", Sinks: []SinkInfo{
		{Name: "a", Volume: 50, Channels: 2},
	}}

	// client is nil, so the round-trip fails fast and only the
	// optimistic update lands - which is exactly the part under test.
	for range 3 {
		p.exec(command{kind: cmdAdjustVolume, value: 5})
	}
	if s, _ := p.State().DefaultSink(); s.Volume != 65 {
		t.Errorf("after 3x +5 from 50, volume = %v, want 65", s.Volume)
	}

	for range 20 {
		p.exec(command{kind: cmdAdjustVolume, value: 10})
	}
	if s, _ := p.State().DefaultSink(); s.Volume != 100 {
		t.Errorf("volume = %v, want a clamp at 100", s.Volume)
	}

	for range 30 {
		p.exec(command{kind: cmdAdjustVolume, value: -10})
	}
	if s, _ := p.State().DefaultSink(); s.Volume != 0 {
		t.Errorf("volume = %v, want a clamp at 0", s.Volume)
	}
}

func TestSetVolume(t *testing.T) {
	p := &PulseService{}
	p.state = State{Connected: true, Default: "a", Sinks: []SinkInfo{{Name: "a", Volume: 130, Channels: 2}}}
	p.exec(command{kind: cmdSetVolume, value: 40})
	if s, _ := p.State().DefaultSink(); s.Volume != 40 {
		t.Errorf("volume = %v, want 40", s.Volume)
	}
}

func TestExecIgnoredWhileDisconnected(t *testing.T) {
	p := &PulseService{}
	p.state = State{Sinks: []SinkInfo{{Name: "a", Volume: 50}}}
	p.exec(command{kind: cmdAdjustVolume, value: 5})
	if p.State().Sinks[0].Volume != 50 {
		t.Error("commands must be dropped while disconnected")
	}
}

// A listener that has not drained yet gets the newest snapshot, not the
// stale one it was already holding: a dropped state is a wrong reading
// on the bar, not merely a late one.
func TestBroadcastKeepsNewest(t *testing.T) {
	p := &PulseService{}
	l := p.IssueListener()

	p.broadcast(State{Connected: true, Default: "a"})
	p.broadcast(State{Connected: true, Default: "b"})

	select {
	case st := <-l:
		if st.Default != "b" {
			t.Errorf("listener got %q, want the newest snapshot", st.Default)
		}
	default:
		t.Fatal("listener got nothing")
	}

	p.RemoveListener(l)
	p.broadcast(State{Connected: true, Default: "c"})
	select {
	case <-l:
		t.Error("a removed listener still received a broadcast")
	default:
	}
}

func TestStopIsIdempotent(t *testing.T) {
	p := &PulseService{}
	if err := p.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := p.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := p.Stop(); err != nil {
		t.Fatalf("second Stop: %v", err)
	}
}

func TestMergeAdjusts(t *testing.T) {
	p := &PulseService{cmds: make(chan command, 8)}
	_ = p.AdjustVolume(1.5)
	_ = p.AdjustVolume(-0.25)
	_ = p.SetMute(true)
	_ = p.AdjustVolume(7)
	c, next := p.mergeAdjusts(command{kind: cmdAdjustVolume, value: 1})
	if c.value != 2.25 || next == nil || next.kind != cmdSetMute {
		t.Fatalf("merged %v, next %+v", c.value, next)
	}
	if len(p.cmds) != 1 {
		t.Fatalf("%d left queued, want the adjust after the mute", len(p.cmds))
	}
}

// serving runs the worker loop on a fake clock. reads counts calls to read.
func serving(t *testing.T, events chan pulseaudio.Event, read func(n int) (State, error)) (p *PulseService, reads *atomic.Int32) {
	t.Helper()
	reads = new(atomic.Int32)
	p = &PulseService{exit: make(chan struct{}), cmds: make(chan command, 8)}
	p.read = func() (State, error) { return read(int(reads.Add(1))) }
	go p.serve(events)
	t.Cleanup(func() { _ = p.Stop() })
	synctest.Wait()
	return p, reads
}

func good(int) (State, error) {
	return State{Connected: true, Default: "a", Sinks: []SinkInfo{{Name: "a", Volume: 50}}}, nil
}

func TestNoReadsWithoutEvents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, reads := serving(t, make(chan pulseaudio.Event, 64), good)
		time.Sleep(time.Hour)
		if reads.Load() != 1 {
			t.Fatalf("%d reads in an idle hour, want the first one only", reads.Load())
		}
	})
}

func TestFailedReadIsRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, reads := serving(t, make(chan pulseaudio.Event, 64), func(n int) (State, error) {
			if n < 4 {
				return State{}, errors.New("no")
			}
			return good(n)
		})
		time.Sleep(backoffMin + 2*backoffMin + time.Millisecond)
		if reads.Load() != 3 || p.State().Connected {
			t.Fatalf("%d reads, connected %v, want 3 failed ones", reads.Load(), p.State().Connected)
		}
		time.Sleep(time.Hour)
		if reads.Load() != 4 || !p.State().Connected {
			t.Fatalf("%d reads, connected %v, want the 4th to land and end it", reads.Load(), p.State().Connected)
		}
	})
}

// the bar shows the new volume before the server has it, so a refusal has to
// put the old one back.
func TestFailedCommandRereads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, reads := serving(t, make(chan pulseaudio.Event, 64), good)
		_ = p.AdjustVolume(5) // no client, so it fails
		synctest.Wait()
		if s, _ := p.State().DefaultSink(); s.Volume != 55 {
			t.Fatalf("volume = %v, want the optimistic 55", s.Volume)
		}
		time.Sleep(time.Second)
		if s, _ := p.State().DefaultSink(); s.Volume != 50 || reads.Load() != 2 {
			t.Fatalf("volume = %v after %d reads, want the real 50", s.Volume, reads.Load())
		}
	})
}

func TestFullQueueRereads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stream := pulseaudio.Event{Facility: pulseaudio.EvSinkInput}
		events := make(chan pulseaudio.Event, 8)
		_, reads := serving(t, events, good)
		for range 4 {
			events <- stream
		}
		time.Sleep(time.Second)
		if reads.Load() != 1 {
			t.Fatalf("%d reads, streams alone should not cause one", reads.Load())
		}
		full := make(chan pulseaudio.Event, 8)
		for range 8 {
			full <- stream
		}
		_, reads = serving(t, full, good)
		time.Sleep(time.Second)
		if reads.Load() != 2 {
			t.Fatalf("%d reads after a full queue, want one more", reads.Load())
		}
	})
}
