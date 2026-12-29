package effects

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
)

// Kind is the scalar type of a parameter.
type Kind string

const (
	Float Kind = "float"
	Int   Kind = "int"
	Uint  Kind = "uint"
	Bool  Kind = "bool"
	// Bulk is a byte array from Go, carried in the strip
	Bulk Kind = "bulk"
)

// Param is one field of an effect's Params struct.
type Param struct {
	Name string `json:"name"`
	Kind Kind   `json:"kind"`
	// components, 1 to 4
	N int `json:"n"`
	// Default for every component
	Default float64 `json:"default,omitempty"`
	// Color default for a float3 or float4: "@name", "#rrggbb" or "#rrggbbaa"
	Color string `json:"color,omitempty"`
	// Range clamps, when Lo < Hi
	Lo float64 `json:"lo,omitempty"`
	Hi float64 `json:"hi,omitempty"`
	// Max is a Bulk's most bytes
	Max int `json:"max,omitempty"`
	// Offset into the effect's parameter block
	Offset int `json:"offset"`
}

// Size is the parameter's bytes in the parameter block. A Bulk takes 4 there,
// its offset and length; the bytes go after every block.
func (p Param) Size() int { return 4 * p.N }

// Mode is how a State field changes.
type Mode string

const (
	// Own fields change only in the effect's update
	Own Mode = ""
	// SetOnce fields take what Go sets, once per set
	SetOnce Mode = "set"
	// Target fields ease toward what Go sets
	Target Mode = "target"
	// Age fields read saturating seconds since Go last wrote AgeOf
	Age Mode = "age"
)

// StateField is one field of an effect's State struct.
type StateField struct {
	Name string `json:"name"`
	// components, 1 to 4, a slot each (Age fields take no slots)
	N    int  `json:"n"`
	Mode Mode `json:"mode,omitempty"`
	// AgeOf names the Set or Target field an Age field tracks
	AgeOf string `json:"age_of,omitempty"`
	// Half is a Target's half life in ms
	Half    int     `json:"half,omitempty"`
	Default float64 `json:"default,omitempty"`
	// Lo and Hi are the range the 16 bits cover
	Lo float64 `json:"lo"`
	Hi float64 `json:"hi"`
	// Slot of the first component, from the effect's first (or target's for Age)
	Slot int `json:"slot"`
}

// Step is the smallest change the field keeps.
func (f StateField) Step() float64 { return (f.Hi - f.Lo) / 65535 }

// Stage is the pipeline pass an effect runs in.
type Stage string

const (
	StageBg     Stage = "bg"
	StageBgPost Stage = "bg_post"
	StageFx     Stage = "fx"
	StageFg     Stage = "fg"
)

// Decl is what an effect file declares.
type Decl struct {
	Params []Param `json:"params"`
	Margin int     `json:"margin,omitempty"`
	// Stage is "bg", "bg_post", "fx" (default), or "fg"
	Stage Stage `json:"stage,omitempty"`
	// HasMask is true when a StageBg effect defines float mask(Ctx, Params[, State])
	HasMask bool `json:"has_mask,omitempty"`
	// UsesRects is true when the effect references active_rect/hover_rect/has_active/has_hover
	UsesRects bool `json:"uses_rects,omitempty"`
	// Animated effects need frames for as long as they are on screen
	Animated bool `json:"animated,omitempty"`
	// UsesClock is true when the effect may read ages that only Go advances
	UsesClock bool `json:"uses_clock,omitempty"`
	// Trigger is how many ms a triggered effect shows for, 0 when it is not
	// one; it needs frames for that long
	Trigger int `json:"trigger,omitempty"`
	// Linger is how many ms an effect keeps getting frames after a trigger,
	// drawing as usual the rest of the time
	Linger int `json:"linger,omitempty"`
	// State is kept between frames, a slot per component
	State []StateField `json:"state,omitempty"`
	// Update is whether the effect changes its state itself, every frame
	Update bool `json:"update,omitempty"`
	// Settle is how many ms an effect with Update moves after a set
	Settle int `json:"settle,omitempty"`
	// History is the half life in ms of the fading copy of the bar the
	// effect reads, 0 when it reads none
	History int `json:"history,omitempty"`
	// Pixels is whether the effect keeps per-pixel state via pixels()
	Pixels bool `json:"pixels,omitempty"`
}

