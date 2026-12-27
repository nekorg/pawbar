// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"fmt"
	"reflect"
	"sync"
	"time"
)

// None is the options type of a module without options, or the data type
// of one without placeholders.
type None struct{}

// Module is what a module implements. O is its options struct (None when it
// has none) and D its placeholder struct: fields tagged `ph:"name"` and
// `doc:"..."`, P for placeholders only known at run time, or None. All
// methods run serially on one goroutine owned by the runtime.
type Module[O, D any] interface {
	// Init prepares the module: subscribe to sources with On, take effect
	// and service handles. Returning an error puts the module into the
	// error-chip state.
	Init(ctx *Ctx[O]) error
	// Render emits the module's current segments. It runs after every
	// delivered event and hook, and must only read module state.
	Render(w *Writer[D])
}

// MouseHandler receives raw mouse events, after config `on:` bindings run.
// Verbs and states cover most needs; implement it for per-region behaviour
// beyond a verb.
type MouseHandler[O any] interface {
	OnMouse(ctx *Ctx[O], ev Mouse)
}

// HoverObserver is told when the pointer enters or leaves the module.
// Hover styling (the built-in "hover" state) and hover actions (`on: hover`)
// need no code.
type HoverObserver[O any] interface {
	OnHover(ctx *Ctx[O], entered bool, region string)
}

// StateObserver is told after the active states, and so the resolved
// options, changed.
type StateObserver[O any] interface {
	OnState(ctx *Ctx[O])
}

// Reconfigurer opts into in-place reconfiguration on hot reload: the
// options change under ctx.Options() and OnConfig runs instead of a
// restart. Returning an error falls back to a restart.
type Reconfigurer[O any] interface {
	OnConfig(ctx *Ctx[O]) error
}

// Stopper releases what Use(ctx) does not, at teardown (hot-reload removal
// or shutdown). Subscriptions are already closed when Stop runs.
type Stopper[O any] interface {
	Stop(ctx *Ctx[O])
}

// Context is anything that carries a module's runtime context: *Ctx[O] for
// any O. Helpers that work for every module (On, effect bindings, services)
// take it.
type Context interface {
	Core() *CtxCore
}

// Ctx is a module instance's handle to the runtime, valid on the module
// goroutine only (inside Init, hooks and source handlers).
type Ctx[O any] struct{ *CtxCore }

// Options returns the module's resolved options: theme defaults, the
// user's config and active state overrides. It is always current; read it
// when needed instead of keeping the pointer.
func (c *Ctx[O]) Options() *O {
	if o, ok := c.CtxCore.Options().(*O); ok {
		return o
	}
	return new(O)
}

// Writer collects one render's segments.
type Writer[D any] struct{ *WriterCore }

// Text renders the active format with d's placeholders and emits the
// result.
func (w *Writer[D]) Text(d D, opts ...SegOpt) {
	w.WriterCore.Text(placeholders(d), opts...)
}

// StateDef declares a condition state. Make one with State and list it in
// Def.States; the list order is the states' merge priority.
type StateDef struct {
	Name string
	Doc  string
}

// State declares a condition state a module sets.
func State(name, doc string) StateDef { return StateDef{Name: name, Doc: doc} }

// Set turns the state on or off for ctx's module, re-resolving styling and
// options. It panics when the module did not list the state in Def.States.
func (s StateDef) Set(ctx Context, on bool) { ctx.Core().setDeclared(s.Name, on) }

// BoundVerb is a verb with its implementation, for Define.
type BoundVerb[M any] struct {
	def VerbDef
	fn  func(M, VerbArgs) error
}

// Verb declares a named action and binds it to fn. Pass it to Define.
func Verb[M any](name, doc string, fn func(m M, a VerbArgs) error, opts ...VerbOption) BoundVerb[M] {
	def := VerbDef{Name: name, Doc: doc}
	for _, o := range opts {
		o(&def)
	}
	return BoundVerb[M]{def: def, fn: fn}
}

// VerbOption sets a trait of a verb, see Verb.
type VerbOption func(*VerbDef)

// Smooth marks a verb that takes fractions of a step: a touchpad scrolling
// calls it with the distance moved instead of whole steps.
func Smooth(d *VerbDef) { d.Smooth = true }

// Menu marks a verb that opens a menu. Hovering waits a moment before it
// runs one, and bar.menus.switch_on_hover can switch to it.
func Menu(d *VerbDef) { d.Menu = true }

// Define registers a module. newFn returns a fresh instance; the options,
// placeholder and hook metadata come from its type. Call it from init.
func Define[M Module[O, D], O, D any](newFn func() M, def Def, verbs ...BoundVerb[M]) {
	if newFn == nil {
		panic(fmt.Sprintf("module.Define(%q): nil constructor", def.Name))
	}
	if def.New != nil || def.Options != nil || def.Placeholders != nil || def.OpenData || def.Verbs != nil {
		panic(fmt.Sprintf("module.Define(%q): New, Options, Placeholders, OpenData and Verbs come from the module's types", def.Name))
	}
	seen := map[string]bool{}
	for _, v := range verbs {
		if v.fn == nil || seen[v.def.Name] {
			panic(fmt.Sprintf("module.Define(%q): verb %q is nil or declared twice", def.Name, v.def.Name))
		}
		seen[v.def.Name] = true
		def.Verbs = append(def.Verbs, v.def)
	}
	var zero M
	_, def.HandlesMouse = any(zero).(MouseHandler[O])
	if reflect.TypeFor[O]() != reflect.TypeFor[None]() {
		def.Options = func() any { return new(O) }
	}
	ph, err := placeholderDefs(reflect.TypeFor[D]())
	if err != nil {
		panic(fmt.Sprintf("module.Define(%q): %v", def.Name, err))
	}
	def.Placeholders = ph
	def.OpenData = reflect.TypeFor[D]() == typeP
	states := def.States
	def.New = func() Instance { return &instance[M, O, D]{m: newFn(), verbs: verbs, states: states} }
	Register(def)
}

