// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package ram

import (
	"bufio"
	"errors"
	"os"
	"strconv"
	"strings"
)

func readMemory() (memStat, error) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return memStat{}, err
	}
	defer func() { _ = f.Close() }()

	var total, avail uint64
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		read := func(prefix string) (uint64, bool) {
			if !strings.HasPrefix(line, prefix) {
				return 0, false
			}
			fields := strings.Fields(line)
			if len(fields) < 2 {
				return 0, false
			}
			v, err := strconv.ParseUint(fields[1], 10, 64)
			if err != nil {
				return 0, false
			}
			return v * 1024, true
		}
		if v, ok := read("MemTotal:"); ok {
			total = v
		}
		if v, ok := read("MemAvailable:"); ok {
			avail = v
		}
		if total != 0 && avail != 0 {
			break
		}
	}
	if err := scanner.Err(); err != nil {
		return memStat{}, err
	}
	if total == 0 {
		return memStat{}, errors.New("MemTotal not found in /proc/meminfo")
	}
	return memStat{Total: total, Available: avail, Used: total - avail}, nil
}
