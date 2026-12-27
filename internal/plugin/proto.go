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

	"github.com/nekorg/pawbar/pkg/module"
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

// what a plugin sends

// Render is one full picture of the module.
type Render struct {
	// Hidden is a render that says nothing at all.
	Hidden bool
	Data   module.P
	States []string
}

type message struct {
	kind    string
	monitor string
	render  *Render
	text    string
}

var errNotJSON = errors.New("not a json object, skipped")

// messages that belong to parts of pawbar not built yet
var later = []string{"trigger", "menu", "submenu", "menu_draw", "menu_ready", "menu_focus", "menu_pointer", "menu_close", "pong"}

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
	var raw map[string]any
	if dec.Decode(&raw) != nil || dec.More() {
		return msg, nil, errNotJSON
	}
	warn := func(format string, args ...any) { warnings = append(warnings, fmt.Sprintf(format, args...)) }
	kind, _ := raw["type"].(string)
	msg.kind = kind
	switch kind {
	case "":
		return msg, nil, errors.New(`message without a "type"`)
	case "error":
		msg.text, _ = raw["text"].(string)
		if msg.text == "" {
			msg.text = "the plugin reported an error"
		}
		return msg, warnings, nil
	case "render":
	default:
		if slices.Contains(later, kind) {
			warn("%q messages do nothing in this version of pawbar yet", kind)
		} else {
			warn("unknown message type %q, ignored", kind)
		}
		return msg, warnings, nil
	}

	r := &Render{}
	msg.render = r
	if v, ok := raw["monitor"]; ok && v != nil {
		if msg.monitor, ok = v.(string); !ok {
			warn("monitor must be text")
		}
	}
	for _, key := range []string{"items", "icon", "effects"} {
		if _, ok := raw[key]; ok {
			warn("%q in a render does nothing in this version of pawbar yet", key)
		}
	}
	data, hasData := raw["data"]
	states, hasStates := raw["states"]
	if !hasData && !hasStates {
		r.Hidden = true
		return msg, warnings, nil
	}
	fields, ok := data.(map[string]any)
	if hasData && !ok {
		warn("data must be an object")
	}
	r.Data = make(module.P, len(fields)+len(m.Placeholders))
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		v, err := m.value(name, fields[name])
		if err != nil {
			warn("%v", err)
			continue
		}
		r.Data[name] = v
	}
	for _, p := range m.Placeholders {
		if _, ok := r.Data[p.Name]; !ok {
			r.Data[p.Name] = nil
			if _, sent := fields[p.Name]; !sent {
				warn("render without %q, a render replaces everything so it shows empty", p.Name)
			}
		}
	}
	list, ok := states.([]any)
	if hasStates && !ok {
		warn("states must be a list")
	}
	for _, s := range list {
		name, _ := s.(string)
		if !m.state(name) {
			warn("state %q is not in %s%s", fmt.Sprint(s), ManifestName, among("states", m.stateNames()))
			continue
		}
		r.States = append(r.States, name)
	}
	return msg, warnings, nil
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