// EffectiveStage returns d.Stage, defaulting to StageFx when empty.
func (d *Decl) EffectiveStage() Stage {
	if d == nil || d.Stage == "" {
		return StageFx
	}
	return d.Stage
}

// Slots is how many slots the state takes.
func (d *Decl) Slots() int {
	n := 0
	for _, f := range d.State {
		if f.Mode == Age {
			continue
		}
		n += f.N
	}
	return n
}

// Field finds a State field by name.
func (d *Decl) Field(name string) (StateField, bool) {
	for _, f := range d.State {
		if f.Name == name {
			return f, true
		}
	}
	return StateField{}, false
}

// Size is the bytes of one parameter block.
func (d *Decl) Size() int {
	n := 0
	for _, p := range d.Params {
		n += p.Size()
	}
	return n
}

// Param finds a parameter by name.
func (d *Decl) Param(name string) (Param, bool) {
	for _, p := range d.Params {
		if p.Name == name {
			return p, true
		}
	}
	return Param{}, false
}

// HasBulk reports whether the effect declares any Bulk parameter.
func (d *Decl) HasBulk() bool {
	for _, p := range d.Params {
		if p.Kind == Bulk {
			return true
		}
	}
	return false
}

// a parameter block has to fit a u16 offset with room for the table
const maxParamBytes = 1024

// slots one effect's state can take, each costs 8 strip bytes a module
const maxSlots = 64

const (
	defaultBulk = 256
	// fits in 15 bits (bit 15 flags paged store) and a bar's paged bulk area
	maxBulk = 16384
	// u16 ms in the table
	maxTrigger = 60000
)

var colorDefault = regexp.MustCompile(`^(@[a-z][a-z0-9_-]*|#[0-9a-fA-F]{6}([0-9a-fA-F]{2})?)$`)

type reflType struct {
	Kind        string     `json:"kind"`
	Name        string     `json:"name"`
	ScalarType  string     `json:"scalarType"`
	ElemCount   int        `json:"elementCount"`
	ElementType *reflType  `json:"elementType"`
	Fields      []reflVar  `json:"fields"`
	UserAttribs []reflAttr `json:"userAttribs"`
}

type reflVar struct {
	Name        string     `json:"name"`
	Type        reflType   `json:"type"`
	UserAttribs []reflAttr `json:"userAttribs"`
}

type reflAttr struct {
	Name string            `json:"name"`
	Args []json.RawMessage `json:"arguments"`
}

// parseDecl reads the declaration out of slangc's reflection of the check
// stub, where the effect's Params is the uniform param and its State, when
// it has one, the uniform state. update, pixelsFn, and maskFn report whether
// the effect defines update, pixels, and mask.
func parseDecl(reflection []byte, param, state string, update, pixelsFn, maskFn bool) (Decl, error) {
	var r struct {
		Parameters []reflVar `json:"parameters"`
	}
	if err := json.Unmarshal(reflection, &r); err != nil {
		return Decl{}, fmt.Errorf("reading slangc's reflection: %v", err)
	}
	var params, st *reflVar
	for i := range r.Parameters {
		switch r.Parameters[i].Name {
		case param:
			params = &r.Parameters[i]
		case state:
			st = &r.Parameters[i]
		}
	}
	if params == nil || params.Type.Kind != "struct" {
		return Decl{}, errors.New("no Params struct")
	}
	return parseDeclVars(params, st, update, pixelsFn, maskFn)
}

