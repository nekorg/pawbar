// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

//go:build !dev

package bar

import "time"

// what the dev tag adds, left out

type barControl struct{}

func (barControl) calls() <-chan struct{}   { return nil }
func (barControl) waited() <-chan time.Time { return nil }
func (barControl) updated()                 {}
func (barControl) close()                   {}

func (l *barLoop) startControl() error   { return nil }
func (l *barLoop) control(struct{}) bool { return false }
func (l *barLoop) controlWaited()        {}
func (l *barLoop) maybeReplyReady()      {}
