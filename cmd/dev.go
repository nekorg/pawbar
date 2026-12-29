// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

//go:build dev

package cmd

// devTools is what the dev tag adds to the command line.
type devTools struct {
	Dev devCmd `cmd:"" help:"Preview and screenshot tooling."`
}

type devCmd struct {
	Preview    previewCmd    `cmd:"" help:"Render the bar in a headless sway and save a PNG."`
	Screenshot screenshotCmd `cmd:"" help:"Capture the running bar through kitty."`
}