func parseDeclVars(params, st *reflVar, update, pixelsFn, maskFn bool) (Decl, error) {
	if params == nil || params.Type.Kind != "struct" {
		return Decl{}, errors.New("no Params struct")
	}
	var d Decl
	paramsSettle := 0
	for _, a := range append(params.Type.UserAttribs, params.UserAttribs...) {
		switch a.Name {
		case "History":
			var ms int
			if len(a.Args) != 1 || json.Unmarshal(a.Args[0], &ms) != nil || ms < 1 || ms > maxTrigger {
				return Decl{}, fmt.Errorf("History takes a half life in ms from 1 to %d", maxTrigger)
			}
			d.History = ms
		case "Pixels":
			d.Pixels = true
		case "Settle":
			var ms int
			if len(a.Args) != 1 || json.Unmarshal(a.Args[0], &ms) != nil || ms < 1 || ms > maxTrigger {
				return Decl{}, fmt.Errorf("Settle takes ms from 1 to %d", maxTrigger)
			}
			paramsSettle = ms
		case "Margin":
			var m int
			if len(a.Args) != 1 || json.Unmarshal(a.Args[0], &m) != nil || m < 0 || m > 255 {
				return Decl{}, errors.New("Margin takes a pixel count from 0 to 255")
			}
			d.Margin = m
		case "Animated":
			d.Animated = true
		case "Trigger":
			var ms int
			if len(a.Args) != 1 || json.Unmarshal(a.Args[0], &ms) != nil || ms < 1 || ms > maxTrigger {
				return Decl{}, fmt.Errorf("Trigger takes a run in ms from 1 to %d", maxTrigger)
			}
			d.Trigger = ms
		case "Linger":
			var ms int
			if len(a.Args) != 1 || json.Unmarshal(a.Args[0], &ms) != nil || ms < 1 || ms > maxTrigger {
				return Decl{}, fmt.Errorf("Linger takes ms from 1 to %d", maxTrigger)
			}
			d.Linger = ms
		case "Stage":
			var st string
			if len(a.Args) != 1 || json.Unmarshal(a.Args[0], &st) != nil {
				return Decl{}, errors.New(`Stage takes "bg", "bg_post", "fx", or "fg"`)
			}
			switch Stage(st) {
			case StageBg, StageBgPost, StageFx, StageFg:
				d.Stage = Stage(st)
			default:
				return Decl{}, fmt.Errorf(`unknown Stage %q, valid: "bg", "bg_post", "fx", "fg"`, st)
			}
		}
	}
	if maskFn && d.EffectiveStage() != StageBg {
		return Decl{}, errors.New(`mask() is only valid on [Stage("bg")] effects`)
	}
	d.HasMask = maskFn
	if paramsSettle > 0 && !d.Pixels {
		return Decl{}, errors.New("Settle goes on State")
	}
	if d.Animated && d.Trigger > 0 {
		return Decl{}, errors.New("an effect is Animated or Trigger, not both")
	}
	if d.Trigger > 0 && d.Linger > 0 {
		return Decl{}, errors.New("an effect is Trigger or Linger, not both")
	}
	if d.Pixels && d.History > 0 {
		return Decl{}, errors.New("an effect is History or Pixels, not both")
	}
	off := 0
	for _, f := range params.Type.Fields {
		p, err := parseParam(f)
		if err != nil {
			return Decl{}, fmt.Errorf("Params.%s: %v", f.Name, err)
		}
		p.Offset = off
		off += p.Size()
		d.Params = append(d.Params, p)
	}
	if off > maxParamBytes {
		return Decl{}, fmt.Errorf("Params takes %d bytes, at most %d fit", off, maxParamBytes)
	}
	if st != nil {
		if err := parseState(&d, st); err != nil {
			return Decl{}, err
		}
	}
	stateSettle := d.Settle
	d.Settle = max(stateSettle, paramsSettle)
	d.Update = update
	switch {
	case update && st == nil:
		return Decl{}, errors.New("update needs a State struct")
	case update && !d.Animated && stateSettle == 0:
		return Decl{}, errors.New("an effect with update needs [Settle(ms)] on State, or [Animated]")
	case !update && stateSettle > 0:
		return Decl{}, errors.New("Settle is for effects with update")
	case d.Pixels && !pixelsFn:
		return Decl{}, errors.New("Pixels needs a pixels function")
	case !d.Pixels && pixelsFn:
		return Decl{}, errors.New("pixels needs [Pixels] on Params")
	case d.Pixels && !d.Animated && d.Trigger == 0 && d.Settle == 0:
		return Decl{}, errors.New("Pixels needs [Animated], [Trigger(ms)], or [Settle(ms)]")
	}
	return d, nil
}

