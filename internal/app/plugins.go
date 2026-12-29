// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package app

import (
	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/plugin"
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

// RefreshPlugins looks for plugins and says what is wrong with them.
func RefreshPlugins(path string) []string {
	pluginProblems = plugin.Refresh(path, plugins)
	return pluginProblems
}

// PluginProblems is what the last look for plugins complained about.
func PluginProblems() []string { return pluginProblems }

// ReadConfig looks for plugins, whose modules the config may name, and
// reads the config.
func ReadConfig(path string) (*config.File, config.Issues) {
	for _, p := range RefreshPlugins(path) {
		logging.Log.Warn().Msgf("plugins: %s", p)
	}
	return config.Read(path)
}
