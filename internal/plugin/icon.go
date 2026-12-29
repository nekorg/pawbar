// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"math"
	"path/filepath"

	"github.com/nekorg/pawbar/internal/draw/icon"
	"github.com/nekorg/pawbar/internal/module"
)

const (
	// iconCells is how many cells an icon spans unless it says otherwise.
	iconCells    = 2
	maxIconCells = 64
	// before the bar knows how big a cell is
	iconSize = 24
)

// Icon is a picture a plugin named or sent.
type Icon struct {
	// one of these
	Name string
	Path string
	PNG  []byte

	Cells int
	// key stands for PNG
	key string
}

func (ic *Icon) String() string {
	switch {
	case ic.PNG != nil:
		return "png"
	case ic.Path != "":
		return ic.Path
	}
	return ic.Name
}

func (p *parser) icon(raw fields) *Icon {
	v, ok := raw["icon"]
	if !ok || v == nil {
		return nil
	}
	f, ok := v.(fields)
	if !ok {
		p.warn(`icon must be an object, {"name": ...}, {"path": ...} or {"png": ...}`)
		return nil
	}
	ic := &Icon{Name: p.text(f, "name"), Path: p.text(f, "path"), Cells: iconCells}
	if ic.Path != "" && !filepath.IsAbs(ic.Path) {
		ic.Path = filepath.Join(p.m.Dir, ic.Path)
	}
	if s := p.text(f, "png"); s != "" {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			p.warn("icon.png is not base64")
			return nil
		}
		if _, err := png.DecodeConfig(bytes.NewReader(b)); err != nil {
			p.warn("icon.png is not a png")
			return nil
		}
		sum := sha256.Sum256(b)
		ic.PNG, ic.key = b, "png:"+hex.EncodeToString(sum[:])
	}
	if ic.Name == "" && ic.Path == "" && ic.PNG == nil {
		p.warn("icon needs a name, a path or a png")
		return nil
	}
	if n, ok := f["cells"].(json.Number); ok {
		c, err := n.Int64()
		if err != nil || c < 1 || c > maxIconCells {
			p.warn("icon.cells must be 1 to %d", maxIconCells)
		} else {
			ic.Cells = int(c)
		}
	}
	return ic
}

// icons keeps decoded pictures from one render to the next.
type icons struct {
	have map[string]*icon.Image
	live map[string]bool
}

func (c *icons) begin() { c.live = map[string]bool{} }

// end forgets what this render did not draw.
func (c *icons) end() {
	for k := range c.have {
		if !c.live[k] {
			delete(c.have, k)
		}
	}
}

func (c *icons) get(key string, load func() (*icon.Image, error)) (*icon.Image, error) {
	img := c.have[key]
	if img == nil {
		var err error
		if img, err = load(); err != nil {
			return nil, err
		}
		if c.have == nil {
			c.have = map[string]*icon.Image{}
		}
		c.have[key] = img
	}
	c.live[key] = true
	return img, nil
}

// find returns the picture for ic at the size the bar draws it, nil when
// there is none.
func (c *icons) find(ctx *module.CtxCore, ic *Icon, item string) (image.Image, string) {
	if ic.PNG != nil {
		if img, err := c.get(ic.key, func() (*icon.Image, error) { return icon.PNG(ic.PNG) }); err == nil {
			return img, ic.key
		}
		return nil, ""
	}
	req := icon.Request{Size: ctx.IconBox(ic.Cells, item), Scale: max(1, ctx.Monitor().Scale)}
	if req.Size <= 0 {
		req.Size = iconSize
	}
	px := max(1, int(math.Round(float64(req.Size)*req.Scale)))
	path := ic.Path
	if path == "" {
		if path = req.Exact(ic.Name); path == "" {
			path = req.Exact(icon.Alternate(ic.Name))
		}
	}
	if key := icon.FileKey(path, px); key != "" {
		if img, err := c.get(key, func() (*icon.Image, error) { return icon.Load(path, px) }); err == nil {
			return img, key
		}
	}
	return nil, ""
}
