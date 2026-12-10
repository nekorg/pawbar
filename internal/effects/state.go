package effects

import (
	"encoding/binary"
	"fmt"
	"math"
	"time"
	"weak"

	"github.com/nekorg/katnip/shader"
)

// owner is the identity a module instance's state has, slots go by it. The
// pointer keeps it out of the tiny allocator, which batches small objects and
// frees them together, if ever: its weak pointers would never go nil.
type owner struct{ _ *byte }

// stateVals is what Go set of an effect's state, a value and a write count
// per slot
type stateVals struct {
	v []float64
	n []uint32
}

func newStateVals(d *Decl) stateVals {
	s := stateVals{v: make([]float64, d.Slots()), n: make([]uint32, d.Slots())}
	for _, f := range d.State {
		if f.Mode == Age {
			continue
		}
		for i := range f.N {
			s.v[f.Slot+i] = f.Default
		}
	}
	return s
}

// SetState sets a State field Go owns, one value per component. Values past
// its Range are clamped. A Set field takes it once, a Target field eases
// toward it; setting the same value again counts as a new set.
func (p Params) SetState(name string, v ...float64) error {
	if p.decl == nil {
		return fmt.Errorf("effects: no effect to set %s on", name)
	}
	f, ok := p.decl.Field(name)
	switch {
	case !ok:
		return fmt.Errorf("effects: no state %s", name)
	case f.Mode == Own || f.Mode == Age:
		return fmt.Errorf("effects: state %s belongs to the effect", name)
	case len(v) != f.N:
		return fmt.Errorf("effects: %s takes %d values, got %d", name, f.N, len(v))
	}
	for i, x := range v {
		p.state.v[f.Slot+i] = min(max(x, f.Lo), f.Hi)
		p.state.n[f.Slot+i]++
	}
	return nil
}

// SetStateIfChanged updates a writable State field only on first write or when
// any clamped component changed, preserving monotonic write sequences for easing.
func (p Params) SetStateIfChanged(name string, v ...float64) error {
	if p.decl == nil {
		return fmt.Errorf("effects: no effect to set %s on", name)
	}
	f, ok := p.decl.Field(name)
	switch {
	case !ok:
		return fmt.Errorf("effects: no state %s", name)
	case f.Mode == Own || f.Mode == Age:
		return fmt.Errorf("effects: state %s belongs to the effect", name)
	case len(v) != f.N:
		return fmt.Errorf("effects: %s takes %d values, got %d", name, f.N, len(v))
	}
	changed := false
	for i, x := range v {
		clamped := min(max(x, f.Lo), f.Hi)
		if p.state.n[f.Slot+i] == 0 || p.state.v[f.Slot+i] != clamped {
			changed = true
			break
		}
	}
	if !changed {
		return nil
	}
	return p.SetState(name, v...)
}

// a slot's model of what the shader holds, for Target easing and for
// kitty without persist
type mirror struct {
	// writes seen, from stateVals.n
	seen uint32
	// strip sequence of the last write
	seq uint16
	// written is true once Go has ever called SetState on this slot
	written bool
	// v0 at t0 easing toward target
	v0, target float64
	t0         time.Time
}

func (m *mirror) at(f StateField, now time.Time) float64 {
	if f.Mode != Target {
		return m.target
	}
	k := math.Exp2(-float64(now.Sub(m.t0)) / float64(time.Duration(f.Half)*time.Millisecond))
	return m.target + (m.v0-m.target)*k
}

// settled is when easing gets within a 16 bit step of the target
func (m *mirror) settled(f StateField) time.Time {
	gap := math.Abs(m.v0 - m.target)
	if f.Mode != Target || gap <= f.Step() {
		return m.t0
	}
	return m.t0.Add(time.Duration(float64(f.Half) * math.Log2(gap/f.Step()) * float64(time.Millisecond)))
}

// alloc is an owner's slots in one panel
type alloc struct {
	decl *Decl
	// first slot, -1 for none: no store, or no room
	base int
	// strip sequence the slots were given out at
	first uint16
	m     []mirror
}

// slots hands out slot ranges and keeps every owner's mirrors
type slots struct {
	owners map[weak.Pointer[owner]]*alloc
	// slot in use, len is the capacity
	used []bool
	seq  uint16
}

func (s *slots) next() uint16 {
	s.seq++
	if s.seq == 0 {
		s.seq = 1
	}
	return s.seq
}

// reset drops every allocation, for a new store layout: shaders drop the
// old generation's slots too
func (s *slots) reset(capacity int) {
	s.owners = map[weak.Pointer[owner]]*alloc{}
	s.used = make([]bool, capacity)
}

func (s *slots) take(n int) int {
	run := 0
	for i, u := range s.used {
		if u {
			run = 0
			continue
		}
		if run++; run == n {
			b := i + 1 - n
			for j := b; j <= i; j++ {
				s.used[j] = true
			}
			return b
		}
	}
	return -1
}

func (s *slots) release(a *alloc) {
	if a.base < 0 {
		return
	}
	for i := range len(a.m) {
		s.used[a.base+i] = false
	}
}

// sweep frees the slots of owners nobody holds anymore
func (s *slots) sweep() {
	for k, a := range s.owners {
		if k.Value() == nil {
			s.release(a)
			delete(s.owners, k)
		}
	}
}

// fill writes p's state block for this frame into b and returns the first
// slot and when the state stops moving. live is whether the shader keeps
// slots, else the block carries the eased values themselves.
func (s *slots) fill(p Params, b []byte, now time.Time, live bool) (base int, until time.Time) {
	d := p.decl
	key := weak.Make(p.owner)
	a := s.owners[key]
	if a == nil || a.decl != d {
		if a != nil {
			s.release(a)
		}
		a = &alloc{decl: d, base: -1, m: make([]mirror, d.Slots())}
		if live {
			a.base = s.take(len(a.m))
		}
		a.first = s.next()
		for _, f := range d.State {
			if f.Mode == Age {
				continue
			}
			for i := range f.N {
				k := f.Slot + i
				seq := a.first
				written := p.state.n[k] > 0
				if written {
					seq = s.next()
				}
				a.m[k] = mirror{seen: p.state.n[k], seq: seq, written: written, v0: p.state.v[k], target: p.state.v[k], t0: now}
			}
		}
		s.owners[key] = a
	}
	set := false
	for _, f := range d.State {
		if f.Mode == Age {
			continue
		}
		for i := range f.N {
			k := f.Slot + i
			m := &a.m[k]
			if n := p.state.n[k]; n != m.seen {
				m.v0, m.t0 = m.at(f, now), now
				m.seen, m.seq, m.written, m.target = n, s.next(), true, p.state.v[k]
				set = true
			}
			v := m.target
			useSlots := live && a.base >= 0
			if !useSlots {
				v = m.at(f, now)
			}
			o := b[8*k:]
			binary.BigEndian.PutUint32(o, math.Float32bits(float32(v)))
			if useSlots {
				shader.PutU16(o[4:], m.seq)
				shader.PutU16(o[6:], a.first)
			} else {
				var ageMs uint16 = 0xffff
				if m.written {
					ageMs = uint16(min(max(now.Sub(m.t0).Milliseconds(), 0), 0xffff))
				}
				shader.PutU16(o[4:], ageMs)
				shader.PutU16(o[6:], 0)
			}
			if t := m.settled(f); t.After(until) {
				until = t
			}
		}
	}
	if set && d.Settle > 0 {
		until = now.Add(time.Duration(d.Settle) * time.Millisecond)
	}
	return a.base, until
}
