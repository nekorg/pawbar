// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd
package player

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/nekorg/pawbar/internal/logging"
)

// pinKey is what a pin remembers. bus names won't do: kdeconnect makes up a
// new one every time the phone comes back, and browsers put their pid in it.
type pinKey struct {
	App      string `json:"app"` // first part of the bus name
	Identity string `json:"identity"`
}

// pinPath is next to the log, empty without a home to put it in.
func pinPath() string {
	log := logging.FilePath()
	if log == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(log), "mpris-pin.json")
}

func loadPin() pinKey {
	raw, err := os.ReadFile(pinPath())
	if errors.Is(err, fs.ErrNotExist) {
		return pinKey{}
	}
	var k pinKey
	if err == nil {
		err = json.Unmarshal(raw, &k)
	}
	if err != nil {
		logging.Log.Warn().Msgf("mpris: forgot the pinned player: %v", err)
		return pinKey{}
	}
	return k
}

// savePin replaces the file in one go, or removes it for no pin.
func savePin(k pinKey) error {
	path := pinPath()
	if path == "" {
		return errors.New("no state directory")
	}
	if k == (pinKey{}) {
		if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	raw, err := json.Marshal(k)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".mpris-pin-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(append(raw, '\n'))
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
