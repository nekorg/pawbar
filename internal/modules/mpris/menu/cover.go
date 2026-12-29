// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd
package menu

import (
	"context"
	"image"
	"strings"
	"sync"
	"time"

	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/modules/mpris/player"
	"go.rockorager.dev/vaxis"
)

// stale is how long a new track may go on under the old one's cover
const stale = time.Second

type coverKey struct {
	url  string
	side int
}

// loaded is what came of reading a cover, img is nil if nothing did.
type loaded struct {
	player string
	key    coverKey
	img    image.Image
}

type cover struct {
	key     coverKey // the last one asked for
	loading bool
	since   time.Time
	img     *vaxis.KittyImage // the one before it until that is here
}

// covers has the picture of every player, not just the one on show, so
// switching never waits for a disk.
type covers struct {
	all   map[string]*cover // by player.Player.ID
	ready chan loaded
	web   bool // may ask the internet
	ctx   context.Context
	quit  context.CancelFunc
}

func newCovers(web bool) covers {
	c := covers{all: map[string]*cover{}, ready: make(chan loaded), web: web}
	c.ctx, c.quit = context.WithCancel(context.Background())
	return c
}

// fetched keeps the last few covers off the web, so opening the menu again
// doesn't download them again. Files are quick, and get reused for other
// covers.
var fetched struct {
	sync.Mutex
	list []loaded // oldest first
}

const maxFetched = 8

func remembered(key coverKey) image.Image {
	fetched.Lock()
	defer fetched.Unlock()
	for _, l := range fetched.list {
		if l.key == key {
			return l.img
		}
	}
	return nil
}

func remember(l loaded) {
	fetched.Lock()
	defer fetched.Unlock()
	if fetched.list = append(fetched.list, l); len(fetched.list) > maxFetched {
		fetched.list = append([]loaded(nil), fetched.list[1:]...)
	}
}

// cell is the size of one in px, 0 if the terminal didn't say.
func cell(vx *vaxis.Vaxis) (int, int) {
	sz := vx.Size()
	if sz.Cols <= 0 || sz.Rows <= 0 {
		return 0, 0
	}
	return sz.XPixel / sz.Cols, sz.YPixel / sz.Rows
}

// sync starts loading what's new and forgets players that left.
func (c *covers) sync(vx *vaxis.Vaxis, players []player.Player) {
	cw, ch := cell(vx)
	if cw <= 0 || ch <= 0 {
		return
	}
	here := make(map[string]bool, len(players))
	for _, p := range players {
		here[p.ID] = true
		cv := c.all[p.ID]
		if cv == nil {
			cv = &cover{}
			c.all[p.ID] = cv
		}
		key := coverKey{p.ArtURL, artRows * ch}
		if key == cv.key {
			continue
		}
		cv.key, cv.since = key, time.Now()
		cv.loading = strings.HasPrefix(key.url, "file://") || isData(key.url) || c.web && isWeb(key.url)
		if img := remembered(key); img != nil && cv.loading {
			c.take(vx, loaded{p.ID, key, img})
		} else if cv.loading {
			go c.load(p.ID, key)
		} else {
			cv.drop()
		}
	}
	for id, cv := range c.all {
		if !here[id] {
			cv.drop()
			delete(c.all, id)
		}
	}
}

func (c *covers) load(player string, key coverKey) {
	l := loaded{player: player, key: key}
	img, err := loadArt(c.ctx, key.url, key.side)
	if err != nil {
		logging.Log.Debug().Msgf("player menu: cover: %v", err)
	} else {
		l.img = img
		if isWeb(key.url) {
			remember(l)
		}
	}
	select {
	case c.ready <- l:
	case <-c.ctx.Done():
	}
}

func (c *covers) take(vx *vaxis.Vaxis, l loaded) {
	cv := c.all[l.player]
	if cv == nil || cv.key != l.key {
		return
	}
	cv.loading = false
	cv.drop()
	if l.img != nil {
		cv.img = vx.NewKittyPixels(l.img)
	}
}

// draw places a player's cover and returns how many cells it takes, 0
// without one. One still on its way has its place kept.
func (c *covers) draw(vx *vaxis.Vaxis, win vaxis.Window, player string) int {
	cv := c.all[player]
	if cv == nil || (cv.img == nil && !cv.loading) {
		return 0
	}
	if cv.img != nil && !(cv.loading && time.Since(cv.since) > stale) {
		win.New(margin, artRow, -1, artRows).Place(cv.img, vaxis.Placement{})
	}
	cw, _ := cell(vx)
	return (cv.key.side + max(cw, 1) - 1) / max(cw, 1)
}

func (c *covers) close() {
	c.quit()
	for _, cv := range c.all {
		cv.drop()
	}
}

func (c *cover) drop() {
	c.img.Destroy()
	c.img = nil
}
