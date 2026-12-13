package preview

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/yamlx"
	"github.com/nekorg/pawbar/pkg/module"
)

type Fixture struct {
	Modules map[string]ModuleFixture `yaml:"modules"`
}

type ModuleFixture struct {
	States   []string         `yaml:"states"`
	Data     map[string]any   `yaml:"data"`
	Segments []SegmentFixture `yaml:"segments"`
	Hidden   bool             `yaml:"hidden"`
}

type SegmentFixture struct {
	Region string         `yaml:"region"`
	States []string       `yaml:"states"`
	Data   map[string]any `yaml:"data"`
	Raw    string         `yaml:"raw"`
	Icon   string         `yaml:"icon"`
}

// deterministic snapshot covering all builtin modules.
func DefaultFixture() *Fixture {
	now := time.Date(2026, 12, 10, 14, 32, 0, 0, time.UTC)
	return &Fixture{
		Modules: map[string]ModuleFixture{
			"ws": {
				Segments: []SegmentFixture{
					{Region: "1", States: []string{"occupied"}, Data: wsData(1, 1)},
					{Region: "2", States: []string{"occupied", "active"}, Data: wsData(2, 1)},
					{Region: "3", States: []string{"empty"}, Data: wsData(3, 0)},
					{Region: "4", States: []string{"occupied", "urgent"}, Data: wsData(4, 1)},
					{Region: "5", States: []string{"empty"}, Data: wsData(5, 0)},
				},
			},
			"window": {
				Data: map[string]any{
					"title":         "pawbar - visual architecture - Neovim",
					"class":         "kitty",
					"initial_title": "kitty",
					"initial_class": "kitty",
					"workspace":     "2",
					"pid":           4242,
					"xwayland":      false,
				},
			},
			"clock": {
				Data: map[string]any{
					"time": now,
				},
			},
			"mpris": {
				States: []string{"playing"},
				Data: map[string]any{
					"artists": "Nujabes",
					"title":   "Feather",
				},
			},
			"tray": {
				Segments: []SegmentFixture{
					{Region: "0", Icon: "#59c2ff"},
					{Region: "1", Icon: "#aad94c"},
				},
			},
			"sessioncontrols": {
				Data: map[string]any{},
			},
			"powerprofiles": {
				States: []string{"balanced"},
				Data:   map[string]any{"profile": "balanced"},
			},
			"volume": {
				Data: map[string]any{
					"icon": "󰕾",
					"vol":  68,
					"sink": "Built-in Audio",
				},
			},
			"backlight": {
				Data: map[string]any{
					"icon":    "󰃠",
					"light":   75,
					"now":     750,
					"max":     1000,
					"backend": "sysfs",
				},
			},
			"battery": {
				Data: map[string]any{
					"icon":    "󰂀",
					"bat":     82,
					"hours":   4,
					"minutes": 25,
				},
			},
			"cpu": {
				Data: map[string]any{"cpu": 24},
			},
			"ram": {
				Data: map[string]any{
					"icon":     "",
					"used":     8.4,
					"free":     7.6,
					"total":    16.0,
					"used_pct": 52,
					"free_pct": 48,
					"unit":     "GiB",
				},
			},
			"disk": {
				Data: map[string]any{
					"icon":     "󰋊",
					"used":     142.5,
					"free":     357.5,
					"total":    500.0,
					"used_pct": 29,
					"free_pct": 71,
					"unit":     "GiB",
				},
			},
			"wifi": {
				States: []string{"connected"},
				Data: map[string]any{
					"icon":      "󰤨",
					"ssid":      "Studio-5G",
					"interface": "wlan0",
					"strength":  88,
				},
			},
			"bluetooth": {
				States: []string{"connected"},
				Data:   map[string]any{"device": "WH-1000XM5"},
			},
			"locale": {
				Data: map[string]any{"locale": "US"},
			},
			"idleinhibitor": {
				States: []string{"inactive"},
				Data:   map[string]any{},
			},
			"custom": {
				Data: map[string]any{},
			},
		},
	}
}

