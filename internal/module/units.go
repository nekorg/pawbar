// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"fmt"
	"strings"
)

const (
	Byte float64 = 1

	// IEC
	KiB = 1024 * Byte
	MiB = 1024 * KiB
	GiB = 1024 * MiB
	TiB = 1024 * GiB

	// SI (for those people...)
	KB = 1000 * Byte
	MB = 1000 * KB
	GB = 1000 * MB
	TB = 1000 * GB
)

// I don't think anyone with more than a PB/PiB of
// disk space cares for this, so it is what it is

type Unit struct {
	Div  float64
	Name string
}

type UnitSystem int

const (
	IEC UnitSystem = iota
	SI
)

var (
	unitsIEC = []Unit{
		{TiB, "TiB"},
		{GiB, "GiB"},
		{MiB, "MiB"},
		{KiB, "KiB"},
		{Byte, "B"},
	}

	unitsSI = []Unit{
		{TB, "TB"},
		{GB, "GB"},
		{MB, "MB"},
		{KB, "kB"},
		{Byte, "B"},
	}
)

var unitNames = map[string]Unit{
	"b": {Byte, "B"}, "byte": {Byte, "B"}, "bytes": {Byte, "B"},
	"kib": {KiB, "KiB"}, "kibibyte": {KiB, "KiB"}, "kibibytes": {KiB, "KiB"},
	"mib": {MiB, "MiB"}, "mibibyte": {MiB, "MiB"}, "mibibytes": {MiB, "MiB"},
	"gib": {GiB, "GiB"}, "gibibyte": {GiB, "GiB"}, "gibibytes": {GiB, "GiB"},
	"tib": {TiB, "TiB"}, "tebibyte": {TiB, "TiB"}, "tebibytes": {TiB, "TiB"},

	"kb": {KB, "kB"}, "kilobyte": {KB, "kB"}, "kilobytes": {KB, "kB"},
	"mb": {MB, "MB"}, "megabyte": {MB, "MB"}, "megabytes": {MB, "MB"},
	"gb": {GB, "GB"}, "gigabyte": {GB, "GB"}, "gigabytes": {GB, "GB"},
	"tb": {TB, "TB"}, "terabyte": {TB, "TB"}, "terabytes": {TB, "TB"},
}

func unitsOf(sys UnitSystem) []Unit {
	switch sys {
	case SI:
		return unitsSI
	default:
		return unitsIEC
	}
}

// ChooseUnit is the largest unit that keeps bytes at 1 or more.
func ChooseUnit(bytes uint64, sys UnitSystem) Unit {
	units := unitsOf(sys)
	for _, u := range units {
		if float64(bytes)/u.Div >= 1.0 {
			return u
		}
	}

	return units[len(units)-1]
}

// Of is v bytes in u.
func (u Unit) Of(v uint64) float64 {
	return float64(v) / u.Div
}

func ParseUnit(s string) (Unit, error) {
	u, ok := unitNames[s]
	if !ok {
		return Unit{}, fmt.Errorf("cannot parse unit name %q", s)
	}

	return u, nil
}

// BitName is u's name for bits: kB is kb, MiB is Mib.
func (u Unit) BitName() string {
	return strings.TrimSuffix(u.Name, "B") + "b"
}
