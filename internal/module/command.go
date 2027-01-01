// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"errors"
	"os/exec"
	"regexp"
	"slices"
	"strings"

	"github.com/goccy/go-yaml/ast"

	"github.com/nekorg/pawbar/internal/yamlx"
)

// Command is argv: text goes through sh -c, a list runs as is.
type Command []string

func (c *Command) UnmarshalYAML(n ast.Node) error {
	if yamlx.IsSeq(n) {
		var argv []string
		if err := yamlx.Decode(n, &argv); err != nil {
			return err
		}
		if len(argv) == 0 || argv[0] == "" {
			return errors.New("command list is empty")
		}
		*c = argv
		return nil
	}
	var s string
	if err := yamlx.Decode(n, &s); err != nil {
		return err
	}
	if strings.TrimSpace(s) == "" {
		return errors.New("command is empty")
	}
	*c = Command{"sh", "-c", s}
	return nil
}

// Text is what the shell gets, if there is one.
func (c Command) Text() (string, bool) {
	if len(c) == 3 && c[0] == "sh" && c[1] == "-c" {
		return c[2], true
	}
	return "", false
}

// MarshalYAML writes c the way a config does.
func (c Command) MarshalYAML() (any, error) {
	if s, ok := c.Text(); ok {
		return s, nil
	}
	return []string(c), nil
}

func (c Command) String() string {
	if s, ok := c.Text(); ok {
		return s
	}
	return strings.Join(c, " ")
}

func (c Command) Cmd() *exec.Cmd {
	return exec.Command(c[0], c[1:]...)
}

var (
	plainWord  = regexp.MustCompile(`^[\w./+@%,:-]+$`)
	shellWords = strings.Fields(". : case cd command eval export for if read set test trap ulimit umask unset until while")
)

// Program is the first thing c starts, empty when only the shell can tell.
func (c Command) Program() string {
	s, ok := c.Text()
	if !ok {
		return c[0]
	}
	words := strings.Fields(s)
	if len(words) > 1 && words[0] == "exec" {
		words = words[1:]
	}
	if len(words) == 0 || !plainWord.MatchString(words[0]) || slices.Contains(shellWords, words[0]) {
		return ""
	}
	return words[0]
}
