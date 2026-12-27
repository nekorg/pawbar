// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/plugin"
	"github.com/nekorg/pawbar/pkg/menus/menu"
	"github.com/nekorg/pawbar/pkg/module"
	"github.com/rs/zerolog"
)

// plugins runs every plugin process, for all bars.
var plugins = plugin.NewPool(func(name string, bad bool, format string, args ...any) {
	level := zerolog.InfoLevel
	if bad {
		level = zerolog.WarnLevel
	}
	logging.Log.WithLevel(level).Str("module", name).Msgf(format, args...)
})

// pluginProblems is what the last look for plugins complained about.
var pluginProblems []string

// readConfig looks for plugins, whose modules the config may name, and
// reads the config.
func readConfig(path string) (*config.File, config.Issues) {
	pluginProblems = plugin.Refresh(path, plugins)
	for _, p := range pluginProblems {
		logging.Log.Warn().Msgf("plugins: %s", p)
	}
	return config.Read(path)
}

type pluginCmd struct {
	Add    pluginAddCmd    `cmd:"" help:"Install a plugin from GitHub or a git URL. Nothing is run."`
	List   pluginListCmd   `cmd:"" help:"List the plugins there are, and where they came from."`
	Update pluginUpdateCmd `cmd:"" help:"Move installed plugins to their newest version."`
	Remove pluginRemoveCmd `cmd:"" help:"Delete an installed plugin."`
	Run    pluginRunCmd    `cmd:"" help:"Run a plugin in the terminal, without a bar, and show what is said both ways."`
}

type pluginRunCmd struct {
	Dir    string   `arg:"" help:"the plugin's folder" placeholder:"DIR"`
	Option []string `short:"o" sep:"none" help:"set an option, as in the config; repeatable" placeholder:"NAME=VALUE"`
}

func (c *pluginRunCmd) Run() error {
	m, err := plugin.Load(c.Dir)
	if err != nil {
		return err
	}
	if err := m.Runnable(); err != nil {
		return err
	}
	out := &pluginPrinter{}
	if st, err := os.Stdout.Stat(); err == nil {
		out.color = st.Mode()&os.ModeCharDevice != 0
	}
	for _, w := range m.Warnings {
		out.line('!', w)
	}
	pool := plugin.NewPool(nil)
	pool.Trace = out.line
	if len(module.SetPlugins([]module.Def{m.Def(pool)})) > 0 {
		return fmt.Errorf("%s is a built-in module, the plugin needs another name", m.Name)
	}

	// a config with nothing but this plugin checks the manifest's defaults
	// the way a bar would
	entry := "right:\n  - " + m.Name + ":\n      id: test\n"
	for _, o := range c.Option {
		k, v, ok := strings.Cut(o, "=")
		if !ok {
			return fmt.Errorf("-o %s: write it as name=value", o)
		}
		entry += "      " + k + ": " + v + "\n"
	}
	f, issues := config.Load([]byte(entry), "")
	bar, ci := config.Compile(f)
	if issues = append(issues, ci...); len(issues) > 0 {
		for _, i := range issues {
			i.Line = 0 // of a file nobody wrote
			out.line('!', i.Error())
		}
		return exit(1)
	}
	return exit(runPlugin(m, pool, bar.Right[0], out))
}

func runPlugin(m *plugin.Manifest, pool *plugin.Pool, inst *config.Instance, out *pluginPrinter) int {
	hovered := []string(nil)
	options := func() (base, cur any, err error) {
		base, err1 := inst.Table.ResolveOptions(nil)
		cur, err2 := inst.Table.ResolveOptions(hovered)
		return base, cur, errors.Join(err1, err2)
	}
	base, _, err := options()
	if err != nil {
		out.line('!', err.Error())
		return 1
	}
	h := pool.AttachTest(m, base)
	defer pool.Close()
	menus := &termMenus{out: out}
	h.SetMenus(func() menu.Menus { return menus }, func(fn func()) { go fn() })
	hoverItem := ""

	verbs := make([]string, len(m.Verbs))
	for i, v := range m.Verbs {
		verbs[i] = v.Name
	}
	help := "type a verb to run it (" + strings.Join(verbs, ", ") + "), "
	if len(verbs) == 0 {
		help = "the plugin has no verbs, "
	}
	const others = ":hover, :mouse, :wake or :quit"
	if m.Items {
		help += "with @id for an item, "
	}
	out.line('#', help+others)

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigs)
	input := make(chan string)
	go func() {
		defer close(input)
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			input <- sc.Text()
		}
	}()

	show := func() {
		v := h.View()
		switch {
		case v.Err != "":
			out.line('=', "⚠"+m.Name+"  ("+v.Err+")")
		case v.Render == nil:
		case v.Render.Hidden:
			out.line('=', "(hidden)")
		default:
			showRender(inst.Table, m, v.Render, hovered, hoverItem, out)
		}
	}
	for {
		select {
		case <-sigs:
			return out.code()
		case <-h.Changes():
			show()
		case line, ok := <-input:
			words := strings.Fields(line)
			item := ""
			if m.Items {
				words = slices.DeleteFunc(words, func(w string) bool {
					id, ok := strings.CutPrefix(w, "@")
					if ok {
						item = id
					}
					return ok
				})
			}
			switch {
			case !ok:
				return out.code()
			case len(words) == 0:
			case words[0] == ":quit":
				return out.code()
			case words[0] == ":wake":
				h.Wake()
			case words[0] == ":pick" && len(words) == 2:
				go menus.pick(words[1])
			case words[0] == ":close":
				menus.close()
			case words[0] == ":mouse":
				ev, err := typedMouse(words[1:])
				if err == nil && !slices.Contains(m.Events, "mouse") {
					err = errors.New("the manifest does not list mouse under events")
				}
				if err != nil {
					out.line('#', err.Error())
					continue
				}
				ev.Region = item
				h.Mouse(ev)
			case words[0] == ":hover":
				if hovered == nil {
					hovered = []string{config.HoverState}
				} else {
					hovered = nil
				}
				if hovered != nil {
					hoverItem = item
				}
				if slices.Contains(m.Events, "hover") {
					h.Hover(hoverItem, hovered != nil)
				}
				out.line('#', fmt.Sprintf("hover: %v", hovered != nil))
				if base, cur, err := options(); err != nil {
					out.line('!', err.Error())
				} else {
					h.SetTestOptions(m, base, cur)
				}
				show()
			default:
				i := slices.IndexFunc(m.Verbs, func(v module.VerbDef) bool { return v.Name == words[0] })
				if i < 0 {
					out.line('#', "no verb "+words[0]+", "+help+others)
					continue
				}
				if err := h.Verb(m.Verbs[i], module.VerbArgs{Args: words[1:], Button: "left", Region: item}); err != nil {
					out.line('#', err.Error())
				}
			}
		}
	}
}

