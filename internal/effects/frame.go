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
	"sync"
	"time"

	"github.com/nekorg/katnip/shader"
	"github.com/nekorg/pawbar/internal/logging"
	"go.rockorager.dev/vaxis"
)

// Set is the effects a pipeline holds, by name.
type Set struct {
	effects []loaded
	ids     map[string]uint8
	// known effects left out of the pipeline
	missing map[string]bool
	persist bool
	// the pipeline has the update pass, and gives out slots or bulk pages
	store, slots, pages bool
	hasBg, hasBgPost    bool
	// the pipeline has the tick group, see TickOn
	ticks bool
	// half life of the history image in ms, 0 for none
	history int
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
	Version   int             `json:"version"`
	Effects   []manifestEntry `json:"effects"`
	LeftOut   []string        `json:"left_out,omitempty"`
	Persist   bool            `json:"persist,omitempty"`
	Store     bool            `json:"store,omitempty"`
	Slots     bool            `json:"slots,omitempty"`
	Pages     bool            `json:"pages,omitempty"`
	History   int             `json:"history,omitempty"`
	HasBg     bool            `json:"has_bg,omitempty"`
	HasBgPost bool            `json:"has_bg_post,omitempty"`
	Ticks     bool            `json:"ticks,omitempty"`
}

type manifestEntry struct {
	Name string `json:"name"`
	Decl Decl   `json:"decl"`
}

