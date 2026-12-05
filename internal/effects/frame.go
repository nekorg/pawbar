package effects

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/nekorg/katnip/shader"
	"go.rockorager.dev/vaxis"
)

// Set is the effects a pipeline holds, by name.
type Set struct {
	effects []loaded
	ids     map[string]uint8
	// Theme resolves "@name" colour defaults, linear rgb. Unresolved ones
	// stay black.
	Theme func(name string) ([3]float64, bool)
}

func newSet(effects []loaded) *Set {
	s := &Set{effects: effects, ids: map[string]uint8{}}
	for i, l := range effects {
		s.ids[l.Name] = uint8(i + 1)
	}
	return s
}

type manifest struct {
	Version int             `json:"version"`
	Effects []manifestEntry `json:"effects"`
}

type manifestEntry struct {
	Name string `json:"name"`
	Decl Decl   `json:"decl"`
}

func (s *Set) save(path string) error {
	m := manifest{Version: manifestVer}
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
	return newSet(effects), nil
}

// Has reports whether the set loaded the effect. A nil set has none.
func (s *Set) Has(name string) bool {
	if s == nil {
		return false
	}
	_, ok := s.ids[name]
	return ok
}

// Params is one block of values for an effect, defaults filled in.
type Params struct {
	id   uint8
	decl *Decl
	b    []byte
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
	p := Params{id: id, decl: d, b: make([]byte, d.Size())}
	for _, q := range d.Params {
		if q.Color != "" {
			c := s.color(q.Color)
			p.put(q, c[0], c[1], c[2], 1)
			continue
		}
		v := make([]float64, q.N)
		for i := range v {
			v[i] = q.Default
		}
		p.put(q, v...)
	}
	return p, true
}

func (s *Set) color(def string) [3]float64 {
	if def[0] == '#' {
		var c [3]float64
		for i := range c {
			n, _ := strconv.ParseUint(def[1+2*i:3+2*i], 16, 8)
			c[i] = linear(float64(n) / 255)
		}
		return c
	}
	if s.Theme != nil {
		if c, ok := s.Theme(def[1:]); ok {
			return c
		}
	}
	return [3]float64{}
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
	p.put(q, linear(r), linear(g), linear(b), a)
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
	// Since is the time since State changed
	Since  time.Duration
	Params Params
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
// Entries without an effect are skipped.
func encode(enc *shader.Encoder, entries []Entry) int {
	data := enc.Data()
	var use []Entry
	for _, e := range entries {
		if e.Params.id != 0 && len(use) < maxEntries {
			use = append(use, e)
		}
	}
	// the table goes first, so each entry that fits shrinks the room left
	// for parameters; drop from the back until both fit
	for len(use) > 0 {
		need := len(use) * entryBytes
		for _, e := range use {
			need += len(e.Params.b)
		}
		if need <= len(data) && need <= 0xffff {
			break
		}
		use = use[:len(use)-1]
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
