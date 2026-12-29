package config

import (
	"fmt"
	"slices"
	"strings"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/yamlx"
)

// CheckEffects reports effects, parameters and colour names that don't
// exist. known has every effect there is, nil for one whose parameters could
// not be read. A running bar only warns about these, so Compile leaves them
// out.
func (f *File) CheckEffects(known map[string]*effects.Decl) Issues {
	c := &effectCheck{known: known}
	for name := range known {
		if !strings.HasPrefix(name, "reveal.") {
			c.names = append(c.names, name)
		}
	}
	slices.Sort(c.names)

	c.bar(f.barNode, "bar")
	c.theme(&f.Theme, "theme")
	c.sides("", f.Left, f.Middle, f.Right)
	for _, name := range f.OutputNames() {
		o, path := f.Outputs[name], "outputs."+name+"."
		c.bar(o.Bar, path+"bar")
		c.theme(&o.Theme, path+"theme")
		c.sides(path, o.Left, o.Middle, o.Right)
	}
	return c.issues
}

type effectCheck struct {
	known  map[string]*effects.Decl
	names  []string
	issues Issues
}

func (c *effectCheck) bar(n ast.Node, path string) {
	c.walk(n, path)
	if !yamlx.IsMap(n) {
		return
	}
	reveal := yamlx.Sub(n, "fullscreen_reveal")
	if !yamlx.IsMap(reveal) {
		return
	}
	n, path = yamlx.Sub(reveal, "effect"), path+".fullscreen_reveal.effect"
	switch {
	case n == nil:
	case yamlx.IsMap(n):
		for k, v := range yamlx.Pairs(n) {
			c.effect(k, v, path, resolveRevealEffectName)
		}
	case yamlx.IsString(n) && yamlx.Text(n) != "none":
		c.effect(n, nil, path, resolveRevealEffectName)
	}
}

func (c *effectCheck) theme(t *Theme, path string) {
	c.walk(t.Defaults, path+".defaults")
	c.walk(t.Modules, path+".modules")
	c.walk(t.menus, path+".menus")
}

func (c *effectCheck) sides(path string, sides ...[]ModuleEntry) {
	for i, name := range []string{"left", "middle", "right"} {
		for j, e := range sides[i] {
			c.walk(e.Node, fmt.Sprintf("%s%s[%d].%s", path, name, j, e.Name))
		}
	}
}

func (c *effectCheck) walk(n ast.Node, path string) {
	switch {
	case n == nil:
	case yamlx.IsMap(n):
		for k, v := range yamlx.Pairs(n) {
			switch key := yamlx.Text(k); key {
			case "effects":
				c.effects(v, path+".effects")
			case "maps": // its keys are the user's
			default:
				c.walk(v, path+"."+key)
			}
		}
	case yamlx.IsSeq(n):
		for i, v := range yamlx.Items(n) {
			c.walk(v, fmt.Sprintf("%s[%d]", path, i))
		}
	}
}

func (c *effectCheck) effects(n ast.Node, path string) {
	same := func(s string) string { return s }
	switch {
	case yamlx.IsMap(n):
		for k, v := range yamlx.Pairs(n) {
			c.effect(k, v, path, same)
		}
	case yamlx.IsString(n) && yamlx.Text(n) != "none":
		c.effect(n, nil, path, same)
	}
}

func (c *effectCheck) effect(name, params ast.Node, path string, full func(string) string) {
	text := strings.TrimSpace(yamlx.Text(name))
	d, ok := c.known[full(text)]
	if !ok {
		names := c.names
		if full("drop") != "drop" {
			names = append([]string{"drop", "slide"}, names...)
		}
		c.issues.addHint(path, name, didYouMean(text, names), "no effect %q", text)
		return
	}
	if d == nil || !yamlx.IsMap(params) {
		return
	}
	var known []string
	for _, p := range d.Params {
		known = append(known, p.Name)
	}
	for _, s := range d.State {
		if s.Mode == effects.SetOnce || s.Mode == effects.Target {
			known = append(known, s.Name)
		}
	}
	for k, v := range yamlx.Pairs(params) {
		key := yamlx.Text(k)
		if !slices.Contains(known, key) {
			c.issues.addHint(path+"."+text, k, didYouMean(key, known), "effect %q has no parameter %q", text, key)
			continue
		}
		// the theme's variables are filled in by now
		if col := yamlx.Text(v); yamlx.IsString(v) && strings.HasPrefix(col, "@") {
			if _, err := module.ParseColor(col); err != nil {
				c.issues.add(path+"."+text+"."+key, v, "unrecognised color %q", col)
			}
		}
	}
}

// EffectDecls is known for CheckEffects, from effect sources.
func EffectDecls(list []effects.Effect) map[string]*effects.Decl {
	out := make(map[string]*effects.Decl, len(list))
	for _, e := range list {
		out[e.Name] = nil
		if d, ok := effects.SourceDecl(e.Source); ok {
			out[e.Name] = &d
		}
	}
	return out
}
