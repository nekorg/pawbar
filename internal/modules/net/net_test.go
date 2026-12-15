// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package net

import (
	"testing"

	"github.com/nekorg/pawbar/internal/lookup/units"
	"github.com/nekorg/pawbar/pkg/module"
)

func TestLinksSeesLoopback(t *testing.T) {
	nl, err := openRtnl()
	if err != nil {
		t.Skip(err)
	}
	defer func() { _ = nl.Close() }()
	all, err := nl.links(0)
	if err != nil {
		t.Fatal(err)
	}
	var lo link
	for _, l := range all {
		if l.loop {
			lo = l
		}
	}
	if lo.name != "lo" || lo.index == 0 {
		t.Fatalf("no loopback in dump: %+v", all)
	}
	one, err := nl.links(lo.index)
	if err != nil || len(one) != 1 || one[0].name != "lo" {
		t.Fatalf("single get: %+v %v", one, err)
	}
	if one[0].rx < lo.rx {
		t.Errorf("rx went backwards: %d then %d", lo.rx, one[0].rx)
	}
}

func TestRouteToLoopback(t *testing.T) {
	nl, err := openRtnl()
	if err != nil {
		t.Skip(err)
	}
	defer func() { _ = nl.Close() }()
	idx, err := nl.routeIface([]byte{127, 0, 0, 1})
	if err != nil {
		t.Fatal(err)
	}
	ls, err := nl.links(idx)
	if err != nil || len(ls) != 1 || !ls[0].loop {
		t.Fatalf("127.0.0.1 should route via lo, got %+v %v", ls, err)
	}
}

func TestHuman(t *testing.T) {
	auto := module.Scale{Dynamic: true}
	kib, _ := units.ParseUnit("kib")
	cases := []struct {
		bps  float64
		o    Options
		want string
	}{
		{0, Options{Scale: auto}, "0B"},
		{363_000, Options{Scale: auto, UseSI: true}, "363kB"},
		{1_500_000, Options{Scale: auto, UseSI: true}, "1.5MB"},
		{2048, Options{Scale: auto}, "2.0KiB"},
		{125_000, Options{Scale: auto, UseSI: true, Bits: true}, "1.0Mb"},
		{128, Options{Scale: auto, Bits: true}, "1.0Kib"},
		{5 << 20, Options{Scale: module.Scale{Unit: kib}}, "5120KiB"},
	}
	for _, c := range cases {
		if got := human(c.bps, &c.o); got != c.want {
			t.Errorf("human(%v, %+v) = %q, want %q", c.bps, c.o, got, c.want)
		}
	}
}

func TestPerSecIgnoresReset(t *testing.T) {
	if got := perSec(1000, 3000, 2); got != 1000 {
		t.Errorf("got %v, want 1000", got)
	}
	if got := perSec(5000, 10, 1); got != 0 {
		t.Errorf("reset read as %v, want 0", got)
	}
}

func TestCheckOptions(t *testing.T) {
	bad := []Options{
		{Interface: "auto", Smoothing: 1},
		{Interface: "auto", Smoothing: -0.1},
		{Interface: ""},
		{Interface: "wl[", Smoothing: 0},
	}
	for _, o := range bad {
		if checkOptions(&o) == nil {
			t.Errorf("%+v passed", o)
		}
	}
	for _, i := range []string{"auto", "all", "wlan0", "wl*"} {
		if err := checkOptions(&Options{Interface: i, Smoothing: 0.5}); err != nil {
			t.Errorf("%s: %v", i, err)
		}
	}
}
