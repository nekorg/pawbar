# Contributing

How to build and test pawbar, and how to write a built-in module. Modules can also be written as
[plugins](https://pawbar.codelif.in/docs/plugins), in any language and outside of this repository.

## Building

Building requires Go 1.25.6+, cargo, make and a C compiler.

```sh
git clone https://github.com/nekorg/pawbar.git
cd pawbar
make
```

Always build with `make`. It also compiles the Rust and C code in `native`, which `go build` alone
doesn't.

On Nix, `nix develop` opens a shell with all build dependencies, `slangc` and `gomod2nix`.

### Build tags

The default is `make TAGS=kittyonly,netgo`.

| Tag | Effect |
|---|---|
| `kittyonly` | removes the support for other terminals from [vaxis](https://github.com/nekorg/pawxis), the terminal library |
| `netgo` | uses the DNS resolver of Go instead of the one in libc |
| `dev` | adds the commands `pawbar dev preview` and `pawbar dev screenshot` |

### Preview and screenshots

`pawbar dev screenshot --out=bar.png` takes a screenshot of the running bar.

`pawbar dev preview` renders a config in a headless sway session and writes the result to
`pawbar-preview.png`. It requires `sway` and `grim`. The modules are replaced by fixed values from
`internal/preview/fixture.go`, so the output doesn't depend on the machine. Other values can be passed
as a YAML file with `--fixture`:

```yaml
modules:
  battery:
    states: [critical]
    data: {percent: 7, icon: "󰂃"}
```

## Testing

Run all tests with `make test`. Flags for `go test` go into `TESTFLAGS`:

```sh
make test TESTFLAGS="-count=1 -run='TestShipped'"
```

The effect tests in a real kitty are skipped unless `PAWBAR_INTEGRATION=1` is set. They require
`sway`, `grim`, kitty and `slangc`.

### Generated files

| After a change to | Run | Output |
|---|---|---|
| `sdk/protocol.schema.json` or the SDKs | `go generate ./sdk` | the types of the Python and Go SDK, and their reference pages in the docs |
| the parameters of a built-in effect | `go generate ./internal/module/fx` | the Go types for the effects |
| `go.mod` | `gomod2nix` | `gomod2nix.toml`, for the Nix build |

## Source layout

| Folder | Contents |
|---|---|
| `cmd` | command line |
| `internal/app` | startup, the kitty process, and one bar per monitor |
| `internal/bar` | a single bar with its input, animations and tooltips |
| `internal/config` | config parsing and validation |
| `internal/core` | module runtime |
| `internal/draw` | layout, text and icons |
| `internal/effects` | shader effects, with the built-in ones in `builtin` |
| `internal/menus` | menus and tooltips |
| `internal/module` | the Go API for modules |
| `internal/modules` | built-in modules |
| `internal/plugin` | plugin runtime |
| `internal/services` | system connections shared between modules |
| `native` | C and Rust code |
| `sdk` | plugin protocol, Python SDK and Go SDK |
| `docs` | website and example configs |
| `nix`, `packaging`, `scripts` | packages and releases |

The processes and the rendering are described in
[How it works](https://pawbar.codelif.in/docs/how-it-works).

## Documentation

The pages of the website are in `docs/docs`. To preview them locally:

```sh
cd docs
npm ci
npm run dev
```

## Writing a module

A module is a Go package with a struct, a YAML file for the default config, and an `init` function
that registers both. Each module runs on its own goroutine and handles one event at a time, so locks
aren't necessary. Styling, layout, states, mouse bindings, hot reload and config errors are not part
of the module.

The example is a pomodoro timer. Left click starts and pauses it, right click resets it:

![A timer in a bar turns blue after a click, counts down, turns green for the break, and is reset](docs/public/shots/module-pomodoro.webp)

```
internal/modules/pomodoro/
├── pomodoro.go
└── pomodoro.yaml
```

`pomodoro.go`:

```go
package pomodoro

import (
	_ "embed"
	"fmt"
	"time"

	"github.com/nekorg/pawbar/internal/module"
)

//go:embed pomodoro.yaml
var defaults []byte

// Options are the module's own config keys.
type Options struct {
	Work module.Duration `yaml:"work"`
	Rest module.Duration `yaml:"rest"`
}

// data is what the format string can read.
type data struct {
	Left  string `ph:"left" doc:"time left in this phase, mm:ss"`
	Round int    `ph:"round" doc:"finished work phases"`
}

var (
	running = module.State("running", "the timer is counting down")
	resting = module.State("resting", "in a rest phase")
)

func init() {
	module.Define(func() *pomodoro { return &pomodoro{} }, module.Def{
		Name:     "pomodoro",
		Doc:      "work and rest timer",
		States:   []module.StateDef{running, resting},
		Defaults: defaults,
	},
		module.Verb("toggle", "start or pause the timer", (*pomodoro).toggle),
		module.Verb("reset", "back to the start of a work phase", (*pomodoro).reset),
	)
}

type pomodoro struct {
	ctx     *module.Ctx[Options]
	left    time.Duration
	round   int
	running bool
	resting bool
}

func (m *pomodoro) Init(ctx *module.Ctx[Options]) error {
	m.ctx = ctx
	m.left = ctx.Options().Work.Go()
	module.On(ctx, module.Tick(time.Second), func(time.Time) { m.tick() })
	return nil
}

func (m *pomodoro) tick() {
	if !m.running {
		return
	}
	if m.left -= time.Second; m.left > 0 {
		return
	}
	o := m.ctx.Options()
	if !m.resting {
		m.round++
	}
	m.resting = !m.resting
	m.left = o.Work.Go()
	if m.resting {
		m.left = o.Rest.Go()
	}
	resting.Set(m.ctx, m.resting)
}

func (m *pomodoro) toggle(module.VerbArgs) error {
	m.running = !m.running
	running.Set(m.ctx, m.running)
	return nil
}

func (m *pomodoro) reset(module.VerbArgs) error {
	m.running, m.resting = false, false
	m.left = m.ctx.Options().Work.Go()
	running.Set(m.ctx, false)
	resting.Set(m.ctx, false)
	return nil
}

func (m *pomodoro) Render(w *module.Writer[data]) {
	s := int(m.left / time.Second)
	w.Text(data{Left: fmt.Sprintf("%02d:%02d", s/60, s%60), Round: m.round})
}
```

`pomodoro.yaml`, the default config of the module:

```yaml
format: "󰔟 {left}"
work: 25m
rest: 5m
states:
  running: { fg: "@active" }
  resting: { fg: "@good", format: "󰒲 {left}" }
on:
  left: toggle
  right: reset
```

Colors in this file are limited to the
[built-in names](https://pawbar.codelif.in/docs/styling#colors), such as `@active`. Theme variables
aren't available.

Import the package in `internal/modules/builtin/builtin.go`:

```go
	_ "github.com/nekorg/pawbar/internal/modules/pomodoro"
```

After `make`, the module can be used in a config as `- pomodoro`.

### Registration

`module.Define` takes a constructor, a `module.Def`, and the [actions](#actions). Options and
placeholders are read from the struct tags:

| Tag | Defines |
|---|---|
| `yaml` in the options struct | an option, which can also be set per state |
| `ph` and `doc` in the data struct | a placeholder and its description. The field can be a string, a bool, a number or a `time.Time` |

| Field of `module.Def` | Value |
|---|---|
| `Name`, `Doc` | name in the config, and a short description |
| `Defaults` | contents of the YAML file |
| `States` | states set by the module. If several active states set the same key, the last one in this list is used |
| `Items` | `true` for a row of separate [items](#items) |
| `AttachedEffects` | names of the [effects](#effects) used in the code |

Use `module.None` as the type if there are no options or no placeholders. Use `module.P`, a map, if the
placeholder names are only known at run time. Formats are then not checked when the config is loaded.

Options can be plain Go types, or one of these from `internal/module`:

| Type | Values |
|---|---|
| `Duration` | `5s`, `1m30s` |
| `Percent` | a whole number from 0 to 100 |
| `Color` | any color of the config |
| `Length` | cells (`2`) or pixels (`6px`) |
| `Width` | a length, or a percentage of the monitor |
| `Box` | a length per side, such as padding |
| `Scale` | a unit for bytes, or `auto` |
| `Cursor` | the name of a pointer shape |
| `Format` | a format string |

For any other syntax, implement `UnmarshalYAML(ast.Node) error`. The returned error is shown with its
line number.

### Init and Render

Both methods are required.

`Init` runs once, and is the place for subscriptions and for reading the first values. If it returns an
error, the error is logged, and the bar shows `⚠` and the name of the module.

`Render` runs after every event, action and optional method, and writes the output. It has to return
quickly, so no file access, no D-Bus calls and no waiting.

All methods, event handlers and actions run on the module's goroutine. Run slow work with
`ctx.Go(fn)`, on a separate goroutine. `fn` must not access the fields of the module. Send the result
through a channel instead, and receive it with `module.Chan`.

`ctx.Options()` returns the current options. The pointer is replaced after a state or config change, so
call it again each time, or update a stored pointer in `OnState` and `OnConfig`.

Panics are logged. After two panics within 10 seconds, the module is stopped and replaced by `⚠` and
its name.

### Events

`module.On(ctx, source, fn)` calls `fn` for every value of a source, until the module is stopped.

| Source | Values |
|---|---|
| `module.Tick(d)` | the time, every `d` |
| `module.AlignedTick(d)` | the time, at full intervals of the clock, such as every full minute, and after resume from suspend |
| `module.NewTicker(d).Source()` | same as `Tick`, with an interval that can be changed with `Set` |
| `module.NewAlignedTicker(d).Source()` | same as `AlignedTick`, with an interval that can be changed with `Set` |
| `module.Chan(ch)` | values from the channel `ch` |
| `module.ChanWake(ch, wake)` | same as `Chan`. `wake` is called after resume from suspend |
| `module.NewSource(open)` | anything else. `open` is called with a function for emitting values, and returns a `Conn` with the methods `Stop` and `Wake` |

Signals sent during suspend are lost. For values that come from signals, use `ChanWake` or `NewSource`
and read them again in `wake`. Otherwise the bar shows old values until the next signal.

If the interval is an option, it can be different per state. Use a `Ticker` and call `Set` in
`OnState`, as in `internal/modules/cpu`.

### Optional methods

| Method | Called |
|---|---|
| `OnState(ctx)` | after a change of the active states, and so of the options |
| `OnConfig(ctx) error` | after a change of the entry in the config. Without this method, or if it returns an error, the module is restarted |
| `OnHover(ctx, entered, region)` | when the pointer enters or leaves the module |
| `OnMouse(ctx, ev)` | for every press, release and scroll step, after the bindings in `on` |
| `Stop(ctx)` | when the module is removed or pawbar exits, after all subscriptions are closed |

Hover colors, tooltips and `on: {hover: ...}` work without `OnHover`.

### Output

`Render` is called with a `Writer`:

| Method | Output |
|---|---|
| `w.Text(data, opts...)` | the format from the config, filled with `data` |
| `w.Raw(text, opts...)` | `text` without a format, in the style of the module |
| `w.Icon(img, key, cells, opts...)` | an image, `cells` columns wide. Images are cached by `key`, so it has to be unique per image |

These methods can be called several times. Without any output, the module is hidden. The options apply
to a single call:

| Option | Effect |
|---|---|
| `module.States(names...)` | adds states, as for the active workspace |
| `module.Region(id)` | makes a region with its own hover and clicks. `id` is passed to actions and `OnMouse` |
| `module.WithCursor(c)` | sets the pointer shape |
| `module.WithIcon(img, key, cells)` | adds an image in front of the text, in the same item |
| `module.TooltipData(data)` | uses different data for the tooltip |
| `module.Use(effect)` | applies an [effect](#effects) |

### Items

With `Items: true`, every `Text`, `Raw` or `Icon` call is a separate item, as in `ws` and `tray`. Items
are styled under [`item`](https://pawbar.codelif.in/docs/styling#items) in the config, and separated by
[`gap` and `separator`](https://pawbar.codelif.in/docs/arranging#workspaces-and-tray-icons).

For an icon with a label, use one `Text` call with `module.WithIcon`. Two calls would be two items, with
a separator in between.

States are set per item with `module.States`, not with `Set`.

### Actions

Actions are the values of `on` in the config. In the code they are called verbs. `module.Verb` takes a
name, a description, a function and options:

```go
module.Verb("change", "change the volume by +5 or -5, or set it to 50",
	(*volumeModule).change, module.Smooth, module.LevelArg)
```

| Option | Effect |
|---|---|
| `module.Smooth` | allows fractions of a step, for touchpads |
| `module.LevelArg` | allows only arguments such as `+5`, `-5` or `50`, which are parsed with `module.ParseLevel` |
| `module.WrapArg` | allows only the argument `wrap`, for `next` and `prev`. `module.StepIn` returns the next index |
| `module.Menu` | marks an action that opens a menu |

The function is called with a `module.VerbArgs`. If it returns an error, the error is logged.

| Field or method | Value |
|---|---|
| `Args` | the words after the name, `["+5"]` for `change +5` |
| `Button` | the key in `on`, such as `left` or `scroll-up` |
| `Region` | the region under the pointer |
| `Hover` | `true` if the action was triggered by hover |
| `StepCount()` | number of scroll steps, with `module.Smooth` |
| `Anchor()` | position for a menu |

### Menus

`OpenList` opens a menu with a list of entries:

```go
func (m *pomodoro) menu(a module.VerbArgs) error {
	return m.ctx.Menus().OpenList(a.Anchor(), &menu.List{Items: []menu.Item{
		{Label: "Skip", OnClick: func() { m.skip <- struct{}{} }},
	}})
}
```

`OnClick` runs on a different goroutine and must not access the fields of the module. In this example it
sends to a channel, which is received with `module.Chan`. Icons, check marks, separators and submenus
are fields of `menu.Item` in `internal/menus/menu`.

`OpenListH` returns a handle for updating the open menu. It blocks until the menu is visible, so call it
in `ctx.Go`.

For a menu with custom drawing, register it with `menus.Register` and open it with
`ctx.Menus().Open`, as in `internal/modules/clock/calendar.go`.

Always pass `a.Anchor()` as the position, and add `module.Menu` to the action.
[`align`](https://pawbar.codelif.in/docs/mouse#where-menus-open) and
[opening on hover](https://pawbar.codelif.in/docs/mouse#menus-on-hover) depend on them.

### Effects

`internal/module/fx` contains a Go type for every built-in
[effect](https://pawbar.codelif.in/docs/effects), with one method per parameter:

```go
m.meter = fx.Meter(ctx)          // in Init
m.meter.SetLevel(0.4)            // when the value changes
w.Text(d, module.Use(m.meter))   // in Render
```

Add the name of the effect to `AttachedEffects`. The parameters can then be changed in the config, and
`effects: {meter: false}` turns the effect off. If effects are unavailable, the methods do
nothing.

### Shared connections

Connections used by several modules are in `internal/services`, such as Hyprland and i3/sway.
Connections for a single module are in the folder of the module, such as
`internal/modules/volume/pulse`.

A connection is shared by declaring it with `services.New`:

```go
var service = services.New("pulse", connect)
```

`service.Use(ctx)` returns the same connection for all modules and config entries. It is opened on first use, and closed 5
seconds after the last module using it was stopped.

### Context

Other methods of `ctx`:

| Method | Result |
|---|---|
| `ctx.Monitor()` | the monitor of the bar, which can change at run time |
| `ctx.States()` | names of the active states |
| `ctx.ActiveBlock()` | the current style keys, including the format |
| `ctx.RGB(color)` | the color as displayed by kitty |
| `ctx.IconBox(span, region)`, `ctx.CellSize()` | size of an icon or of a cell in pixels, or 0 if not known yet |
| `ctx.Refresh()` | renders the module again. Rarely necessary, since this already happens after every event |
| `ctx.OnTeardown(fn)` | calls `fn` after `Stop` |
| `ctx.Log(format, args...)` | writes to the log, with the name of the module |

## Pull requests

Commit messages follow [Conventional Commits](https://www.conventionalcommits.org), because the release
notes are generated from them. `feat`, `fix`, `perf`, `refactor` and `docs` are included in the notes.

If the service behind a module has an undocumented D-Bus interface, the pull request description is
the place to vent.