func parseState(d *Decl, st *reflVar) error {
	if st.Type.Kind != "struct" {
		return errors.New("State is not a struct")
	}
	for _, a := range append(st.Type.UserAttribs, st.UserAttribs...) {
		switch a.Name {
		case "Settle":
			var ms int
			if len(a.Args) != 1 || json.Unmarshal(a.Args[0], &ms) != nil || ms < 1 || ms > maxTrigger {
				return fmt.Errorf("Settle takes ms from 1 to %d", maxTrigger)
			}
			d.Settle = ms
		case "Margin", "Animated", "Trigger", "Linger", "History", "Pixels":
			return fmt.Errorf("%s goes on Params", a.Name)
		}
	}
	slot := 0
	for _, f := range st.Type.Fields {
		sf, err := parseStateField(f)
		if err != nil {
			return fmt.Errorf("State.%s: %v", f.Name, err)
		}
		if sf.Mode != Age {
			sf.Slot = slot
			slot += sf.N
		}
		d.State = append(d.State, sf)
	}
	if len(d.State) == 0 {
		return errors.New("State has no fields")
	}
	for i := range d.State {
		f := &d.State[i]
		if f.Mode != Age {
			continue
		}
		target, ok := d.Field(f.AgeOf)
		if !ok {
			return fmt.Errorf("State.%s: Age references unknown field %q", f.Name, f.AgeOf)
		}
		if target.Mode != SetOnce && target.Mode != Target {
			return fmt.Errorf("State.%s: Age target %q must be Set or Target", f.Name, f.AgeOf)
		}
		f.Slot = target.Slot
	}
	if slot > maxSlots {
		return fmt.Errorf("State takes %d slots, at most %d", slot, maxSlots)
	}
	return nil
}

func parseStateField(f reflVar) (StateField, error) {
	sf := StateField{Name: f.Name, N: 1, Hi: 1}
	t := f.Type
	if t.Kind == "vector" && t.ElementType != nil && t.ElemCount >= 2 && t.ElemCount <= 4 {
		sf.N, t = t.ElemCount, *t.ElementType
	}
	if t.Kind != "scalar" && t.Kind != "vector" || t.ScalarType != "float32" {
		return sf, errors.New("state is float or float2 to float4")
	}
	given, ranged := false, false
	for _, a := range f.UserAttribs {
		switch a.Name {
		case "Set":
			if sf.Mode != Own {
				return sf, errors.New("a field can only have one of Set, Target, Age")
			}
			sf.Mode = SetOnce
		case "Target":
			if sf.Mode != Own {
				return sf, errors.New("a field can only have one of Set, Target, Age")
			}
			if len(a.Args) != 1 || json.Unmarshal(a.Args[0], &sf.Half) != nil || sf.Half < 1 || sf.Half > maxTrigger {
				return sf, fmt.Errorf("Target takes a half life in ms from 1 to %d", maxTrigger)
			}
			sf.Mode = Target
		case "Age":
			if sf.Mode != Own {
				return sf, errors.New("a field can only have one of Set, Target, Age")
			}
			if sf.N != 1 {
				return sf, errors.New("Age field must be scalar float")
			}
			var target string
			if len(a.Args) != 1 || json.Unmarshal(a.Args[0], &target) != nil || target == "" {
				return sf, errors.New("Age takes a State field name")
			}
			sf.Mode = Age
			sf.AgeOf = target
		case "Range":
			if len(a.Args) != 2 || json.Unmarshal(a.Args[0], &sf.Lo) != nil || json.Unmarshal(a.Args[1], &sf.Hi) != nil || sf.Lo >= sf.Hi {
				return sf, errors.New("Range takes a low and a higher high")
			}
			ranged = true
		case "Default":
			if len(a.Args) != 1 || json.Unmarshal(a.Args[0], &sf.Default) != nil {
				return sf, errors.New("Default takes one number")
			}
			given = true
		case "Color", "Max":
			return sf, fmt.Errorf("%s does not apply to state", a.Name)
		}
	}
	if sf.Mode == Age {
		if given || ranged {
			return sf, errors.New("Default and Range do not apply to Age")
		}
		sf.Hi = 0
		return sf, nil
	}
	if !given {
		sf.Default = sf.Lo
	}
	if sf.Default < sf.Lo || sf.Default > sf.Hi {
		return sf, fmt.Errorf("Default %v is outside Range", sf.Default)
	}
	return sf, nil
}

