---
prev:
  text: 'FAQ'
  link: '/docs/faq'
next:
  text: 'Writing a plugin'
  link: '/docs/writing-a-plugin'
---
# Writing a module

A module is a Go package with one struct, one embedded yaml file and an
`init` that registers them. No channels, no locks, no select loops: pawbar
runs every module on a goroutine it owns and calls you one thing at a
time. You write the part that knows how to ask the system a question, and
pawbar does the styling, layout, states, bindings, hot reload and error
reporting. That's the deal. It is a pretty good deal.

If you would rather not write Go, or not ask us first, write a
[plugin](/docs/writing-a-plugin).

This page builds a complete module, a pomodoro timer, then covers the rest
of the SDK.

## Where it lives

Modules are compiled into pawbar. Add a package under `internal/modules/`
and blank-import it from `internal/modules/builtin/builtin.go`:

```
internal/modules/pomodoro/
├── pomodoro.go
└── pomodoro.yaml
```

```go
import (
	// ...
	_ "github.com/nekorg/pawbar/internal/modules/pomodoro"
)
```

The SDK itself is `pkg/module`, with typed effect handles in
`pkg/module/fx`.

## The module

`pomodoro.go`:

```go
package pomodoro

import (
	_ "embed"
	"fmt"
	"time"

	"github.com/nekorg/pawbar/pkg/module"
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

`pomodoro.yaml`, the shipped defaults:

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

That is the whole module. A user can now write `- pomodoro`, restyle every
state, rebind the buttons, use `{round}` in an expression, and get a config
error with a line number if they typo `{lfet}`, all without the module
knowing any of it exists.

## What `Define` reads

`module.Define` takes a constructor, a `Def`, and the verbs. Everything
else comes from the types:

| from | becomes |
|---|---|
| `Options` fields with `yaml:` tags | the module's config keys, decoded and validated per entry, overridable from `states:` |
| `data` fields with `ph:` and `doc:` tags | placeholders. A field is a string, bool, number or `time.Time`; a time takes a strftime spec |
| `Def.States` | condition states, merged in this order; `Set` on an undeclared one panics |
| `module.Verb(...)` | verbs, callable from `on:` bindings |
| `Def.Defaults` | the bottom layer of the cascade, in user config syntax |
| the hooks the type implements | which optional calls pawbar makes |

Use `module.None` for a module with no options or no placeholders. Use
`module.P`, a plain map, as the data type when placeholder names are only
known at run time. Formats are checked against the declared placeholders
at load, so a typo is a config error; a `module.P` module opts out of that
check, and a name its data lacks fails at render instead.

Option types in `pkg/module` parse the way users expect:
`module.Duration` (`5s`, `1m30s`), `module.Percent` (0 to 100),
`module.Color`, `module.Icon`, `module.Scale`, `module.Cursor`.

## The rules

- `Init` runs once. Subscribe to sources, take service and effect handles,
  read the initial state. Returning an error puts the module in its error
  chip and logs why.
- `Render` runs after every delivered event, verb and hook. It only reads
  the module's state and writes segments; no I/O.
- Everything runs on the module's goroutine. Blocking work goes in
  `ctx.Go(fn)`, and `fn` must not touch module state; send the result back
  through a source.
- `ctx.Options()` is always current. Read it when you need it instead of
  caching the pointer across hooks, because states and reloads swap it.

## Sources

`module.On(ctx, source, fn)` subscribes `fn` to a source. Values arrive one
at a time on the module goroutine, and subscriptions close when the module
stops.

| source | emits |
|---|---|
| `module.Tick(d)` | the time, every `d` |
| `module.AlignedTick(d)` | the time, on wall-clock boundaries; realigns after suspend |
| `module.NewTicker(d).Source()` | a tick whose interval `Set` can change at run time |
| `module.Chan(ch)` | values from your own channel |
| `module.ChanWake(ch, wake)` | the same, with `wake` called after resume from suspend |
| `module.NewSource(open)` | anything: `open` starts the work, calls `emit`, returns a `Conn` to stop it |

The pomodoro above ticks every second even while paused, which costs
nothing worth measuring. A module that polls something expensive should
hold a `Ticker` and change its interval instead, the way `cpu` does from
`OnState`.

Anything that missed events while the machine slept should use `ChanWake`
or a `NewSource` with a `Wake`, and re-read its state there. Otherwise the
bar shows what was true before suspend, confidently and forever.

## Optional hooks

Implement any of these on the module type and pawbar calls it:

| method | called when |
|---|---|
| `OnState(ctx)` | the active states, and so the resolved options, changed |
| `OnConfig(ctx) error` | the entry changed on hot reload; returning `nil` keeps the module running, an error restarts it |
| `OnHover(ctx, entered, region)` | the pointer entered or left the module |
| `OnMouse(ctx, ev)` | raw mouse events, after `on:` bindings ran |
| `Stop(ctx)` | the module is torn down; release what the context does not |

Without `OnConfig` every config change restarts the module, which is
correct and only slow if `Init` is. Hover styling and `on: hover` need no
code; `OnHover` is for modules that fetch something on hover. `OnMouse` is
for per-region behaviour a verb cannot express.

## Writing output

`Render` gets a `Writer`:

| call | emits |
|---|---|
| `w.Text(d, opts...)` | the active format rendered with `d`; elastic parts, compact levels and inline styles included |
| `w.Raw(s, opts...)` | literal text, styled by the cascade, never shrunk |
| `w.Icon(img, key, cells, opts...)` | an image over `cells` columns; `key` must identify the picture exactly |

Call them as many times as you like. Each call is one segment, and options
shape it:

| option | does |
|---|---|
| `module.States(names...)` | resolve this segment's style with extra states, like `ws` styling the active workspace |
| `module.Region(id)` | tag it for mouse routing; clicks carry `id` in `VerbArgs.Region` and `Mouse.Region` |
| `module.WithCursor(c)` | pointer shape over this segment |
| `module.Use(effect)` | attach a shader effect handle to it |

Set `Items: true` in `module.Def` for a row of independently styled
items. Declare their states in `Def.States` and pass them with
`module.States` on each call. A module-wide `Set` would light up the
whole bloody row.

Each nonempty call is one item. The entry's [`gap` and
`separator`](/docs/configuration#item-gaps) go between calls.
Emit an icon and its label separately and you get a divider down the
middle. The writer applies `item.padding` per call and module padding
once around the lot. List any effects you attach in `AttachedEffects`.
The user controls those under `item.effects`.

## Verbs

```go
module.Verb("set-brightness", "set brightness to the given percentage",
	func(m *backlight, a module.VerbArgs) error { ... })
