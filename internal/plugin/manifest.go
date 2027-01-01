// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package plugin runs modules that live in their own process: a folder
// with a plugin.yaml and a program that talks JSON lines over stdio.
package plugin

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	osexec "os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/yamlx"
)

const (
	// Protocol is the version of the messages this pawbar speaks.
	Protocol     = 1
	ManifestName = "plugin.yaml"
)

var (
	// also an effect owner, so no dashes
	nameRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	verbRe = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
)

// Manifest is a parsed plugin.yaml.
type Manifest struct {
	Name     string
	Doc      string
	Version  string
	Homepage string
	Command  module.Command
	Protocol int
	Requires []string

	Options      []Option
	Placeholders []module.Placeholder
	// typed placeholders were given a type:, the rest take any value
	typed  map[string]bool
	Open   bool
	Items  bool
	Events []string
	States []module.StateDef
	Verbs  []module.VerbDef

	Effects []string
	// decls are the effects known well enough to check values for
	decls    map[string]effects.Decl
	Defaults []byte

	Dir string
	Rev string
	// Warnings are things that look wrong but don't stop the plugin.
	Warnings []string
}

type manifestErr struct {
	line int
	msg  string
}

func (e manifestErr) Error() string {
	if e.line > 0 {
		return fmt.Sprintf("%s:%d: %s", ManifestName, e.line, e.msg)
	}
	return ManifestName + ": " + e.msg
}

func bad(n ast.Node, format string, args ...any) error {
	return manifestErr{yamlx.Line(n), fmt.Sprintf(format, args...)}
}

// Load reads the manifest in dir. The Manifest carries its name even with
// an error, when there was one to read.
func Load(dir string) (*Manifest, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	m := &Manifest{Dir: dir, typed: map[string]bool{}}
	data, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if errors.Is(err, fs.ErrNotExist) {
		return m, fmt.Errorf("no %s in %s", ManifestName, dir)
	}
	if err != nil {
		return m, err
	}
	// an update may change the program and not the manifest
	rec, _ := os.ReadFile(filepath.Join(dir, recordName))
	sum := sha256.Sum256(append(slices.Clone(data), rec...))
	m.Rev = hex.EncodeToString(sum[:8])
	root, err := yamlx.Parse(data)
	if err != nil {
		line, _ := yamlx.ErrPos(err)
		return m, manifestErr{line, yamlx.Message(err)}
	}
	if !yamlx.IsMap(root) {
		return m, manifestErr{0, "must be a mapping"}
	}
	return m, m.parse(root, string(data))
}

func (m *Manifest) warnf(n ast.Node, format string, args ...any) {
	m.Warnings = append(m.Warnings, bad(n, format, args...).Error())
}

func (m *Manifest) parse(root ast.Node, src string) error {
	// first, so every later error can say whose it is
	if n := yamlx.Sub(root, "name"); n != nil {
		name := yamlx.Text(n)
		if !yamlx.IsString(n) || !nameRe.MatchString(name) {
			return bad(n, "name %q must be lowercase letters, digits and _, starting with a letter", name)
		}
		m.Name = name
	}
	protocol := false
	for k, v := range yamlx.Pairs(root) {
		var err error
		switch key := yamlx.Text(k); key {
		case "name":
		case "doc":
			err = text(v, key, &m.Doc)
		case "version":
			m.Version = yamlx.Text(v)
		case "homepage":
			err = text(v, key, &m.Homepage)
		case "command":
			if err := yamlx.Decode(v, &m.Command); err != nil {
				return bad(v, "%s", yamlx.Message(err))
			}
		case "protocol":
			protocol = true
			if yamlx.Decode(v, &m.Protocol) != nil || m.Protocol < 1 {
				return bad(v, "protocol must be a number, this pawbar speaks %d", Protocol)
			}
			if m.Protocol > Protocol {
				return bad(v, "needs protocol %d and this pawbar speaks %d, update pawbar", m.Protocol, Protocol)
			}
		case "requires":
			err = list(v, key, &m.Requires)
		case "options":
			err = m.parseOptions(v)
		case "placeholders":
			err = m.parsePlaceholders(v)
		case "open_placeholders":
			err = boolean(v, key, &m.Open)
		case "items":
			err = boolean(v, key, &m.Items)
		case "events":
			if err = list(v, key, &m.Events); err == nil {
				for _, e := range m.Events {
					if e != "hover" && e != "mouse" {
						err = bad(v, "unknown event %q, there are hover and mouse", e)
					}
				}
			}
		case "states":
			err = each(v, key, func(name string, n ast.Node) error {
				var doc string
				if name == "hover" || name == "pressed" {
					return bad(n, "state %q is pawbar's own", name)
				}
				if err := text(n, "states."+name, &doc); err != nil {
					return err
				}
				m.States = append(m.States, module.State(name, doc))
				return nil
			})
		case "verbs":
			err = m.parseVerbs(v)
		case "effects":
			err = list(v, key, &m.Effects)
		case "defaults":
			if yamlx.IsNull(v) {
				continue
			}
			if !yamlx.IsMap(v) {
				return bad(v, "defaults must be a mapping, like an entry in pawbar.yaml")
			}
			m.Defaults = []byte(section(root, src, k))
			if n, err := yamlx.Parse(m.Defaults); err != nil || !yamlx.IsMap(n) {
				return bad(v, "defaults can't be read on its own, don't use anchors from outside it")
			}
		default:
			m.warnf(k, "unknown key %q", key)
		}
		if err != nil {
			return err
		}
	}
	switch {
	case m.Name == "":
		return manifestErr{0, "name is missing"}
	case len(m.Command) == 0:
		return manifestErr{0, "command is missing"}
	case !protocol:
		return manifestErr{0, fmt.Sprintf("protocol is missing, write protocol: %d", Protocol)}
	}
	return m.findEffects(yamlx.Sub(root, "effects"))
}

