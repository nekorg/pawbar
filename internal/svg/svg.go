// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package svg rasterizes icons through resvg (native/resvg).
package svg

// libpawbar_resvg.a comes in through CGO_LDFLAGS (see the Makefile and flake):
// rust's prebuilt compiler_builtins carries .llvmbc sections, and go refuses
// archives with those when they're named in a #cgo line.

/*
#cgo LDFLAGS: -lm
#include <stddef.h>
#include <stdint.h>
uint8_t *pawbar_svg_render(const uint8_t *data, size_t len, const uint8_t *css, size_t css_len, uint32_t w, uint32_t h);
void pawbar_svg_free(uint8_t *p, size_t len);
*/
import "C"

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"strings"
	"unsafe"
)

// Decode renders an svg stretched to w*h.
func Decode(r io.Reader, w, h int) (image.Image, error) {
	buf, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return render(buf, "", w, h)
}

// DecodeWithColor renders a symbolic icon tinted with c.
func DecodeWithColor(r io.Reader, w, h int, c color.Color) (image.Image, error) {
	buf, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	cr, cg, cb, _ := c.RGBA()
	hex := fmt.Sprintf("#%02x%02x%02x", uint8(cr>>8), uint8(cg>>8), uint8(cb>>8))
	// symbolic icons hardcode black, either inline or through currentColor
	buf = []byte(strings.NewReplacer(
		"fill:#000000", "fill:"+hex,
		`fill="#000000`, `fill="`+hex,
	).Replace(string(buf)))
	css := "path { fill: " + hex + " !important; } svg { color: " + hex + "; }"
	return render(buf, css, w, h)
}

func render(data []byte, css string, w, h int) (image.Image, error) {
	if len(data) == 0 || w <= 0 || h <= 0 {
		return nil, errors.New("svg: empty input")
	}
	var cp *C.uint8_t
	if css != "" {
		cp = (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(css)))
	}
	p := C.pawbar_svg_render((*C.uint8_t)(unsafe.Pointer(&data[0])), C.size_t(len(data)),
		cp, C.size_t(len(css)), C.uint32_t(w), C.uint32_t(h))
	if p == nil {
		return nil, errors.New("svg: render failed")
	}
	n := w * h * 4
	defer C.pawbar_svg_free(p, C.size_t(n))
	// resvg's output is premultiplied rgba, which is what image.RGBA holds
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	copy(img.Pix, unsafe.Slice((*byte)(unsafe.Pointer(p)), n))
	return img, nil
}
