package cmd

import "github.com/nekorg/pawbar/internal/app"

type warmupCmd struct {
	All     bool `help:"also precompile unused built-in and user effects into the cache"`
	NoKitty bool `help:"skip warming kitty's glsl shader cache"`
}

func (c *warmupCmd) Run() error { return exit(app.Warmup(configPath(), c.All, c.NoKitty)) }
