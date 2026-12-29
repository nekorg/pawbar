// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/nekorg/pawbar/internal/module"
)

// what pawbar sends

type initMsg struct {
	Type     string         `json:"type"`
	Protocol int            `json:"protocol"`
	Options  map[string]any `json:"options"`
	Monitors []monitorMsg   `json:"monitors"`
}

type optionsMsg struct {
	Type    string         `json:"type"`
	Options map[string]any `json:"options"`
}

type monitorsMsg struct {
	Type     string       `json:"type"`
	Monitors []monitorMsg `json:"monitors"`
}

type monitorMsg struct {
	Name       string  `json:"name"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	Scale      float64 `json:"scale"`
	CellWidth  float64 `json:"cell_width,omitempty"`
	CellHeight float64 `json:"cell_height,omitempty"`
}

type wakeMsg struct {
	Type string `json:"type"`
}

type verbMsg struct {
	Type    string   `json:"type"`
	Name    string   `json:"name"`
	Args    []string `json:"args"`
	Button  string   `json:"button,omitempty"`
	Monitor string   `json:"monitor,omitempty"`
	Item    string   `json:"item,omitempty"`
	Hover   bool     `json:"hover,omitempty"`
	Steps   float64  `json:"steps,omitempty"`
	Open    int      `json:"open,omitempty"`
}

type hoverMsg struct {
	Type    string `json:"type"`
	Monitor string `json:"monitor,omitempty"`
	Item    string `json:"item,omitempty"`
	In      bool   `json:"in"`
}

type mouseMsg struct {
	Type    string `json:"type"`
	Monitor string `json:"monitor,omitempty"`
	Item    string `json:"item,omitempty"`
	Kind    string `json:"kind"`
	Button  string `json:"button,omitempty"`
	X       int    `json:"x"`
	Y       int    `json:"y"`
}

// menuMsg is menu_click, menu_load and menu_closed.
type menuMsg struct {
	Type string `json:"type"`
	Open int    `json:"open"`
	ID   string `json:"id,omitempty"`
}

// what a plugin sends

// Render is one full picture of the module.
type Render struct {
	// Hidden is a render that says nothing at all.
	Hidden bool
	// Item is the module itself, when it has no items.
	Item
	Items []Item
}

// Item is one thing the module draws.
type Item struct {
	ID string
	// Data is nil for an icon alone.
	Data    module.P
	States  []string
	Icon    *Icon
	Effects []EffectUse
}

type message struct {
	kind    string
	monitor string
	render  *Render
	text    string
	fire    *fire
	open    int
	id      string
	rows    []row
	// of menu_draw, 0 when they were no good
	width, height int
	in            bool
}

var errNotJSON = errors.New("not a json object, skipped")

// parseLine reads one line. warnings are mistakes that don't stop the rest of
// the message from working.
func (m *Manifest) parseLine(line []byte) (msg message, warnings []string, err error) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return msg, nil, nil
	}
	if line[0] != '{' {
		return msg, nil, errNotJSON
	}
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.UseNumber()
	var raw fields
	if dec.Decode(&raw) != nil || dec.More() {
		return msg, nil, errNotJSON
	}
	p := &parser{m: m}
	msg.kind, _ = raw["type"].(string)
	switch msg.kind {
	case "":
		return msg, nil, errors.New(`message without a "type"`)
	case "error":
		msg.text = p.text(raw, "text")
		if msg.text == "" {
			msg.text = "the plugin reported an error"
		}
	case "render":
		msg.monitor = p.text(raw, "monitor")
		msg.render = p.render(raw)
	case "trigger":
		msg.fire = p.trigger(raw)
	case "menu", "submenu", "menu_close":
		msg.open = p.open(raw)
		if msg.kind == "submenu" {
			msg.id = p.id(raw)
		}
		if msg.kind != "menu_close" {
			msg.rows = p.rows(raw["items"], "items", 0)
		}
	case "menu_draw":
		msg.open = p.open(raw)
		msg.width, msg.height = p.size(raw)
	case "menu_ready":
		msg.open = p.open(raw)
	case "menu_focus", "menu_pointer":
		msg.open = p.open(raw)
		if _, ok := raw["in"]; !ok {
			p.warn(`%s without "in"`, msg.kind)
		}
		msg.in = p.flag(raw, "in")
	case "pong":
	default:
		p.warn("unknown message type %q, ignored", msg.kind)
	}
	return msg, p.warnings, nil
}

type fields = map[string]any

// parser collects what is wrong with one message.
type parser struct {
	m        *Manifest
	at       string
	warnings []string
}

func (p *parser) warn(format string, args ...any) {
	p.warnings = append(p.warnings, p.at+fmt.Sprintf(format, args...))
}

func (p *parser) text(f fields, key string) string {
	v, ok := f[key]
	if !ok || v == nil {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		p.warn("%s must be text", key)
	}
	return s
}

func (p *parser) flag(f fields, key string) bool {
	v, ok := f[key]
	if !ok || v == nil {
		return false
	}
	b, ok := v.(bool)
	if !ok {
		p.warn("%s must be true or false", key)
	}
	return b
}

// id forgives a number, it comes back as text all the same.
func (p *parser) id(f fields) string {
	if n, ok := f["id"].(json.Number); ok {
		p.warn("id must be text, %q and not %s", n, n)
		return n.String()
	}
	return p.text(f, "id")
}

func (p *parser) open(f fields) int {
	n, _ := f["open"].(json.Number)
	i, err := n.Int64()
	if err != nil || i < 1 {
		p.warn(`without "open", the number that came with the verb`)
		return 0
	}
	return int(i)
}

// size reads the cells of a menu, zeros when they make no sense.
func (p *parser) size(f fields) (w, h int) {
	for _, d := range []struct {
		name string
		to   *int
	}{{"width", &w}, {"height", &h}} {
		n, _ := f[d.name].(json.Number)
		i, err := n.Int64()
		if err != nil || i < 1 || i > maxCells {
			p.warn("%s must be a number of cells, 1 to %d", d.name, maxCells)
			return 0, 0
		}
		*d.to = int(i)
	}
	return w, h
}

func (p *parser) render(raw fields) *Render {
	r := &Render{Hidden: true}
	for _, key := range []string{"data", "states", "items", "icon", "effects"} {
		if _, ok := raw[key]; ok {
			r.Hidden = false
		}
	}
	if r.Hidden {
		return r
	}
	list, hasItems := raw["items"]
	if !p.m.Items {
		if hasItems {
			p.warn("render with items, that needs items: true in %s", ManifestName)
		}
		r.Item = p.item(raw)
		return r
	}
	for _, key := range []string{"data", "states", "icon", "effects"} {
		if _, ok := raw[key]; ok {
			p.warn("%s goes in each of the items, not beside them", key)
		}
	}
	items, ok := list.([]any)
	if hasItems && !ok {
		p.warn("items must be a list")
	}
	seen := map[string]bool{}
	for i, v := range items {
		f, ok := v.(fields)
		if !ok {
			p.warn("items must hold objects")
			continue
		}
		id := p.id(f)
		switch {
		case id == "":
			p.warn("item %d has no id, clicks on it can't say which it was", i+1)
		case seen[id]:
			p.warn("two items have the id %q", id)
		}
		seen[id] = true
		p.at = fmt.Sprintf("item %q: ", id)
		it := p.item(f)
		p.at = ""
		it.ID = id
		r.Items = append(r.Items, it)
	}
	r.Hidden = len(r.Items) == 0
	return r
}

func (p *parser) item(raw fields) Item {
	it := Item{Icon: p.icon(raw), Effects: p.effects(raw)}
	data, hasData := raw["data"]
	f, ok := data.(fields)
	if hasData && !ok {
		p.warn("data must be an object")
	}
	if hasData || it.Icon == nil {
		it.Data = p.data(f)
	}
	states, hasStates := raw["states"]
	list, ok := states.([]any)
	if hasStates && !ok {
		p.warn("states must be a list")
	}
	for _, s := range list {
		name, _ := s.(string)
		if !p.m.state(name) {
			p.warn("state %q is not in %s%s", fmt.Sprint(s), ManifestName, among("states", p.m.stateNames()))
			continue
		}
		it.States = append(it.States, name)
	}
	return it
}

func (p *parser) data(f fields) module.P {
	out := make(module.P, len(f)+len(p.m.Placeholders))
	for _, name := range slices.Sorted(maps.Keys(f)) {
		v, err := p.m.value(name, f[name])
		if err != nil {
			p.warn("%v", err)
			continue
		}
		out[name] = v
	}
	for _, ph := range p.m.Placeholders {
		if _, ok := out[ph.Name]; !ok {
			out[ph.Name] = nil
			if _, sent := f[ph.Name]; !sent {
				p.warn("render without %q, a render replaces everything so it shows empty", ph.Name)
			}
		}
	}
	return out
}

func (m *Manifest) stateNames() []string {
	var out []string
	for _, s := range m.States {
		out = append(out, s.Name)
	}
	return out
}

func among(what string, names []string) string {
	if len(names) == 0 {
		return ", which lists no " + what
	}
	return " (" + strings.Join(names, ", ") + ")"
}

// value turns a json value into what formats and `when:` read.
func (m *Manifest) value(name string, v any) (any, error) {
	p, known := m.placeholder(name)
	if !known && !m.Open {
		names := make([]string, len(m.Placeholders))
		for i, p := range m.Placeholders {
			names[i] = p.Name
		}
		return nil, fmt.Errorf("placeholder %q is not in %s%s", name, ManifestName, among("placeholders", names))
	}
	switch x := v.(type) {
	case nil:
		return nil, nil
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return nil, fmt.Errorf("%s: %s is out of range", name, x)
		}
		if m.typed[name] && p.Kind == module.KindTime {
			sec, frac := math.Modf(f)
			return time.Unix(int64(sec), int64(frac*1e9)), nil
		}
		if i, err := x.Int64(); err == nil {
			v = int(i)
		} else {
			v = f
		}
	case string, bool:
	default:
		return nil, fmt.Errorf("%s must be text, a number, true or false", name)
	}
	if !m.typed[name] {
		return v, nil
	}
	ok := true
	switch p.Kind {
	case module.KindString:
		_, ok = v.(string)
	case module.KindBool:
		_, ok = v.(bool)
	case module.KindNumber:
		switch v.(type) {
		case int, float64:
		default:
			ok = false
		}
	case module.KindTime:
		ok = false
	}
	if !ok {
		want := map[module.Kind]string{
			module.KindString: "text", module.KindBool: "true or false",
			module.KindNumber: "a number", module.KindTime: "unix seconds",
		}[p.Kind]
		return nil, fmt.Errorf("%s must be %s, got %v", name, want, v)
	}
	return v, nil
}