// section cuts the text under a top-level key out of the document.
func section(root ast.Node, src string, key ast.Node) string {
	lines := strings.SplitAfter(src, "\n")
	from, to := yamlx.Line(key)-1, len(lines)
	for k := range yamlx.Pairs(root) {
		if l := yamlx.Line(k) - 1; l > from && l < to {
			to = l
		}
	}
	_, rest, _ := strings.Cut(lines[from], ":")
	body := lines[from+1 : to]
	if r := strings.TrimSpace(rest); r != "" && !strings.HasPrefix(r, "#") {
		return strings.TrimLeft(rest, " ") + strings.Join(body, "")
	}
	indent := -1
	for _, l := range body {
		if t := strings.TrimLeft(l, " "); strings.TrimSpace(t) != "" && t[0] != '#' {
			indent = len(l) - len(t)
			break
		}
	}
	for i, l := range body {
		body[i] = l[min(max(indent, 0), len(l)-len(strings.TrimLeft(l, " "))):]
	}
	return strings.Join(body, "")
}

func text(n ast.Node, key string, out *string) error {
	if yamlx.IsNull(n) {
		return nil
	}
	if !yamlx.IsScalar(n) {
		return bad(n, "%s must be text", key)
	}
	*out = yamlx.Text(n)
	return nil
}

func boolean(n ast.Node, key string, out *bool) error {
	b, ok := yamlx.Bool(n)
	if !ok {
		return bad(n, "%s must be true or false", key)
	}
	*out = b
	return nil
}

func list(n ast.Node, key string, out *[]string) error {
	if yamlx.IsNull(n) {
		return nil
	}
	if !yamlx.IsSeq(n) || yamlx.Decode(n, out) != nil {
		return bad(n, "%s must be a list of names", key)
	}
	return nil
}

func each(n ast.Node, key string, fn func(name string, n ast.Node) error) error {
	if yamlx.IsNull(n) {
		return nil
	}
	if !yamlx.IsMap(n) {
		return bad(n, "%s must be a mapping of name to doc", key)
	}
	for k, v := range yamlx.Pairs(n) {
		name := yamlx.Text(k)
		if !verbRe.MatchString(name) {
			return bad(k, "%s.%s: names are lowercase letters, digits, _ and -", key, name)
		}
		if err := fn(name, v); err != nil {
			return err
		}
	}
	return nil
}

// spec reads `name: doc` or `name: {doc: ..., more}`, handing over the keys
// that are not doc.
func spec(n ast.Node, path string, doc *string, more func(key string, v ast.Node) (bool, error), warn func(ast.Node, string, ...any)) error {
	if !yamlx.IsMap(n) {
		return text(n, path, doc)
	}
	for k, v := range yamlx.Pairs(n) {
		key := yamlx.Text(k)
		if key == "doc" {
			if err := text(v, path+".doc", doc); err != nil {
				return err
			}
			continue
		}
		known, err := more(key, v)
		if err != nil {
			return err
		}
		if !known {
			warn(k, "%s: unknown key %q", path, key)
		}
	}
	return nil
}

