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
	// Color default for a float3 or float4: "@name" or "#rrggbb"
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

// Decl is what an effect file declares.
type Decl struct {
	Params []Param `json:"params"`
	Margin int     `json:"margin,omitempty"`
	// Animated effects need frames for as long as they are on screen
	Animated bool `json:"animated,omitempty"`
	// Trigger is how many ms a triggered effect shows for, 0 when it is not
	// one; it needs frames for that long
	Trigger int `json:"trigger,omitempty"`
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

// a parameter block has to fit a u16 offset with room for the table
const maxParamBytes = 1024

const (
	defaultBulk = 256
	// the whole strip is a few kB, one array cannot have all of it
	maxBulk = 4096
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
// stub, where the effect's Params is the uniform param.
func parseDecl(reflection []byte, param string) (Decl, error) {
	var r struct {
		Parameters []reflVar `json:"parameters"`
	}
	if err := json.Unmarshal(reflection, &r); err != nil {
		return Decl{}, fmt.Errorf("reading slangc's reflection: %v", err)
	}
	var params *reflVar
	for i := range r.Parameters {
		if r.Parameters[i].Name == param {
			params = &r.Parameters[i]
		}
	}
	if params == nil || params.Type.Kind != "struct" {
		return Decl{}, errors.New("no Params struct")
	}
	var d Decl
	for _, a := range append(params.Type.UserAttribs, params.UserAttribs...) {
		switch a.Name {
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
		}
	}
	if d.Animated && d.Trigger > 0 {
		return Decl{}, errors.New("an effect is Animated or Trigger, not both")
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
	return d, nil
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
				return p, errors.New(`Color takes "@name" or "#rrggbb"`)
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
