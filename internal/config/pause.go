// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"errors"
	"fmt"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/yamlx"
)

// PauseAnimations says when [Animated] effects stand still: never (false),
// always (true), or while any of the listed power states holds.
type PauseAnimations struct {
	Always     bool
	Battery    bool
	PowerSaver bool
}

func (p *PauseAnimations) UnmarshalYAML(n ast.Node) error {
	if on, ok := yamlx.Bool(n); ok {
		*p = PauseAnimations{Always: on}
		return nil
	}
	var names []string
	switch {
	case yamlx.IsString(n):
		names = []string{yamlx.Text(n)}
	case yamlx.KindOf(n) == yamlx.Seq:
		if err := yamlx.Decode(n, &names); err != nil {
			return err
		}
	default:
		return errors.New("must be true, false, battery, power-saver or a list of the last two")
	}
	var v PauseAnimations
	for _, name := range names {
		switch name {
		case "battery":
			v.Battery = true
		case "power-saver":
			v.PowerSaver = true
		default:
			return fmt.Errorf("unknown power state %q, want battery or power-saver", name)
		}
	}
	*p = v
	return nil
}