var kinds = map[string]module.Kind{
	"text": module.KindString, "number": module.KindNumber,
	"bool": module.KindBool, "time": module.KindTime,
}

func (m *Manifest) parsePlaceholders(n ast.Node) error {
	return each(n, "placeholders", func(name string, n ast.Node) error {
		if !nameRe.MatchString(name) {
			return bad(n, "placeholder %q: a format can only read letters, digits and _", name)
		}
		p := module.Placeholder{Name: name}
		err := spec(n, "placeholders."+name, &p.Doc, func(key string, v ast.Node) (bool, error) {
			if key != "type" {
				return false, nil
			}
			k, ok := kinds[yamlx.Text(v)]
			if !ok {
				return true, bad(v, "placeholder %q: type %q is not text, number, bool or time", name, yamlx.Text(v))
			}
			p.Kind = k
			m.typed[name] = true
			return true, nil
		}, m.warnf)
		m.Placeholders = append(m.Placeholders, p)
		return err
	})
}

func (m *Manifest) parseVerbs(n ast.Node) error {
	return each(n, "verbs", func(name string, n ast.Node) error {
		v := module.VerbDef{Name: name}
		err := spec(n, "verbs."+name, &v.Doc, func(key string, n ast.Node) (bool, error) {
			switch key {
			case "menu":
				return true, boolean(n, "verbs."+name+".menu", &v.Menu)
			case "smooth":
				return true, boolean(n, "verbs."+name+".smooth", &v.Smooth)
			}
			return false, nil
		}, m.warnf)
		m.Verbs = append(m.Verbs, v)
		return err
	})
}

// program is what the command starts: a path is inside the plugin's folder,
// a bare name is looked up in PATH. Empty when only the shell knows.
func (m *Manifest) program() string {
	p := m.Command.Program()
	if strings.Contains(p, "/") && !filepath.IsAbs(p) {
		p = filepath.Join(m.Dir, p)
	}
	return p
}

// argv is the command to start, from the plugin's folder.
func (m *Manifest) argv() module.Command {
	argv := slices.Clone(m.Command)
	if _, shell := argv.Text(); !shell {
		argv[0] = m.program()
	}
	return argv
}

// Runnable says what would stop the plugin from starting, nil if nothing.
func (m *Manifest) Runnable() error {
	var missing []string
	for _, r := range m.Requires {
		if _, err := osexec.LookPath(r); err != nil {
			missing = append(missing, r)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("needs %s, which is not installed", strings.Join(missing, ", "))
	}
	p := m.program()
	if p == "" {
		return nil
	}
	if _, err := osexec.LookPath(p); err != nil {
		if st, serr := os.Stat(p); serr == nil && !st.IsDir() {
			return fmt.Errorf("%s is not executable, chmod +x it", p)
		}
		return fmt.Errorf("command %s not found", p)
	}
	return nil
}

func (m *Manifest) state(name string) bool {
	return slices.ContainsFunc(m.States, func(s module.StateDef) bool { return s.Name == name })
}

func (m *Manifest) verb(name string) (module.VerbDef, bool) {
	i := slices.IndexFunc(m.Verbs, func(v module.VerbDef) bool { return v.Name == name })
	if i < 0 {
		return module.VerbDef{}, false
	}
	return m.Verbs[i], true
}

func (m *Manifest) placeholder(name string) (module.Placeholder, bool) {
	i := slices.IndexFunc(m.Placeholders, func(p module.Placeholder) bool { return p.Name == name })
	if i < 0 {
		return module.Placeholder{}, false
	}
	return m.Placeholders[i], true
}

// Def turns the manifest into the definition config checks against.
func (m *Manifest) Def(pool *Pool) module.Def {
	return module.Def{
		Name:         m.Name,
		Doc:          m.Doc,
		New:          func() module.Instance { return &instance{man: m, pool: pool} },
		Options:      m.optionsFunc(),
		States:       m.States,
		Placeholders: m.Placeholders,
		OpenData:     m.Open,
		Items:        m.Items,
		HandlesMouse: slices.Contains(m.Events, "mouse"),
		Verbs:        m.Verbs,
		Defaults:     m.Defaults,

		AttachedEffects: m.Effects,
		Plugin: &module.PluginDef{
			Dir: m.Dir, Rev: m.Rev, Fixed: m.fixed(), Check: m.checkOptions,
		},
	}
}
