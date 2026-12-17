// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// the three libraries are loaded at runtime, so nothing here comes from their
// headers. the opaque handles are just pointers; the few structs we read are
// copied from the public headers, whose layouts are part of each library's
// stable abi (harfbuzz .so.0, freetype .so.6, fontconfig .so.1).
//
// the freetype layouts are from freetype.h and ftimage.h, (c) the freetype
// project, used under the freetype license.

#ifndef PAWBAR_FONTLIB_H
#define PAWBAR_FONTLIB_H

#include <stdint.h>

typedef struct fl_opaque hb_blob_t;
typedef struct fl_opaque hb_face_t;
typedef struct fl_opaque hb_font_t;
typedef struct fl_opaque hb_buffer_t;
typedef struct fl_opaque hb_unicode_funcs_t;

typedef struct {
	int32_t ascender, descender, line_gap;
	int32_t reserved[9];
} fl_hb_font_extents;

typedef struct {
	int32_t x_bearing, y_bearing, width, height;
} fl_hb_glyph_extents;

typedef struct {
	uint32_t codepoint, mask, cluster, var1, var2;
} fl_hb_glyph_info;

typedef struct {
	int32_t x_advance, y_advance, x_offset, y_offset;
	uint32_t var;
} fl_hb_glyph_position;

// freetype, prefixes only: we never allocate these, just read them
typedef struct {
	unsigned int rows, width;
	int pitch;
	unsigned char *buffer;
	unsigned short num_grays;
	unsigned char pixel_mode, palette_mode;
	void *palette;
} fl_ft_bitmap;

typedef struct {
	void *library, *face, *next;
	unsigned int glyph_index;
	struct { void *data, *finalizer; } generic;
	long metrics[8];
	long linear_hori_advance, linear_vert_advance;
	struct { long x, y; } advance;
	unsigned int format;
	fl_ft_bitmap bitmap;
	int bitmap_left, bitmap_top;
} fl_ft_glyph_slot;

typedef struct {
	long num_faces, face_index, face_flags, style_flags, num_glyphs;
	char *family_name, *style_name;
	int num_fixed_sizes;
	void *available_sizes;
	int num_charmaps;
	void *charmaps;
	struct { void *data, *finalizer; } generic;
	struct { long x_min, y_min, x_max, y_max; } bbox;
	unsigned short units_per_em;
	short ascender, descender, height;
	short max_advance_width, max_advance_height;
	short underline_position, underline_thickness;
	fl_ft_glyph_slot *glyph;
} fl_ft_face_rec;

typedef fl_ft_face_rec *FT_Face;
typedef void *FT_Library;
typedef void *FT_Size;

typedef struct fl_opaque FcConfig;
typedef struct fl_opaque FcPattern;
typedef struct fl_opaque FcCharSet;

// load opens every library. hb_path is the harfbuzz to try after the system
// one, or null. returns null on success, else a static description of what
// failed; *which says which library (0 harfbuzz, 1 freetype, 2 fontconfig).
const char *fl_load(const char *hb_path, int *which);
const char *fl_hb_version(void);

// harfbuzz
hb_blob_t *fl_hb_blob_create_from_file(const char *path);
unsigned int fl_hb_blob_get_length(hb_blob_t *blob);
void fl_hb_blob_destroy(hb_blob_t *blob);
hb_face_t *fl_hb_face_create(hb_blob_t *blob, unsigned int index);
unsigned int fl_hb_face_get_upem(hb_face_t *face);
void fl_hb_face_destroy(hb_face_t *face);
hb_font_t *fl_hb_font_create(hb_face_t *face);
void fl_hb_font_destroy(hb_font_t *font);
int fl_hb_font_get_nominal_glyph(hb_font_t *font, uint32_t u, uint32_t *glyph);
int fl_hb_font_get_h_extents(hb_font_t *font, fl_hb_font_extents *ext);
int fl_hb_font_get_glyph_extents(hb_font_t *font, uint32_t glyph, fl_hb_glyph_extents *ext);
uint32_t fl_hb_script(uint32_t cp);
int fl_hb_script_rtl(uint32_t script);

// one shaped glyph, positions in font units
typedef struct {
	uint32_t gid, cluster, flags;
	int32_t x_advance, x_offset, y_offset;
} fl_glyph;

// fl_shape shapes text[start:start+n] with the whole of text as context.
// rtl and script say how; script 0 lets harfbuzz guess. clusters come back as
// indices into text. returns the glyph count, which may exceed cap: call
// again with room for that many.
int fl_shape(hb_font_t *font, const uint32_t *text, int text_len, int start, int n,
	int rtl, int track_concat, uint32_t script, fl_glyph *out, int cap);

// freetype
FT_Face fl_ft_new_face(const char *path, long index, int *err);
void fl_ft_done_face(FT_Face face);
FT_Size fl_ft_new_size(FT_Face face, long em26, int *err);

// fl_ft_render loads and renders gid at size, with the pen at a 26.6
// subpixel offset. the bitmap points into the face's slot and is only good
// until the next freetype call on that face.
int fl_ft_render(FT_Face face, FT_Size size, uint32_t gid, long dx26, long dy26, int load_flags,
	fl_ft_bitmap *bitmap, int *left, int *top);

// fontconfig
FcPattern *fl_fc_match(const char *family, int ot_weight, int italic, int has_char, uint32_t ch);
const char *fl_fc_string(FcPattern *p, const char *object, int n);
int fl_fc_int(FcPattern *p, const char *object, int n, int fallback);
int fl_fc_bool(FcPattern *p, const char *object, int n, int fallback);
int fl_fc_has_char(FcPattern *p, uint32_t ch);
void fl_fc_destroy(FcPattern *p);

#endif
