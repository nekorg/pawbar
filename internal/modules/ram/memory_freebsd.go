// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package ram

import "github.com/shirou/gopsutil/v3/mem"

func readMemory() (memStat, error) {
	v, err := mem.VirtualMemory()
	if err != nil {
		return memStat{}, err
	}
	return memStat{Total: v.Total, Available: v.Available, Used: v.Total - v.Available}, nil
}
