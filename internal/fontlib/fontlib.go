// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package fontlib reaches harfbuzz, freetype and fontconfig through dlopen.
//
// pawbar only runs where kitty does, so it takes kitty's libraries as given:
// fontconfig, and with it freetype, always come from the system. harfbuzz is
// on the system for a distro kitty, and bundled beside the official build's
// binary otherwise, so both are tried. Nothing here is linked at build time,
// which keeps the binary free of their headers and their dependencies.
//
// Faces are shared by every surface in the process: a font file is parsed
// once however many panels draw with it.
package fontlib

/*
#cgo LDFLAGS: -ldl
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unsafe"
)

var (
	loadOnce  sync.Once
	canConcat bool
	loadErr   error
	loaded    bool

	// freetype faces are not safe to share between threads, and fontconfig
	// is cheaper to serialise than to reason about
	ftMu sync.Mutex
	fcMu sync.Mutex

	// hinting is fontconfig's answer for the default face, applied to every
	// glyph we render, the way kitty reads it.
	hinting int
)

// Load opens the three libraries. kitty is the command pawbar starts kitty
// with; a harfbuzz bundled beside it is used when the system has none. The
// first call does the work and every later one returns its result.
func Load(kitty string) error {
	loadOnce.Do(func() {
		bundled := bundledHarfbuzz(kitty)
		var cpath *C.char
		if bundled != "" {
			cpath = C.CString(bundled)
			defer C.free(unsafe.Pointer(cpath))
		}
		var which C.int
		if msg := C.fl_load(cpath, &which); msg != nil {
			reason := C.GoString(msg)
			switch which {
			case 0:
				where := "nothing bundled beside " + kitty
				if bundled != "" {
					where = bundled
				}
				loadErr = fmt.Errorf("harfbuzz: %s (looked on the system and at %s); install harfbuzz", reason, where)
			case 1:
				loadErr = fmt.Errorf("freetype: %s; install freetype", reason)
			default:
				loadErr = fmt.Errorf("fontconfig: %s; install fontconfig", reason)
			}
			return
		}
		loaded = true
		major, _, _ := strings.Cut(Version(), ".")
		v, _ := strconv.Atoi(major)
		canConcat = v >= 4
		hinting = defaultHinting()
	})
	return loadErr
}

// Version is the loaded harfbuzz's version, for logs.
func Version() string {
	if !loaded {
		return ""
	}
	return C.GoString(C.fl_hb_version())
}

// bundledHarfbuzz is where the official kitty build keeps its harfbuzz:
// lib/ next to bin/kitty.
func bundledHarfbuzz(kitty string) string {
	if kitty == "" {
		kitty = "kitty"
	}
	bin, err := exec.LookPath(kitty)
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(bin); err == nil {
		bin = real
	}
	p := filepath.Join(filepath.Dir(filepath.Dir(bin)), "lib", "libharfbuzz.so.0")
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

// freetype load flags
const (
	loadNoHinting   = 1 << 1
	loadTargetLight = 1 << 16
)

// defaultHinting maps fontconfig's hinting for the default face onto load
// flags: off, slight, and medium or full, which freetype treats the same.
func defaultHinting() int {
	fcMu.Lock()
	defer fcMu.Unlock()
	fam := C.CString("monospace")
	defer C.free(unsafe.Pointer(fam))
	m := C.fl_fc_match(fam, 0, 0, 0, 0)
	if m == nil {
		return loadTargetLight
	}
	defer C.fl_fc_destroy(m)
	if C.fl_fc_bool(m, cstr("hinting"), 0, 1) == 0 {
		return loadNoHinting
	}
	switch C.fl_fc_int(m, cstr("hintstyle"), 0, 1) {
	case 0:
		return loadNoHinting
	case 1:
		return loadTargetLight
	}
	return 0
}

// object names fontconfig is asked for, kept alive for the process
var cstrs sync.Map

func cstr(s string) *C.char {
	if v, ok := cstrs.Load(s); ok {
		return v.(*C.char)
	}
	v, _ := cstrs.LoadOrStore(s, C.CString(s))
	return v.(*C.char)
}

var errNotLoaded = errors.New("fontlib: not loaded")

// Face is one face of a font file, parsed once for the whole process.
type Face struct {
	Path  string
	Index int

	blob *C.hb_blob_t
	hb   *C.hb_face_t
	font *C.hb_font_t
	upem int

	// freetype is only opened for faces that get rasterised; guarded by ftMu
	ft    C.FT_Face
	ftErr error
	sizes map[int64]C.FT_Size
}

type faceKey struct {
	path  string
	index int
}

var (
	facesMu sync.Mutex
	faces   = map[faceKey]*Face{}
)

// Open returns the shared face at path, parsing it on first use.
func Open(path string, index int) (*Face, error) {
	if !loaded {
		return nil, errNotLoaded
	}
	k := faceKey{path, index}
	facesMu.Lock()
	defer facesMu.Unlock()
	if f, ok := faces[k]; ok {
		if f == nil {
			return nil, fmt.Errorf("fontlib: %s is not a usable font", path)
		}
		return f, nil
	}
	f, err := open(path, index)
	// a bad file stays bad; remember it so fallback does not reopen it
	faces[k] = f
	return f, err
}

func open(path string, index int) (*Face, error) {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	// harfbuzz maps the file, so the bytes live in the page cache and are
	// shared with kitty and everything else that has the font open
	blob := C.fl_hb_blob_create_from_file(cpath)
	if blob == nil || C.fl_hb_blob_get_length(blob) == 0 {
		if blob != nil {
			C.fl_hb_blob_destroy(blob)
		}
		return nil, fmt.Errorf("fontlib: cannot read %s", path)
	}
	hb := C.fl_hb_face_create(blob, C.uint(index))
	upem := int(C.fl_hb_face_get_upem(hb))
	if upem <= 0 {
		C.fl_hb_face_destroy(hb)
		C.fl_hb_blob_destroy(blob)
		return nil, fmt.Errorf("fontlib: %s is not a usable font", path)
	}
	return &Face{Path: path, Index: index, blob: blob, hb: hb, font: C.fl_hb_font_create(hb), upem: upem}, nil
}

// Upem is the face's units per em; everything else here is in those units.
func (f *Face) Upem() int { return f.upem }

// Glyph is the glyph the face's cmap gives r.
func (f *Face) Glyph(r rune) (uint32, bool) {
	var g C.uint32_t
	ok := C.fl_hb_font_get_nominal_glyph(f.font, C.uint32_t(r), &g) != 0
	return uint32(g), ok && g != 0
}

// HExtents are the face's ascender and descender, descender negative.
func (f *Face) HExtents() (asc, desc int, ok bool) {
	var e C.fl_hb_font_extents
	if C.fl_hb_font_get_h_extents(f.font, &e) == 0 {
		return 0, 0, false
	}
	return int(e.ascender), int(e.descender), true
}

// Extents is a glyph's ink box: x0, x1 left to right, y0, y1 bottom to top.
func (f *Face) Extents(gid uint32) (x0, y0, x1, y1 int, ok bool) {
	var e C.fl_hb_glyph_extents
	if C.fl_hb_font_get_glyph_extents(f.font, C.uint32_t(gid), &e) == 0 {
		return 0, 0, 0, 0, false
	}
	x0, x1 = int(e.x_bearing), int(e.x_bearing+e.width)
	// harfbuzz measures height downward from the bearing
	y1, y0 = int(e.y_bearing), int(e.y_bearing+e.height)
	return x0, y0, x1, y1, x1 > x0 && y1 > y0
}

// Glyph positions from [Face.Shape], in font units.
type Shaped struct {
	Unsafe  bool
	GID     uint32
	Cluster int
	XAdv    int
	XOff    int
	YOff    int
}

// Shape shapes text[start:start+n], with the rest of text as context so
// joining at the edges comes out right. Clusters index text. rtl runs come
// back in visual order, as harfbuzz gives them.
func (f *Face) Shape(text []rune, start, n int, rtl bool, script uint32) []Shaped {
	return f.ShapeFlags(text, start, n, rtl, script, false)
}

// harfbuzz added unsafe-to-concat markers in 4.0.
func SupportsConcat() bool { return canConcat }

func (f *Face) ShapeFlags(text []rune, start, n int, rtl bool, script uint32, trackConcat bool) []Shaped {
	if n <= 0 {
		return nil
	}
	in := make([]C.uint32_t, len(text))
	for i, r := range text {
		in[i] = C.uint32_t(r)
	}
	out := make([]C.fl_glyph, n+n/2+4)
	for {
		cnt := int(C.fl_shape(f.font, &in[0], C.int(len(in)), C.int(start), C.int(n),
			cbool(rtl), cbool(trackConcat && canConcat), C.uint32_t(script), &out[0], C.int(len(out))))
		if cnt > len(out) {
			out = make([]C.fl_glyph, cnt)
			continue
		}
		res := make([]Shaped, cnt)
		for i, g := range out[:cnt] {
			res[i] = Shaped{Unsafe: g.flags != 0, GID: uint32(g.gid), Cluster: int(g.cluster),
				XAdv: int(g.x_advance), XOff: int(g.x_offset), YOff: int(g.y_offset)}
		}
		return res
	}
}

func cbool(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

// Script is the unicode script of r as a harfbuzz tag.
func Script(r rune) uint32 { return uint32(C.fl_hb_script(C.uint32_t(r))) }

// ScriptRTL reports whether a script is written right to left.
func ScriptRTL(script uint32) bool { return C.fl_hb_script_rtl(C.uint32_t(script)) != 0 }

// harfbuzz tags for the scripts that take their neighbours' script
const (
	ScriptCommon    = 'Z'<<24 | 'y'<<16 | 'y'<<8 | 'y'
	ScriptInherited = 'Z'<<24 | 'i'<<16 | 'n'<<8 | 'h'
	ScriptUnknown   = 'Z'<<24 | 'z'<<16 | 'z'<<8 | 'z'
)

// Render rasterises gid at an em of emPx pixels, with the pen dx, dy pixels
// into its pixel (y down). The mask's origin is the glyph's top left; left
// and top place it against the pen's whole pixel, y up as freetype has it.
func (f *Face) Render(gid uint32, emPx, dx, dy float64) (m *image.Alpha, left, top int, ok bool) {
	ftMu.Lock()
	defer ftMu.Unlock()
	size, err := f.sizeLocked(emPx)
	if err != nil {
		return nil, 0, 0, false
	}
	var bm C.fl_ft_bitmap
	var l, t C.int
	if C.fl_ft_render(f.ft, size, C.uint32_t(gid), C.long(dx*64), C.long(-dy*64), C.int(hinting), &bm, &l, &t) != 0 {
		return nil, 0, 0, false
	}
	return copyBitmap(&bm), int(l), int(t), true
}

func (f *Face) sizeLocked(emPx float64) (C.FT_Size, error) {
	if f.ft == nil && f.ftErr == nil {
		cpath := C.CString(f.Path)
		defer C.free(unsafe.Pointer(cpath))
		var e C.int
		f.ft = C.fl_ft_new_face(cpath, C.long(f.Index), &e)
		switch {
		case f.ft == nil:
			f.ftErr = fmt.Errorf("fontlib: freetype cannot open %s: error %d", f.Path, int(e))
		case int(f.ft.units_per_em) != f.upem && f.ft.units_per_em != 0:
			// the struct mirror disagrees with harfbuzz: wrong layout, so
			// nothing read from it can be trusted
			f.ftErr = fmt.Errorf("fontlib: freetype and harfbuzz disagree on %s (upem %d vs %d)",
				f.Path, int(f.ft.units_per_em), f.upem)
		}
		f.sizes = map[int64]C.FT_Size{}
	}
	if f.ftErr != nil {
		return nil, f.ftErr
	}
	em26 := int64(emPx*64 + 0.5)
	if s, ok := f.sizes[em26]; ok {
		return s, nil
	}
	var e C.int
	s := C.fl_ft_new_size(f.ft, C.long(em26), &e)
	if s == nil {
		return nil, fmt.Errorf("fontlib: freetype cannot size %s: error %d", f.Path, int(e))
	}
	f.sizes[em26] = s
	return s, nil
}

// freetype pixel modes we can read
const (
	pixelMono = 1
	pixelGray = 2
)

func copyBitmap(bm *C.fl_ft_bitmap) *image.Alpha {
	w, h, pitch := int(bm.width), int(bm.rows), int(bm.pitch)
	m := image.NewAlpha(image.Rect(0, 0, w, h))
	if w == 0 || h == 0 || bm.buffer == nil {
		return m
	}
	abs := pitch
	if abs < 0 {
		abs = -abs
	}
	src := unsafe.Slice((*byte)(unsafe.Pointer(bm.buffer)), abs*h)
	for y := range h {
		row := src[y*abs:]
		dst := m.Pix[y*m.Stride : y*m.Stride+w]
		switch bm.pixel_mode {
		case pixelGray:
			copy(dst, row[:w])
		case pixelMono:
			for x := range w {
				if row[x>>3]&(0x80>>(x&7)) != 0 {
					dst[x] = 0xff
				}
			}
		}
	}
	return m
}

// Match is a font file fontconfig picked.
type Match struct {
	Path  string
	Index int
}

// generic names fontconfig resolves to whatever the user configured, so any
// answer for them is the right one
var generic = map[string]bool{
	"monospace": true, "sans-serif": true, "sans": true, "serif": true,
	"emoji": true, "system-ui": true, "cursive": true, "fantasy": true, "math": true,
}

// MatchFamily asks fontconfig for family at a weight (opentype scale, 0 for
// regular) and slant. It fails when fontconfig only had a substitute to
// offer, so a caller walking a family list moves on to the next name.
func MatchFamily(family string, weight int, italic bool) (Match, bool) {
	return match(family, weight, italic, false, 0)
}

// MatchRune asks fontconfig for a face covering r, preferring family when
// it is not empty. It is how kitty finds fallback faces.
func MatchRune(family string, weight int, italic bool, r rune) (Match, bool) {
	return match(family, weight, italic, true, r)
}

func match(family string, weight int, italic, byRune bool, r rune) (Match, bool) {
	if !loaded {
		return Match{}, false
	}
	fcMu.Lock()
	defer fcMu.Unlock()
	var cfam *C.char
	if family != "" {
		cfam = C.CString(family)
		defer C.free(unsafe.Pointer(cfam))
	}
	m := C.fl_fc_match(cfam, C.int(weight), cbool(italic), cbool(byRune), C.uint32_t(r))
	if m == nil {
		return Match{}, false
	}
	defer C.fl_fc_destroy(m)
	if byRune {
		if C.fl_fc_has_char(m, C.uint32_t(r)) == 0 {
			return Match{}, false
		}
	} else if family != "" && !generic[strings.ToLower(family)] && !hasFamily(m, family) {
		return Match{}, false
	}
	file := C.fl_fc_string(m, cstr("file"), 0)
	if file == nil {
		return Match{}, false
	}
	return Match{Path: C.GoString(file), Index: int(C.fl_fc_int(m, cstr("index"), 0, 0))}, true
}

func hasFamily(m *C.FcPattern, family string) bool {
	for i := 0; ; i++ {
		s := C.fl_fc_string(m, cstr("family"), C.int(i))
		if s == nil {
			return false
		}
		if strings.EqualFold(C.GoString(s), family) {
			return true
		}
	}
}