var kinds = map[string]Kind{"float32": Float, "int32": Int, "uint32": Uint, "bool": Bool}

func parseParam(f reflVar) (Param, error) {
	p := Param{Name: f.Name, N: 1}
	t := f.Type
	if t.Kind == "struct" && t.Name == "Bulk" {
		return parseBulk(p, f)
	}
	switch t.Kind {
	case "scalar":
	case "vector":
		if t.ElementType == nil || t.ElemCount < 2 || t.ElemCount > 4 {
			return p, errors.New("vectors go up to 4 components")
		}
		p.N, t = t.ElemCount, *t.ElementType
	default:
		return p, fmt.Errorf("%s is not a parameter type: float, int, uint, bool or vectors of them", t.Kind)
	}
	k, ok := kinds[t.ScalarType]
	if !ok {
		return p, fmt.Errorf("%s is not a parameter type: float, int, uint, bool or vectors of them", t.ScalarType)
	}
	p.Kind = k
	given := false
	for _, a := range f.UserAttribs {
		switch a.Name {
		case "Default":
			if k == Bool && p.N > 1 {
				return p, errors.New("Default does not apply to bool vectors")
			}
			if len(a.Args) != 1 || json.Unmarshal(a.Args[0], &p.Default) != nil {
				return p, errors.New("Default takes one number")
			}
			given = true
		case "Color":
			if k != Float || p.N < 3 {
				return p, errors.New("Color is for float3 and float4")
			}
			if len(a.Args) != 1 || json.Unmarshal(a.Args[0], &p.Color) != nil || !colorDefault.MatchString(p.Color) {
				return p, errors.New(`Color takes "@name", "#rrggbb" or "#rrggbbaa"`)
			}
		case "Max":
			return p, errors.New("Max is for Bulk")
		case "Range":
			if k == Bool {
				return p, errors.New("Range does not apply to bool")
			}
			if len(a.Args) != 2 || json.Unmarshal(a.Args[0], &p.Lo) != nil || json.Unmarshal(a.Args[1], &p.Hi) != nil || p.Lo >= p.Hi {
				return p, errors.New("Range takes a low and a higher high")
			}
		}
	}
	if p.Lo < p.Hi && !given {
		p.Default = p.Lo
	}
	if p.Lo < p.Hi && (p.Default < p.Lo || p.Default > p.Hi) {
		return p, fmt.Errorf("Default %v is outside Range", p.Default)
	}
	return p, nil
}

func parseBulk(p Param, f reflVar) (Param, error) {
	p.Kind, p.Max = Bulk, defaultBulk
	for _, a := range f.UserAttribs {
		switch a.Name {
		case "Max":
			if len(a.Args) != 1 || json.Unmarshal(a.Args[0], &p.Max) != nil || p.Max < 1 || p.Max > maxBulk {
				return p, fmt.Errorf("Max takes a byte count from 1 to %d", maxBulk)
			}
		case "Default", "Color", "Range":
			return p, fmt.Errorf("%s does not apply to Bulk", a.Name)
		}
	}
	return p, nil
}
