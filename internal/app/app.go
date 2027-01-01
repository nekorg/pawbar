// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package app is the running pawbar: it starts kitty, puts a bar on every
// monitor and keeps them there.
package app

import (
	"fmt"
	"os"

	"github.com/nekorg/pawbar/internal/bar"
	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/logging"
	_ "github.com/nekorg/pawbar/internal/modules/builtin"
	"github.com/nekorg/pawbar/internal/session"
	"github.com/rs/zerolog"
)

// Options is what the command line decides about a run.
type Options struct {
	ConfigPath string
	// Example is written to ConfigPath when nothing is there, nil for never.
	Example  []byte
	LogLevel zerolog.Level
	// Outputs overrides bar.outputs, nil when the config decides.
	Outputs             *config.OutputSel
	ExitWithoutMonitors bool
	Strict              bool
}

// Run puts up the bars and returns the exit status once a signal stops it.
func Run(o Options) int {
	leash := takeLeash()
	lock, holder, err := awaitLock(leash)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pawbar is already running")
		if holder > 0 {
			fmt.Fprintf(os.Stderr, " (pid %d)", holder)
		}
		fmt.Fprintf(os.Stderr, "\none pawbar puts a bar on every monitor; stop that one first\n(%v)\n", err)
		return 1
	}
	defer func() { _ = lock.Close() }()

	log := logging.Setup(os.Stderr, o.LogLevel)

	if wrote, err := writeExample(o.ConfigPath, o.Example); err != nil {
		log.Warn().Msgf("config: can't write the example: %v", err)
	} else if wrote {
		log.Info().Msgf("config: none found, wrote the example to %s", o.ConfigPath)
	}

	// The supervisor needs the bar-global settings even when --output
	// pins the selection: how many kitty processes to run is in there too.
	f, issues := ReadConfig(o.ConfigPath)
	for _, issue := range issues {
		log.Warn().Msgf("config: %s", issue.Error())
	}
	if issues.Fatal() {
		log.Warn().Msg("config: unreadable, putting a bar on every monitor")
	}
	sel := f.Bar.Outputs
	if o.Outputs != nil {
		sel = *o.Outputs
	}
	if sel.Empty() {
		log.Error().Msg("no monitors selected (bar.outputs: none), nothing to do")
		return 1
	}
	log.Info().Msgf("monitors: %s", sel)

	s := newSupervisor(log, o.ConfigPath, sel, o.Outputs, f, issues)
	hs, err := session.GetHandshake()
	if err != nil {
		log.Warn().Msgf("%s: %v", session.HandshakeEnv, err)
	}
	s.shared = bar.Shared{
		Strict:  o.Strict,
		Fixture: hs.Fixture,
		Control: hs.Control,
	}
	// The flag only ever turns waiting off, so it needs no "was it set"
	// bookkeeping: either side asking to leave is enough.
	s.leash = leash
	s.exitWithoutMonitors = o.ExitWithoutMonitors || f.Bar.ExitWithoutMonitors
	return s.run()
}
