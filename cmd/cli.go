package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/alecthomas/kong"
	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/plugin"
	"github.com/rs/zerolog"
)

// cli is pawbar's command line. A bare `pawbar` is `pawbar run`.
type cli struct {
	Config       string           `help:"config file path (default $XDG_CONFIG_HOME/pawbar/pawbar.yaml)" env:"PAWBAR_CONFIG" placeholder:"PATH"`
	LogLevel     string           `help:"log level: trace, debug, info, warn or error" env:"PAWBAR_LOG_LEVEL" enum:"trace,debug,info,warn,error" default:"info"`
	KittyCmd     string           `help:"kitty binary to use, overriding bar.kitty.command" env:"PAWBAR_KITTY_CMD" hidden:""`
	KittyPersist persistMode      `help:"force kitty persist texture support: auto, on or off" env:"PAWBAR_KITTY_PERSIST" hidden:"" placeholder:"auto|on|off"`
	Version      kong.VersionFlag `help:"print the version and exit"`

	Run        runCmd     `cmd:"" default:"withargs" help:"Run the bar (what a bare pawbar does)."`
	ConfigCmd  configCmd  `cmd:"" name:"config" help:"Check and inspect the config."`
	Plugin     pluginCmd  `cmd:"" help:"Install plugins, and run one by hand."`
	Dev        devCmd     `cmd:"" help:"Preview and screenshot tooling."`
	Shaders    shadersCmd `cmd:"" help:"Shader effect tooling."`
	VersionCmd versionCmd `cmd:"" name:"version" help:"Print the version, the kitty in use and what it supports."`
}

type runCmd struct {
	Strict              bool     `help:"refuse to start on any config issue" env:"PAWBAR_STRICT"`
	Output              []string `help:"monitor(s) to put a bar on, overriding bar.outputs; repeatable, or all/none" env:"PAWBAR_OUTPUT" placeholder:"NAME"`
	ExitWithoutMonitors bool     `help:"exit instead of waiting when the compositor reports no monitors" env:"PAWBAR_EXIT_WITHOUT_MONITORS"`
}

func (c *runCmd) Run() error {
	return exit(supervise(outputList(c.Output).sel(), c.ExitWithoutMonitors, c.Strict))
}

type configCmd struct {
	Check    checkCmd    `cmd:"" help:"Validate the config; exit 1 on any issue."`
	Resolved resolvedCmd `cmd:"" help:"Print the resolved per-slot configuration."`
	Defaults defaultsCmd `cmd:"" help:"List modules, or print the defaults they ship."`
}

type checkCmd struct{}

func (checkCmd) Run() error { return exit(checkConfig()) }

type resolvedCmd struct {
	Output string `help:"monitor whose bar to show (default: the shared config)" placeholder:"NAME"`
}

func (c *resolvedCmd) Run() error { return exit(dumpResolved(c.Output)) }

type defaultsCmd struct {
	Modules []string `arg:"" optional:"" help:"modules to print; none lists every module"`
}

func (c *defaultsCmd) Run() error {
	for _, p := range plugin.Refresh(configPath(), plugins) {
		fmt.Fprintf(os.Stderr, "plugins: %s\n", p)
	}
	return exit(printDefaults(c.Modules))
}

type devCmd struct {
	Preview    previewCmd    `cmd:"" help:"Render the bar in a headless sway and save a PNG."`
	Screenshot screenshotCmd `cmd:"" help:"Capture the running bar through kitty."`
}

type shadersCmd struct {
	Warmup warmupCmd `cmd:"" help:"Compile effects and warm kitty's shader cache ahead of a start."`
}

// exitStatus carries a command's exit code out of kong's Run.
type exitStatus int

func (e exitStatus) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

func exit(code int) error {
	if code == 0 {
		return nil
	}
	return exitStatus(code)
}

// state the commands read once the command line is parsed
var (
	cfgFlag  string
	logLevel = zerolog.InfoLevel
)

// kongExit unwinds out of kong when it wants to exit (after --help).
type kongExit int

// Pawbar parses the command line and runs the chosen command.
func Pawbar() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func newParser(c *cli, stdout, stderr io.Writer) *kong.Kong {
	return kong.Must(c,
		kong.Name("pawbar"),
		kong.Description("A status bar where every surface is a kitty window."),
		kong.Writers(stdout, stderr),
		kong.Vars{"version": readStamp().String()},
		kong.ConfigureHelp(kong.HelpOptions{Compact: true}),
		kong.Exit(func(code int) { panic(kongExit(code)) }),
	)
}

func run(args []string, stdout, stderr io.Writer) (code int) {
	var c cli
	k := newParser(&c, stdout, stderr)
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(kongExit)
			if !ok {
				panic(r)
			}
			code = int(e)
		}
	}()
	ctx, err := k.Parse(args)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pawbar: %v\nsee pawbar --help\n", err)
		return 2
	}

	cfgFlag = c.Config
	logLevel, _ = zerolog.ParseLevel(c.LogLevel)
	config.SetKittyCommand(c.KittyCmd)
	kittyPersist = c.KittyPersist

	err = ctx.Run()
	var st exitStatus
	switch {
	case err == nil:
		return 0
	case errors.As(err, &st):
		return int(st)
	default:
		_, _ = fmt.Fprintf(stderr, "pawbar: %v\n", err)
		return 1
	}
}