func LoadFixture(path string) (*Fixture, error) {
	base := DefaultFixture()
	if path == "" || path == "default" {
		return base, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var over Fixture
	if err := yamlx.Unmarshal(b, &over); err != nil {
		return nil, fmt.Errorf("fixture %s: %w", path, err)
	}
	for name, mf := range over.Modules {
		normalizeData(mf.Data)
		for i := range mf.Segments {
			normalizeData(mf.Segments[i].Data)
		}
		base.Modules[name] = mf
	}
	return base, nil
}

func normalizeData(m map[string]any) {
	if m == nil {
		return
	}
	// goccy decodes untyped integers as uint64 or int64; modules hand
	// placeholders over as int
	for k, v := range m {
		switch n := v.(type) {
		case uint64:
			m[k] = int(n)
		case int64:
			m[k] = int(n)
		}
	}
	if raw, ok := m["time"].(string); ok {
		for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02 15:04", "15:04:05", "15:04"} {
			if t, err := time.Parse(layout, raw); err == nil {
				m["time"] = t
				break
			}
		}
	}
}

// returns a factory suitable for core.Engine.SetModuleFactory.
// spacer and sessioncontrols keep their real implementation (no external services).
func ModuleFactory(f *Fixture) func(*config.Instance) module.Instance {
	return func(inst *config.Instance) module.Instance {
		if inst.Def.Spacer || inst.Name == "sessioncontrols" {
			return inst.Def.New()
		}
		mf, ok := f.Modules[inst.Name]
		if !ok {
			mf = ModuleFixture{Data: map[string]any{}}
		}
		var states []module.StateDef
		for _, st := range mf.States {
			states = append(states, module.State(st, ""))
		}
		return module.Erase(&fixtureModule{name: inst.Name, mf: mf, states: states}, states...)
	}
}

type fixtureModule struct {
	name   string
	mf     ModuleFixture
	states []module.StateDef
}

func (m *fixtureModule) Init(ctx *module.Ctx[module.None]) error {
	for _, st := range m.states {
		st.Set(ctx, true)
	}
	return nil
}

func (m *fixtureModule) OnMouse(*module.Ctx[module.None], module.Mouse) {}

func (m *fixtureModule) Render(w *module.Writer[module.P]) {
	if m.mf.Hidden {
		return
	}
	if len(m.mf.Segments) > 0 {
		for i, seg := range m.mf.Segments {
			var opts []module.SegOpt
			if len(seg.States) > 0 {
				opts = append(opts, module.States(seg.States...))
			}
			if seg.Region != "" {
				opts = append(opts, module.Region(seg.Region))
			}
			switch {
			case seg.Icon != "":
				if i > 0 {
					w.Raw(" ")
				}
				img := synthIcon(seg.Icon)
				w.Icon(img, "fixture:"+m.name+":"+seg.Icon+":"+strconv.Itoa(i), 2, opts...)
			case seg.Raw != "":
				w.Raw(seg.Raw, opts...)
			default:
				w.Text(module.P(seg.Data), opts...)
			}
		}
		return
	}
	w.Text(module.P(m.mf.Data))
}

func synthIcon(hex string) image.Image {
	c := parseHex(hex)
	const sz = 24
	img := image.NewNRGBA(image.Rect(0, 0, sz, sz))
	cx, cy := float64(sz-1)/2, float64(sz-1)/2
	rOut := float64(sz)/2 - 2
	rIn := rOut * 0.42
	for y := range sz {
		for x := range sz {
			dx, dy := float64(x)-cx, float64(y)-cy
			d := dx*dx + dy*dy
			if d <= rOut*rOut {
				px := c
				if d <= rIn*rIn {
					px = color.NRGBA{R: 0x0b, G: 0x0e, B: 0x14, A: 0xff}
				}
				img.SetNRGBA(x, y, px)
			}
		}
	}
	return img
}

func parseHex(s string) color.NRGBA {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return color.NRGBA{R: 0x59, G: 0xc2, B: 0xff, A: 0xff}
	}
	r, err1 := strconv.ParseUint(s[0:2], 16, 8)
	g, err2 := strconv.ParseUint(s[2:4], 16, 8)
	b, err3 := strconv.ParseUint(s[4:6], 16, 8)
	if err1 != nil || err2 != nil || err3 != nil {
		return color.NRGBA{R: 0x59, G: 0xc2, B: 0xff, A: 0xff}
	}
	return color.NRGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 0xff}
}

// wsData is one workspace's placeholders
func wsData(n, windows int) map[string]any {
	name := strconv.Itoa(n)
	return map[string]any{"id": n, "name": name, "num": n, "label": name, "monitor": "", "windows": windows}
}
