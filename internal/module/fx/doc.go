// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package fx has typed handles on pawbar's built-in shader effects,
// generated from their Params and State declarations. Effects of your own
// stay on the string-keyed ctx.Effect(name).
package fx

//go:generate go test -run TestGenerated -update
