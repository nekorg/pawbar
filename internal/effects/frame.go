package effects

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/nekorg/katnip/shader"
	"go.rockorager.dev/vaxis"
)

// Set is the effects a pipeline holds, by name.
type Set struct {
	effects []loaded
	ids     map[string]uint8
	// left out of the pipeline: they exist, they just failed their check
	missing map[string]bool
	persist bool
	// Theme resolves "@name" colours, srgb 0 to 1. Unresolved ones are
	// black. Called again on every Snapshot, so it can follow reloads.
	Theme func(name string) (r, g, b float64, ok bool)
}

func newSet(effects []loaded, missing []string) *Set {
	s := &Set{effects: effects, ids: map[string]uint8{}, missing: map[string]bool{}}
	for i, l := range effects {
		s.ids[l.Name] = uint8(i + 1)
	}
	for _, m := range missing {
		s.missing[m] = true
	}
	return s
}

type manifest struct {
	Version int             `json:"version"`
	Effects []manifestEntry `json:"effects"`
	LeftOut []string        `json:"left_out,omitempty"`
	Persist bool            `json:"persist,omitempty"`
}

type manifestEntry struct {
	Name string `json:"name"`
	Decl Decl   `json:"decl"`
}

func (s *Set) save(path string) error {
	m := manifest{Version: manifestVer, Persist: s.persist}
	for name := range s.missing {
		m.LeftOut = append(m.LeftOut, name)
	}
	slices.Sort(m.LeftOut)
	for _, l := range s.effects {
		m.Effects = append(m.Effects, manifestEntry{l.Name, l.Decl})
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Load reads the set a pipeline in dir was installed with. Panels call it
// with the directory Env names, ids have to match the pipeline's.
func Load(dir string) (*Set, error) {
	b, err := os.ReadFile(filepath.Join(dir, manifestFile))
	if err != nil {
		return nil, err
	}
	var m manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("effects: %s: %v", manifestFile, err)
	}
	if m.Version != manifestVer {
		return nil, fmt.Errorf("effects: %s is version %d, want %d", manifestFile, m.Version, manifestVer)
	}
	effects := make([]loaded, len(m.Effects))
	for i, e := range m.Effects {
		effects[i] = loaded{Effect{Name: e.Name}, e.Decl}
	}
	s := newSet(effects, m.LeftOut)
	s.persist = m.Persist
	return s, nil
}

// Persist reports whether the pipeline may use kitty's persist texture. A
// nil set may not.
func (s *Set) Persist() bool { return s != nil && s.persist }

// Has reports whether the set loaded the effect. A nil set has none.
func (s *Set) Has(name string) bool {
	if s == nil {
		return false
	}
	_, ok := s.ids[name]
	return ok
}

// Missing reports whether the effect exists but was left out of the
// pipeline, so asking for it is not a mistake. A nil set misses everything.
func (s *Set) Missing(name string) bool { return s == nil || s.missing[name] }

// Params is one block of values for an effect, defaults filled in. Copies
// share their values; Snapshot makes one that does not.
type Params struct {
	id   uint8
	set  *Set
	decl *Decl
	b    []byte
	// by parameter offset
	bulk map[int][]byte
	// colour parameters still on a theme name, by offset
	names map[int]string
}

// New starts a block of values for the effect, every one at its default.
func (s *Set) New(effect string) (Params, bool) {
	if s == nil {
		return Params{}, false
	}
	id, ok := s.ids[effect]
	if !ok {
		return Params{}, false
	}
	d := &s.effects[id-1].Decl
	p := Params{id: id, set: s, decl: d, b: make([]byte, d.Size()), bulk: map[int][]byte{}, names: map[int]string{}}
	for _, q := range d.Params {
		switch {
		case q.Kind == Bulk:
		case q.Color != "" && q.Color[0] == '@':
			p.names[q.Offset] = q.Color[1:]
		case q.Color != "":
			var c [3]float64
			for i := range c {
				n, _ := strconv.ParseUint(q.Color[1+2*i:3+2*i], 16, 8)
				c[i] = float64(n) / 255
			}
			p.putColor(q, c[0], c[1], c[2], 1)
		default:
			v := make([]float64, q.N)
			for i := range v {
				v[i] = q.Default
			}
			p.put(q, v...)
		}
	}
	p.resolve()
	return p, true
}

// resolve puts the theme's current colours into parameters on a name
func (p Params) resolve() {
	for _, q := range p.decl.Params {
		name, ok := p.names[q.Offset]
		if !ok {
			continue
		}
		var r, g, b float64
		if p.set.Theme != nil {
			r, g, b, _ = p.set.Theme(name)
		}
		p.putColor(q, r, g, b, 1)
	}
}

// Decl is what the effect declares, nil for zero Params.
func (p Params) Decl() *Decl { return p.decl }

// Snapshot is a copy that later changes to p do not reach, with theme
// colours looked up again.
func (p Params) Snapshot() Params {
	if p.decl == nil {
		return p
	}
	c := p
	c.b = slices.Clone(p.b)
	c.bulk = make(map[int][]byte, len(p.bulk))
	for k, v := range p.bulk {
		c.bulk[k] = slices.Clone(v)
	}
	c.names = maps.Clone(p.names)
	c.resolve()
	return c
}

// Equal reports whether two blocks would draw the same.
func (p Params) Equal(o Params) bool {
	if p.id != o.id || !bytes.Equal(p.b, o.b) || len(p.bulk) != len(o.bulk) {
		return false
	}
	for k, v := range p.bulk {
		if w, ok := o.bulk[k]; !ok || !bytes.Equal(v, w) {
			return false
		}
	}
	return true
}

func linear(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

// Set changes a parameter. v has one value per component; bools are v != 0.
// Values past a declared Range are clamped.
func (p Params) Set(name string, v ...float64) error {
	if p.decl == nil {
		return fmt.Errorf("effects: no effect to set %s on", name)
	}
	q, ok := p.decl.Param(name)
	if !ok {
		return fmt.Errorf("effects: no parameter %s", name)
	}
	if q.Kind == Bulk {
		return fmt.Errorf("effects: %s is a Bulk, use SetBulk", name)
	}
	if len(v) != q.N {
		return fmt.Errorf("effects: %s takes %d values, got %d", name, q.N, len(v))
	}
	p.put(q, v...)
	return nil
}

// SetColor sets a float3 or float4 parameter from an srgb colour, 0 to 1.
func (p Params) SetColor(name string, r, g, b, a float64) error {
	if p.decl == nil {
		return fmt.Errorf("effects: no effect to set %s on", name)
	}
	q, ok := p.decl.Param(name)
	if !ok || q.Kind != Float || q.N < 3 {
		return fmt.Errorf("effects: %s is not a colour", name)
	}
	delete(p.names, q.Offset)
	p.putColor(q, r, g, b, a)
	return nil
}

func (p Params) putColor(q Param, r, g, b, a float64) {
	p.put(q, linear(r), linear(g), linear(b), a)
}

// SetBulk changes a Bulk parameter. Bytes past its Max are cut off.
func (p Params) SetBulk(name string, data []byte) error {
	if p.decl == nil {
		return fmt.Errorf("effects: no effect to set %s on", name)
	}
	q, ok := p.decl.Param(name)
	if !ok || q.Kind != Bulk {
		return fmt.Errorf("effects: %s is not a Bulk", name)
	}
	p.bulk[q.Offset] = slices.Clone(data[:min(len(data), q.Max)])
	return nil
}

func (p Params) put(q Param, v ...float64) {
	for i := range q.N {
		x := v[i]
		if q.Lo < q.Hi {
			x = min(max(x, q.Lo), q.Hi)
		}
		var u uint32
		switch q.Kind {
		case Float:
			u = math.Float32bits(float32(x))
		case Int:
			u = uint32(int32(min(max(math.Round(x), math.MinInt32), math.MaxInt32)))
		case Uint:
			u = uint32(min(max(math.Round(x), 0), math.MaxUint32))
		case Bool:
			if x != 0 {
				u = 1
			}
		}
		binary.BigEndian.PutUint32(p.b[q.Offset+4*i:], u)
	}
}

// Entry is one effect drawn over one module this frame.
type Entry struct {
	// X0, X1 are content pixels, X1 exclusive
	X0, X1 int
	// State is HOVER and PRESS bits
	State uint8
	// Since is the time since State changed, or since the trigger
	Since  time.Duration
	Params Params
	// Pointer entries answer the pointer, hover and press; when the strip
	// is short they are the last to go
	Pointer bool
}

// state bits, as pawbar_v1.slang has them
const (
	Hover uint8 = 1
	Press uint8 = 2
)

const (
	format     = 1
	fieldBytes = 2
	entryBytes = 12
	maxEntries = 255
)

// encode writes entries into the strip in order and returns how many fit.
// Entries without an effect are skipped. When everything does not fit, bulk
// data goes first, then entries from the end, pointer entries last.
func encode(enc *shader.Encoder, entries []Entry) int {
	data := enc.Data()
	var use []Entry
	for _, e := range entries {
		if e.Params.id != 0 && len(use) < maxEntries {
			use = append(use, e)
		}
	}
	room := min(len(data), 0xffff)
	need := func(bulk bool) int {
		n := len(use) * entryBytes
		for _, e := range use {
			n += len(e.Params.b)
			if bulk {
				for _, b := range e.Params.bulk {
					n += len(b)
				}
			}
		}
		return n
	}
	bulk := true
	if need(true) > room {
		bulk = false
	}
	for len(use) > 0 && need(false) > room {
		// the last entry that does not answer the pointer, else the last
		drop := len(use) - 1
		for i := len(use) - 1; i >= 0; i-- {
			if !use[i].Pointer {
				drop = i
				break
			}
		}
		use = slices.Delete(use, drop, drop+1)
	}
	off := len(use) * entryBytes
	for i, e := range use {
		t := data[i*entryBytes:]
		shader.PutU16(t[0:], clampU16(e.X0))
		shader.PutU16(t[2:], clampU16(e.X1))
		t[4] = e.Params.id
		t[5] = e.State
		shader.PutU16(t[6:], clampU16(int(e.Since/time.Millisecond)))
		shader.PutU16(t[8:], uint16(off))
		t[10], t[11] = 0, 0
		off += copy(data[off:], e.Params.b)
	}
	// bulk bytes after every block, each block pointing at its own
	pblock := len(use) * entryBytes
	for _, e := range use {
		for _, q := range e.Params.decl.Params {
			if q.Kind != Bulk {
				continue
			}
			at := data[pblock+q.Offset:]
			var b []byte
			if bulk {
				b = e.Params.bulk[q.Offset]
			}
			shader.PutU16(at[0:], uint16(off))
			shader.PutU16(at[2:], uint16(len(b)))
			off += copy(data[off:], b)
		}
		pblock += len(e.Params.b)
	}
	f := enc.Fields()
	f[0], f[1] = format, byte(len(use))
	enc.Seal()
	return len(use)
}

func clampU16(v int) uint16 { return uint16(min(max(v, 0), 0xffff)) }

// Painter keeps the strip the pipeline reads.
type Painter struct {
	vx    *vaxis.Vaxis
	strip *vaxis.DataStrip
	enc   *shader.Encoder
}

func NewPainter(vx *vaxis.Vaxis) *Painter { return &Painter{vx: vx} }

// Draw places this frame's strip. Call it every frame before Render, with
// no entries too: like any vaxis graphic, a frame without it deletes it.
func (p *Painter) Draw(entries []Entry) {
	w := p.vx.Size().XPixel
	if w <= 0 {
		return
	}
	if p.strip == nil || len(p.strip.Pixels()) != w*3 {
		if p.strip != nil {
			p.strip.Destroy()
			p.strip = nil
		}
		s, err := p.vx.NewDataStrip(w)
		if err != nil {
			return
		}
		enc, err := shader.NewEncoder(s.Pixels(), fieldBytes)
		if err != nil {
			s.Destroy()
			return
		}
		p.strip, p.enc = s, enc
	}
	encode(p.enc, entries)
	p.strip.Draw(0, 0)
}