func typedMouse(words []string) (module.Mouse, error) {
	ev := module.Mouse{Button: "left"}
	usage := errors.New("write it as :mouse press|release|motion [BUTTON [X Y]]")
	if len(words) == 0 || !slices.Contains([]string{"press", "release", "motion"}, words[0]) {
		return ev, usage
	}
	ev.Kind = words[0]
	if ev.Kind == "motion" {
		ev.Button = ""
	}
	if len(words) > 1 {
		ev.Button = words[1]
	}
	if len(words) > 3 {
		var err1, err2 error
		ev.XPixel, err1 = strconv.Atoi(words[2])
		ev.YPixel, err2 = strconv.Atoi(words[3])
		if err1 != nil || err2 != nil {
			return ev, usage
		}
	}
	return ev, nil
}

// showRender prints what the bar would show.
func showRender(t *config.Table, m *plugin.Manifest, r *plugin.Render, hovered []string, hoverItem string, out *pluginPrinter) {
	if !m.Items {
		showItem(t, r.Item, hovered, out)
		return
	}
	for _, it := range r.Items {
		on := hovered
		if it.ID != hoverItem {
			on = nil
		}
		showItem(t, it, on, out)
	}
}

func showItem(t *config.Table, it plugin.Item, hovered []string, out *pluginPrinter) {
	states := append(slices.Clone(it.States), hovered...)
	when, err := t.WhenStates(states, it.Data)
	if err != nil {
		out.line('!', err.Error())
	}
	states = append(states, when...)
	b := t.ResolveBlock(states)
	data := module.P{}
	for k, v := range it.Data {
		data[k] = v
	}
	data["maps"] = b.Maps.Env()
	var text string
	if b.Format != nil && it.Data != nil {
		if text, err = b.Format.Render(data); err != nil {
			out.line('!', err.Error())
		}
	}
	if it.Icon != nil {
		text = "[" + it.Icon.String() + "] " + text
	}
	if it.ID != "" {
		text = "@" + it.ID + "  " + text
	}
	for _, u := range it.Effects {
		text += "  " + u.String()
	}
	if len(states) > 0 {
		text += "  (" + strings.Join(states, ", ") + ")"
	}
	out.line('=', text)
	tip, err := module.RenderTooltip(b.Tooltip, data, nil)
	if err != nil {
		out.line('!', err.Error())
	}
	if tip != nil {
		for _, l := range tip.Lines {
			var s strings.Builder
			for _, span := range l {
				s.WriteString(span.Text)
			}
			out.line('=', "  tooltip: "+s.String())
		}
	}
}

// pluginPrinter writes the conversation, one marked line at a time.
type pluginPrinter struct {
	mu       sync.Mutex
	color    bool
	mistakes bool
}

func (p *pluginPrinter) line(mark byte, s string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if mark == '!' {
		p.mistakes = true
	}
	if !p.color {
		fmt.Printf("%c %s\n", mark, s)
		return
	}
	sgr := map[byte]string{'>': "36", '<': "32", '!': "31", '|': "33", '#': "2", '=': "1"}[mark]
	fmt.Printf("\x1b[%sm%c %s\x1b[m\n", sgr, mark, s)
}

func (p *pluginPrinter) code() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mistakes {
		return 1
	}
	return 0
}