// Erase wraps a typed module as an Instance without registering it, for
// runtimes and tests that build instances themselves.
func Erase[M Module[O, D], O, D any](m M, states ...StateDef) Instance {
	return &instance[M, O, D]{m: m, states: states}
}

type instance[M Module[O, D], O, D any] struct {
	m      M
	verbs  []BoundVerb[M]
	states []StateDef
	ctx    *Ctx[O]
}

func (i *instance[M, O, D]) wrap(c *CtxCore) *Ctx[O] {
	if i.ctx == nil || i.ctx.CtxCore != c {
		i.ctx = &Ctx[O]{c}
	}
	return i.ctx
}

func (i *instance[M, O, D]) Init(c *CtxCore) error {
	c.Declare(i.states)
	for _, v := range i.verbs {
		fn := v.fn
		c.HandleVerb(v.def.Name, func(a VerbArgs) error { return fn(i.m, a) })
	}
	return i.m.Init(i.wrap(c))
}

func (i *instance[M, O, D]) Render(w *WriterCore) { i.m.Render(&Writer[D]{w}) }

func (i *instance[M, O, D]) Hooks() Hooks {
	var h Hooks
	if mh, ok := any(i.m).(MouseHandler[O]); ok {
		h.Mouse = func(c *CtxCore, ev Mouse) { mh.OnMouse(i.wrap(c), ev) }
	}
	if ho, ok := any(i.m).(HoverObserver[O]); ok {
		h.Hover = func(c *CtxCore, in bool, region string) { ho.OnHover(i.wrap(c), in, region) }
	}
	if so, ok := any(i.m).(StateObserver[O]); ok {
		h.State = func(c *CtxCore) { so.OnState(i.wrap(c)) }
	}
	if rc, ok := any(i.m).(Reconfigurer[O]); ok {
		h.Config = func(c *CtxCore) error { return rc.OnConfig(i.wrap(c)) }
	}
	if st, ok := any(i.m).(Stopper[O]); ok {
		h.Stop = func(c *CtxCore) { st.Stop(i.wrap(c)) }
	}
	return h
}

var (
	typeP    = reflect.TypeFor[P]()
	typeNone = reflect.TypeFor[None]()
	typeTime = reflect.TypeFor[time.Time]()
)

// phField is one tagged field of a placeholder struct
type phField struct {
	name  string
	index int
}

var phFields sync.Map // reflect.Type -> []phField

func fieldsOf(t reflect.Type) []phField {
	if f, ok := phFields.Load(t); ok {
		return f.([]phField)
	}
	var out []phField
	for i := range t.NumField() {
		if name := t.Field(i).Tag.Get("ph"); name != "" {
			out = append(out, phField{name: name, index: i})
		}
	}
	phFields.Store(t, out)
	return out
}

// placeholderDefs reads the placeholder declarations off a data type.
func placeholderDefs(t reflect.Type) ([]Placeholder, error) {
	if t == typeP || t == typeNone {
		return nil, nil
	}
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("data type %v must be a struct, module.P or module.None", t)
	}
	var out []Placeholder
	seen := map[string]bool{}
	for i := range t.NumField() {
		f := t.Field(i)
		name := f.Tag.Get("ph")
		if name == "" {
			continue
		}
		if !f.IsExported() {
			return nil, fmt.Errorf("placeholder %q: field %s must be exported", name, f.Name)
		}
		if !isIdent(name) || seen[name] {
			return nil, fmt.Errorf("placeholder %q: not an identifier, or declared twice", name)
		}
		seen[name] = true
		kind, err := kindOf(f.Type)
		if err != nil {
			return nil, fmt.Errorf("placeholder %q: %w", name, err)
		}
		out = append(out, Placeholder{Name: name, Doc: f.Tag.Get("doc"), Kind: kind})
	}
	return out, nil
}

func kindOf(t reflect.Type) (Kind, error) {
	if t == typeTime {
		return KindTime, nil
	}
	switch t.Kind() {
	case reflect.String:
		return KindString, nil
	case reflect.Bool:
		return KindBool, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return KindNumber, nil
	}
	return 0, fmt.Errorf("type %v is not a string, bool, number or time.Time", t)
}

// placeholders turns render data into the map formats read.
func placeholders(d any) P {
	switch v := d.(type) {
	case nil:
		return nil
	case P:
		return v
	case None:
		return nil
	}
	rv := reflect.ValueOf(d)
	fields := fieldsOf(rv.Type())
	out := make(P, len(fields))
	for _, f := range fields {
		out[f.name] = rv.Field(f.index).Interface()
	}
	return out
}