func (s *Set) save(path string) error {
	m := manifest{
		Version: manifestVer, Persist: s.persist, Store: s.store, Slots: s.slots,
		Pages: s.pages, History: s.history, HasBg: s.hasBg, HasBgPost: s.hasBgPost,
		Ticks: s.ticks,
	}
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
	tmp, err := os.CreateTemp(filepath.Dir(path), ".effects-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, writeErr := tmp.Write(b)
	closeErr := tmp.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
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
	s.persist, s.store, s.slots, s.pages, s.history = m.Persist, m.Store, m.Slots, m.Pages, m.History
	s.hasBg, s.hasBgPost = m.HasBg, m.HasBgPost
	s.ticks = m.Ticks
	return s, nil
}

// Ticks reports whether the pipeline has the tick group, see TickOn.
func (s *Set) Ticks() bool { return s != nil && s.ticks }

// NeedsFrames reports whether d stands still unless Go keeps drawing. The tick
// group is enough for an Animated effect that only reads kitty's clock.
func (s *Set) NeedsFrames(d *Decl) bool {
	return d.Animated && !Paused() && (d.UsesClock || !s.Ticks())
}

// HasBg reports whether the installed pipeline includes the backdrop pass.
func (s *Set) HasBg() bool { return s != nil && s.hasBg }

// Stage reports the pipeline stage of the named effect, or StageFx if unknown.
func (s *Set) Stage(name string) Stage {
	if s == nil {
		return StageFx
	}
	id, ok := s.ids[name]
	if !ok {
		return StageFx
	}
	return s.effects[id-1].Decl.EffectiveStage()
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
	// effects with State: whose slots, and what Go set of them
	owner *owner
	state stateVals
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
	if len(d.State) > 0 || d.HasBulk() {
		p.owner = &owner{}
	}
	if len(d.State) > 0 {
		p.state = newStateVals(d)
	}
	for _, q := range d.Params {
		switch {
		case q.Kind == Bulk:
		case q.Color != "" && q.Color[0] == '@':
			p.names[q.Offset] = q.Color[1:]
		case q.Color != "":
			c := [4]float64{3: 1}
			for i := range len(q.Color) / 2 {
				n, _ := strconv.ParseUint(q.Color[1+2*i:3+2*i], 16, 8)
				c[i] = float64(n) / 255
			}
			p.putColor(q, c[0], c[1], c[2], c[3])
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
		// a name without a colour is alpha 0, like a parameter left out
		var r, g, b, a float64
		if p.set.Theme != nil {
			if tr, tg, tb, ok := p.set.Theme(name); ok {
				r, g, b, a = tr, tg, tb, 1
			}
		}
		p.putColor(q, r, g, b, a)
	}
}

// Decl is what the effect declares, nil for zero Params.
func (p Params) Decl() *Decl { return p.decl }

// Name is the effect's name, empty for zero Params.
func (p Params) Name() string {
	if p.decl == nil || p.set == nil || p.id == 0 || int(p.id) > len(p.set.effects) {
		return ""
	}
	return p.set.effects[p.id-1].Name
}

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
	c.state = stateVals{slices.Clone(p.state.v), slices.Clone(p.state.n)}
	c.resolve()
	return c
}

// current is p with its theme colours looked up again. kitty answers for
// palette colours late, after most snapshots are taken.
func (p Params) current() Params {
	if len(p.names) == 0 {
		return p
	}
	return p.Snapshot()
}

// Equal reports whether two blocks would draw the same.
func (p Params) Equal(o Params) bool {
	if p.id != o.id || !bytes.Equal(p.b, o.b) || len(p.bulk) != len(o.bulk) ||
		p.owner != o.owner || !slices.Equal(p.state.n, o.state.n) {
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

// SetTheme binds a float3 or float4 parameter to a theme colour name ("@name"
// or "name") and resolves it immediately.
func (p Params) SetTheme(param, name string) error {
	if p.decl == nil {
		return fmt.Errorf("effects: no effect to set %s on", param)
	}
	q, ok := p.decl.Param(param)
	if !ok || q.Kind != Float || q.N < 3 {
		return fmt.Errorf("effects: %s is not a colour", param)
	}
	if len(name) > 0 && name[0] == '@' {
		name = name[1:]
	}
	p.names[q.Offset] = name
	p.resolve()
	return nil
}

// SetColorHex sets a float3 or float4 parameter from "#rrggbb" or "#rrggbbaa".
func (p Params) SetColorHex(param, hex string) error {
	if len(hex) != 7 && len(hex) != 9 || hex[0] != '#' {
		return fmt.Errorf("effects: invalid colour %q", hex)
	}
	var c [4]float64
	c[3] = 1
	n := (len(hex) - 1) / 2
	for i := range n {
		v, err := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		if err != nil {
			return fmt.Errorf("effects: invalid colour %q", hex)
		}
		c[i] = float64(v) / 255
	}
	return p.SetColor(param, c[0], c[1], c[2], c[3])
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

// WholePanel as X1 also covers the pixels beside the first and last cell
const WholePanel = 0xffff

// Entry is one effect drawn over one module this frame.
type Entry struct {
	// X0, X1 are content pixels, X1 exclusive
	X0, X1 int
	// Y0, Y1 are panel pixels, Y1 exclusive; Y1 == 0 spans the full panel height
	Y0, Y1 int
	// PadL, PadR are horizontal pixel padding insets passed to shaders as c.pad_px
	PadL, PadR int
	// State is HOVER and PRESS bits
	State uint8
	// Hover and Press are CPU-eased 0..1 values when Eased is true; when false
	// they fall back to binary 0/1 from State bits.
	Hover float32
	Press float32
	Eased bool
	// ClipID groups entries belonging to the same module/group so StageFx
	// entries bind to their StageBg shape's mask() in O(1).
	ClipID uint32
	// FallbackClipID is tried if no StageBg mask matches ClipID (e.g. enclosing group pill).
	FallbackClipID uint32
	// ActiveRect and HoverRect carry spring-eased child bounds (x0, y0, x1, y1) when present.
	HasActive  bool
	ActiveRect [4]int
	HasHover   bool
	HoverRect  [4]int
	// Since is the time since State changed, or since the trigger
	Since time.Duration
	// Triggered is when the effect was last triggered, zero when never
	Triggered time.Time
	Params    Params
	// Pointer entries answer the pointer, hover and press; when the strip
	// is short they are the last to go
	Pointer bool
	// Content changes whenever what the entry covers does. Effects that
	// read history get frames while it fades.
	Content uint64

	// the state block and first slot, the painter's
	state []byte
	slots int
}

func (e *Entry) auxBytes() int {
	if e.Params.decl == nil || !e.Params.decl.UsesRects || (!e.HasActive && !e.HasHover) {
		return 0
	}
	n := 1
	if e.HasActive {
		n += 8
	}
	if e.HasHover {
		n += 8
	}
	return n
}

// block is the bytes of the entry's parameter, state, and optional aux blocks
func (e *Entry) block() int { return len(e.Params.b) + len(e.state) + e.auxBytes() }

// state bits, as pawbar_v1.slang has them
const (
	Hover uint8 = 1
	Press uint8 = 2
	// not for Entry.State, encode sets it
	statePaused uint8 = 0x80
)

const (
	format       = 5
	fieldBytes   = 4
	entryBytes   = 25
	flagBgActive = 1
	auxActive    = 1
	auxHover     = 2
	noClip       = 0xff
	maxEntries   = 255
	noSlots      = 0xffff
	// bit 15 of a Bulk's length marks an offset into the paged store
	bulkPagedFlag = 0x8000
	// most slots a panel gives out
	maxPanelSlots = 1024
	// target bulk page size and total paged bulk capacity per panel
	minPageTexels    = 16
	targetPageTexels = 256
	targetBulkBytes  = 24576
	// the store's 8 bit height field
	maxStoreHeight = 0xffff
	// history fades to nothing in about this many half lives
	historyHalves = 8
)

type bulkRef struct {
	entry    int
	paramOff int
}

type bulkLoc struct {
	paged bool
	off   int
	n     int
}

// encode writes entries into the strip in order and returns how many fit.
// Entries without an effect are skipped. When everything does not fit, bulk
// data goes first, then entries from the end, pointer entries last.
func encode(enc *shader.Encoder, entries []Entry) int {
	n := encodeWith(enc, entries, 0, nil, nil, nil)
	enc.Seal()
	return n
}

func encodeWith(
	enc *shader.Encoder,
	entries []Entry,
	dataOff int,
	spill func(*owner, int, []byte) (int, bool),
	unspill func(*owner, int),
	lost func(p Params, n int),
) int {
	data := enc.Data()
	f := enc.Fields()
	room := min(len(data), 0xffff) - dataOff
	if room <= 0 {
		f[0], f[1], f[2], f[3] = format, 0, 0, 255
		return 0
	}
	var use []Entry
	for _, e := range entries {
		if e.Params.id != 0 && len(use) < maxEntries {
			use = append(use, e)
		}
	}
	baseNeed := func() int {
		n := len(use) * entryBytes
		for _, e := range use {
			n += e.block()
		}
		return n
	}
	dropped := false
	for len(use) > 0 && baseNeed() > room {
		dropped = true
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
	// spill largest bulks into the paged store (or drop them) until inline fits
	rem := room - baseNeed()
	if dropped {
		rem = 0
	}
	type pendingBulk struct {
		ref  bulkRef
		data []byte
	}
	var bulks []pendingBulk
	totalBulk := 0
	for i, e := range use {
		for _, q := range e.Params.decl.Params {
			if q.Kind != Bulk {
				continue
			}
			if b := e.Params.bulk[q.Offset]; len(b) > 0 {
				bulks = append(bulks, pendingBulk{bulkRef{i, q.Offset}, b})
				totalBulk += len(b)
			}
		}
	}
	placed := make(map[bulkRef]bulkLoc, len(bulks))
	if totalBulk > rem {
		slices.SortFunc(bulks, func(a, b pendingBulk) int { return len(b.data) - len(a.data) })
		for _, pb := range bulks {
			if totalBulk <= rem {
				break
			}
			totalBulk -= len(pb.data)
			if spill != nil {
				if off, ok := spill(use[pb.ref.entry].Params.owner, pb.ref.paramOff, pb.data); ok {
					placed[pb.ref] = bulkLoc{paged: true, off: off, n: len(pb.data)}
					continue
				}
			}
			placed[pb.ref] = bulkLoc{n: 0}
			if lost != nil {
				lost(use[pb.ref.entry].Params, len(pb.data))
			}
		}
	}
	// keep StageFg entries after StageFx so the single dispatcher loop runs fg last
	slices.SortStableFunc(use, func(a, b Entry) int {
		return stageOrder(a.Params.decl.EffectiveStage()) - stageOrder(b.Params.decl.EffectiveStage())
	})

	// resolve O(1) clip_idx for each StageFx entry to its matching masked StageBg entry
	clipIdx := make([]uint8, len(use))
	for i := range clipIdx {
		clipIdx[i] = noClip
	}
	findMask := func(id uint32) uint8 {
		if id == 0 {
			return noClip
		}
		for j := len(use) - 1; j >= 0; j-- {
			m := use[j]
			if m.Params.decl != nil && m.Params.decl.HasMask && m.Params.decl.EffectiveStage() == StageBg && m.ClipID == id {
				return uint8(j)
			}
		}
		return noClip
	}
	for i, e := range use {
		if e.Params.decl == nil || e.Params.decl.EffectiveStage() != StageFx {
			continue
		}
		if e.ClipID != 0 {
			if idx := findMask(e.ClipID); idx != noClip {
				clipIdx[i] = idx
				continue
			}
			if idx := findMask(e.FallbackClipID); idx != noClip {
				clipIdx[i] = idx
			}
			continue
		}
		if idx := findMask(e.FallbackClipID); idx != noClip {
			clipIdx[i] = idx
			continue
		}
		for j := len(use) - 1; j >= 0; j-- {
			m := use[j]
			if m.Params.decl == nil || !m.Params.decl.HasMask || m.Params.decl.EffectiveStage() != StageBg {
				continue
			}
			if m.X0 == e.X0 && m.X1 == e.X1 && m.Y0 == e.Y0 && m.Y1 == e.Y1 {
				clipIdx[i] = uint8(j)
				break
			}
		}
	}

	off := len(use) * entryBytes
	now := time.Now()
	paused := Paused()
	for i, e := range use {
		t := data[dataOff+i*entryBytes:]
		shader.PutU16(t[0:], clampU16(e.X0))
		shader.PutU16(t[2:], clampU16(e.X1))
		t[4] = e.Params.id
		t[5] = e.State
		shader.PutU16(t[6:], clampU16(int(e.Since/time.Millisecond)))
		trig := uint16(0xffff)
		if !e.Triggered.IsZero() {
			trig = clampU16(int(now.Sub(e.Triggered) / time.Millisecond))
		}
		if d := e.Params.decl; paused && d != nil && d.Animated {
			// ages would step with every redraw, so they read as long ago
			t[5] |= statePaused
			shader.PutU16(t[6:], 0xffff)
			if d.Linger == 0 {
				trig = 0xffff
			}
		}
		shader.PutU16(t[23:], trig)
		shader.PutU16(t[8:], uint16(dataOff+off))
		slots := noSlots
		if e.state != nil && e.slots >= 0 {
			slots = e.slots
		}
		shader.PutU16(t[10:], uint16(slots))
		shader.PutU16(t[12:], clampU16(e.Y0))
		shader.PutU16(t[14:], clampU16(e.Y1))
		t[16] = uint8(min(max(e.PadL, 0), 255))
		t[17] = uint8(min(max(e.PadR, 0), 255))
		hv, pr := e.Hover, e.Press
		if !e.Eased {
			if e.State&Hover != 0 {
				hv = 1
			}
			if e.State&Press != 0 {
				pr = 1
			}
		}
		t[18] = clampU8Float(hv)
		t[19] = clampU8Float(pr)
		t[20] = clipIdx[i]
		off += copy(data[dataOff+off:], e.Params.b)
		off += copy(data[dataOff+off:], e.state)
		if e.auxBytes() > 0 {
			shader.PutU16(t[21:], uint16(dataOff+off))
			var rf uint8
			if e.HasActive {
				rf |= auxActive
			}
			if e.HasHover {
				rf |= auxHover
			}
			data[dataOff+off] = rf
			off++
			if e.HasActive {
				shader.PutU16(data[dataOff+off:], clampU16(e.ActiveRect[0]))
				shader.PutU16(data[dataOff+off+2:], clampU16(e.ActiveRect[1]))
				shader.PutU16(data[dataOff+off+4:], clampU16(e.ActiveRect[2]))
				shader.PutU16(data[dataOff+off+6:], clampU16(e.ActiveRect[3]))
				off += 8
			}
			if e.HasHover {
				shader.PutU16(data[dataOff+off:], clampU16(e.HoverRect[0]))
				shader.PutU16(data[dataOff+off+2:], clampU16(e.HoverRect[1]))
				shader.PutU16(data[dataOff+off+4:], clampU16(e.HoverRect[2]))
				shader.PutU16(data[dataOff+off+6:], clampU16(e.HoverRect[3]))
				off += 8
			}
		} else {
			shader.PutU16(t[21:], 0)
		}
	}
	// bulk bytes after every block, each block pointing at its own
	pblock := len(use) * entryBytes
	for i, e := range use {
		for _, q := range e.Params.decl.Params {
			if q.Kind != Bulk {
				continue
			}
			at := data[dataOff+pblock+q.Offset:]
			ref := bulkRef{i, q.Offset}
			if loc, ok := placed[ref]; ok {
				if loc.paged {
					shader.PutU16(at[0:], uint16(loc.off))
					shader.PutU16(at[2:], uint16(loc.n)|bulkPagedFlag)
				} else {
					shader.PutU16(at[0:], uint16(dataOff+off))
					shader.PutU16(at[2:], 0)
				}
				continue
			}
			if unspill != nil {
				unspill(e.Params.owner, q.Offset)
			}
			b := e.Params.bulk[q.Offset]
			shader.PutU16(at[0:], uint16(dataOff+off))
			shader.PutU16(at[2:], uint16(len(b)))
			off += copy(data[dataOff+off:], b)
		}
		pblock += e.block()
	}
	f[0], f[1], f[2], f[3] = format, byte(len(use)), 0, 255
	return len(use)
}

func stageOrder(s Stage) int {
	switch s {
	case StageBg:
		return 0
	case StageBgPost:
		return 1
	case StageFg:
		return 3
	default:
		return 2
	}
}

func clampU8Float(v float32) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 255
	}
	return uint8(math.Round(float64(v) * 255))
}

func clampU16(v int) uint16 { return uint16(min(max(v, 0), 0xffff)) }

// Painter keeps the strip the pipeline reads.
type Painter struct {
	vx    *vaxis.Vaxis
	set   *Set
	strip *vaxis.DataStrip
	enc   *shader.Encoder
	// the store, when the pipeline keeps state or history and the panel
	// fits one. kept is the same store across layouts, it counts the
	// generations
	store, kept *shader.Store
	h           int
	slots       slots
	pages       bulkPages
	resend      resend
	// frames are needed until then
	until time.Time
	// what history and Pixels+Settle effects covered last frame
	content   uint64
	pixelsSig uint64
	bgActive  bool
	bgAlpha   uint8
}

func NewPainter(vx *vaxis.Vaxis, set *Set) *Painter {
	p := &Painter{vx: vx, set: set, bgAlpha: 255}
	p.slots.reset(0)
	p.pages.reset(0, 0)
	return p
}

// SetBackdrop enables or disables multi-pass bg stage compositing and sets the
// base canvas opacity (0..1) for the bg pass.
func (p *Painter) SetBackdrop(active bool, alpha float64) {
	p.bgActive = active && p.set.HasBg()
	p.bgAlpha = clampU8Float(float32(alpha))
}

// layout gets the strip and store ready for a w by h px panel
func (p *Painter) layout(w, h int) bool {
	if p.strip != nil && len(p.strip.Pixels()) == w*3 && p.h == h {
		return true
	}
	if p.strip != nil {
		p.strip.Destroy()
		p.strip = nil
	}
	p.h = h
	fields := fieldBytes
	p.store = nil
	if p.set.store && h >= 2 && h <= maxStoreHeight {
		slotTexels := 0
		if p.set.slots {
			slotTexels = min(maxPanelSlots, (h/2)*w-1)
		}
		pageTexels, maxPages := 0, 0
		if p.set.pages {
			maxFieldPx := (shader.MaxFieldBytes + 2) / 3
			avail := (w - shader.HeaderPixels - maxFieldPx) / 4
			if avail >= minPageTexels {
				pageTexels = min(targetPageTexels, avail)
				pb := pageTexels * 3
				want := (targetBulkBytes + pb - 1) / pb
				maxPages = min(shader.MaxStorePages-fieldBytes, min(want, 0xffff/pb))
			}
		}
		l := shader.StoreLayout{
			Width:      w,
			Height:     h,
			PageTexels: pageTexels,
			SlotTexels: slotTexels,
			FieldBase:  fieldBytes,
			MaxPages:   maxPages,
		}
		var err error
		if p.kept == nil {
			p.kept, err = shader.NewStore(l)
		} else {
			err = p.kept.Relayout(l)
		}
		if err == nil {
			p.store, fields = p.kept, fieldBytes+p.kept.FieldBytes()
		}
	}
	capacity := 0
	if p.store != nil && p.set.slots {
		capacity = p.store.Layout().SlotTexels
	}
	p.slots.reset(capacity)
	if p.store != nil && p.store.Pages() > 0 {
		p.pages.reset(p.store.Pages(), p.store.PageBytes())
	} else {
		p.pages.reset(0, 0)
	}
	s, err := p.vx.NewDataStrip(w)
	if err != nil {
		return false
	}
	enc, err := shader.NewEncoder(s.Pixels(), fields)
	if err != nil {
		s.Destroy()
		return false
	}
	p.strip, p.enc = s, enc
	return true
}

// lostData has the effects already warned about
var lostData sync.Map

func (p *Painter) lost(v Params, n int) {
	if _, told := lostData.LoadOrStore(v.Name(), true); told {
		return
	}
	without := ""
	if !p.set.persist {
		without = " without persist support"
	}
	logging.Log.Warn().Msgf("effects: %s gets no data, its %d bytes do not fit on a panel %d px wide%s", v.Name(), n, len(p.strip.Pixels())/3, without)
}

// Due is when to call Draw again even though nothing changed, zero for never.
func (p *Painter) Due() time.Time { return p.resend.at }

// Draw places this frame's strip. Call it every frame before Render, with
// no entries too: like any vaxis graphic, a frame without it deletes it.
// It reports whether state or history still moves and wants another frame.
func (p *Painter) Draw(entries []Entry) bool {
	sz := p.vx.Size()
	if sz.XPixel <= 0 || !p.layout(sz.XPixel, sz.YPixel) {
		return false
	}
	now := time.Now()
	live := p.store != nil
	var content, pixelsSig uint64
	pixelsSettle := 0
	for i := range entries {
		e := &entries[i]
		e.Params = e.Params.current()
		d := e.Params.decl
		if d == nil {
			continue
		}
		if d.History > 0 && live {
			content = content*31 + e.Content + uint64(e.X0)<<32 + uint64(e.X1)
		}
		if d.Pixels && d.Settle > 0 && live {
			pixelsSig = pixelsSig*31 + e.Content + uint64(e.X0)<<32 + uint64(e.X1)<<16 + uint64(e.State)
			for _, b := range e.Params.b {
				pixelsSig = pixelsSig*31 + uint64(b)
			}
			for _, n := range e.Params.state.n {
				pixelsSig = pixelsSig*31 + uint64(n)
			}
			pixelsSettle = max(pixelsSettle, d.Settle)
		} else if d.Update && d.Settle > 0 && live {
			pixelsSig = pixelsSig*31 + uint64(e.Params.id)<<8 + uint64(e.State)
			pixelsSettle = max(pixelsSettle, d.Settle)
		}
		if e.Params.owner == nil || len(d.State) == 0 {
			continue
		}
		e.state = make([]byte, stateBytes*d.Slots())
		var until time.Time
		e.slots, until = p.slots.fill(e.Params, e.state, now, live && p.set.slots)
		if until.After(p.until) {
			p.until = until
		}
	}
	if content != p.content {
		p.content = content
		if t := now.Add(historyHalves * time.Duration(p.set.history) * time.Millisecond); t.After(p.until) {
			p.until = t
		}
	}
	if pixelsSig != p.pixelsSig {
		p.pixelsSig = pixelsSig
		if pixelsSettle > 0 {
			if t := now.Add(time.Duration(pixelsSettle) * time.Millisecond); t.After(p.until) {
				p.until = t
			}
		}
	}
	p.slots.sweep()
	dataOff := 0
	var spill func(*owner, int, []byte) (int, bool)
	if p.store != nil && p.store.Pages() > 0 {
		dataOff = p.store.PageBytes()
		spill = func(o *owner, paramOff int, data []byte) (int, bool) {
			return p.pages.put(p.store, o, paramOff, data)
		}
	}
	p.pages.shown, p.pages.changed = false, false
	encodeWith(p.enc, entries, dataOff, spill, p.pages.drop, p.lost)
	if p.bgActive {
		f := p.enc.Fields()
		f[2] |= flagBgActive
		f[3] = p.bgAlpha
	}
	p.pages.sweep()
	if p.store != nil {
		p.resend.before(p.store, now, p.pages.shown, p.pages.changed)
		_, active := p.store.Next(now)
		_ = p.store.Encode(now, p.enc.Fields()[fieldBytes:], p.enc.Data())
		if active {
			if t := now.Add(2 * frame); t.After(p.until) {
				p.until = t
			}
		}
		if p.resend.after(p.store, now) {
			if t := now.Add(2 * frame); t.After(p.until) {
				p.until = t
			}
		} else if next, ok := p.store.Next(now); ok {
			if t := next.Add(2 * frame); t.After(p.until) {
				p.until = t
			}
		}
	}
	p.enc.Seal()
	p.strip.Draw(0, 0)
	// a frame past the moment, the shader eases on its own clock
	return p.until.Add(2 * frame).After(now)
}

// one frame at 60 Hz
const frame = time.Second / 60
