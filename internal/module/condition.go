// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import "fmt"

// Condition is a bare expr-lang expression that decides something per
// render, like a state's `when:`.
type Condition struct {
	x *expression
}

// CompileCondition parses src, an expression without braces.
func CompileCondition(src string) (*Condition, error) {
	x, err := compileExpr(src)
	if err != nil {
		return nil, err
	}
	return &Condition{x: x}, nil
}

// String returns the source.
func (c *Condition) String() string { return c.x.src }

// Vars lists the names the condition reads at the top level.
func (c *Condition) Vars() []string { return c.x.vars }

// Refs lists the literal keys read off root, `states` in `states.muted`.
func (c *Condition) Refs(root string) []string { return c.x.refs[root] }

// Eval reports whether the condition holds over env. A placeholder env
// lacks makes it false rather than an error: raw text and icons have no
// data at all.
func (c *Condition) Eval(env map[string]any) (bool, error) {
	for _, v := range c.x.vars {
		if _, ok := env[v]; !ok {
			return false, nil
		}
	}
	out, err := c.x.run(env)
	if err != nil {
		return false, err
	}
	b, ok := out.(bool)
	if !ok {
		return false, fmt.Errorf("%s: want true or false, got %T", c.x.src, out)
	}
	return b, nil
}
