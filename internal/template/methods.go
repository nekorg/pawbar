// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package template

import (
	"reflect"
	"time"
)

// this is go 1.27.4's text/template with one change: evalField resolves methods
// here instead of MethodByName. a MethodByName with a runtime name makes the
// linker keep every exported method in the binary (~2 MB). only time.Time
// reaches templates, so only its methods are listed; add new ones here.
func lookupMethod(v reflect.Value, name string) reflect.Value {
	if !v.IsValid() || !v.CanInterface() {
		return reflect.Value{}
	}
	var t time.Time
	switch x := v.Interface().(type) {
	case time.Time:
		t = x
	case *time.Time:
		if x == nil {
			return reflect.Value{}
		}
		t = *x
	default:
		return reflect.Value{}
	}
	var f any
	switch name {
	case "Format":
		f = t.Format
	case "Year":
		f = t.Year
	case "Month":
		f = t.Month
	case "Day":
		f = t.Day
	case "YearDay":
		f = t.YearDay
	case "Weekday":
		f = t.Weekday
	case "Hour":
		f = t.Hour
	case "Minute":
		f = t.Minute
	case "Second":
		f = t.Second
	case "Unix":
		f = t.Unix
	case "Add":
		f = t.Add
	case "AddDate":
		f = t.AddDate
	case "Sub":
		f = t.Sub
	case "UTC":
		f = t.UTC
	case "Local":
		f = t.Local
	case "In":
		f = t.In
	case "Truncate":
		f = t.Truncate
	case "Round":
		f = t.Round
	default:
		return reflect.Value{}
	}
	return reflect.ValueOf(f)
}