```

`VerbArgs` carries the extra words from the binding (`set-brightness 100`
gives `Args: ["100"]`), the region under the pointer, and the pointer
position. `a.Anchor()` is where a menu opened by the verb should go:
`ctx.Menus()` opens it there, on the right monitor at the right scale. A
returned error is logged.

Mark a verb that opens a menu with `module.Menu`, after the function:

```go
module.Verb("menu", "open the menu at the pointer", (*backlight).menu, module.Menu)
```

The mark gives the verb the usual delay under `on: hover` and lets
[`switch_on_hover`](/docs/configuration#menus-on-hover) find it. `a.Hover`
says the pointer ran the verb rather than a click. `a.Anchor()` passes that
on, which is how the menu knows to leave the keyboard alone. It also carries
the module's box and the binding's
[`align`](/docs/configuration#where-menus-open). Build your anchors with it;
one made by hand from the pixels does not know its
module and settles for the pointer.

## Effects and services

Built-in shader effects have typed handles in `pkg/module/fx`, generated
from their parameters:

```go
m.meter = fx.Meter(ctx)    // in Init
m.meter.SetLevel(0.4)      // whenever
w.Text(d, module.Use(m.meter))
```

Taking the handle attaches the effect. Users still tune it in yaml or turn
it off with `meter: false`. A user effect from a `.slang` file goes through
the string-keyed `ctx.Effect(name)`.

Shared system connections live in `internal/services`: `pulse`, `sni`,
`hypr`, `i3`, `ddc`. `pulse.Use(ctx)` returns the one shared connection,
reference counted and released when the module stops, so ten volume
entries do not open ten sockets. New daemons get a service when more than
one module will want them; otherwise keep the connection in the module.

## Context

| method | returns |
|---|---|
| `ctx.Options()` | the resolved options |
| `ctx.Monitor()` | the monitor this bar is on; read it each time, it changes |
| `ctx.States()` | the active state names |
| `ctx.ActiveBlock()` | the resolved block, e.g. to read the active format |
| `ctx.Menus()` | menus on this module's bar |
| `ctx.Log(format, args...)` | a log line prefixed with the module name |
| `ctx.Go(fn)` | runs blocking work off the module goroutine |
| `ctx.Refresh()` | an extra redraw; rarely needed |
| `ctx.OnTeardown(fn)` | `fn` runs at stop, after `Stop` |

## Testing

```sh
make
CGO_LDFLAGS="$PWD/native/resvg/target/release/libpawbar_resvg.a" go test ./...
```

`internal/modules/builtin` compiles every module as a bare entry, so broken
defaults (unknown keys, bad colors, a binding to an undeclared verb) fail
the build. It also checks that `docs/docs/modules.md` has a section for
every module with its shipped defaults, options, placeholders, states and
verbs, so document the module or the tests will make you.

Then look at it:

```sh
pawbar config defaults pomodoro
pawbar dev preview --out bar.png --click pomodoro
```

`dev preview` renders in a headless sway, so nothing lands on your real
desktop.

## Build notes

- `make` builds the rust svg renderer and `pawbar-hold` first and hands
  them to the Go build. A bare `go build` fails on undefined
  `pawbar_svg_*` symbols; that is the rust library missing, not you.
- The default build uses the `kittyonly` tag, which drops vaxis's terminal
  compatibility layer since pawbar only ever runs inside its own kitty.
  `make TAGS=netgo` builds without it, which is what you want when testing
  against upstream vaxis.

Send it as a PR. If the daemon it talks to has an undocumented D-Bus
interface, the PR description is the place to vent.
