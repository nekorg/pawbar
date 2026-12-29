// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package sdk holds the schema of the plugin protocol, and checks that pawbar
// and the SDKs stick to it.
package sdk

//go:generate go test -run "TestGenerated|TestReference" -update
