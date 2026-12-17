// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

#include <dlfcn.h>
#include <stddef.h>

#include "native.h"

// every symbol we use, as (return, name, params). anything missing fails the
// load: we only list calls that have been in each library for years.
#define HB_SYMS(X) \
	X(hb_blob_t *, hb_blob_create_from_file, (const char *)) \
	X(unsigned int, hb_blob_get_length, (hb_blob_t *)) \
	X(void, hb_blob_destroy, (hb_blob_t *)) \
	X(hb_face_t *, hb_face_create, (hb_blob_t *, unsigned int)) \
	X(unsigned int, hb_face_get_upem, (hb_face_t *)) \
	X(void, hb_face_destroy, (hb_face_t *)) \
	X(hb_font_t *, hb_font_create, (hb_face_t *)) \
	X(void, hb_font_destroy, (hb_font_t *)) \
	X(void, hb_font_set_scale, (hb_font_t *, int, int)) \
	X(int, hb_font_get_nominal_glyph, (hb_font_t *, uint32_t, uint32_t *)) \
	X(int, hb_font_get_h_extents, (hb_font_t *, fl_hb_font_extents *)) \
	X(int, hb_font_get_glyph_extents, (hb_font_t *, uint32_t, fl_hb_glyph_extents *)) \
	X(hb_buffer_t *, hb_buffer_create, (void)) \
	X(void, hb_buffer_destroy, (hb_buffer_t *)) \
	X(void, hb_buffer_add_utf32, (hb_buffer_t *, const uint32_t *, int, unsigned int, int)) \
	X(void, hb_buffer_set_flags, (hb_buffer_t *, unsigned)) \
	X(void, hb_buffer_set_direction, (hb_buffer_t *, int)) \
	X(void, hb_buffer_set_script, (hb_buffer_t *, uint32_t)) \
	X(void, hb_buffer_guess_segment_properties, (hb_buffer_t *)) \
	X(void, hb_shape, (hb_font_t *, hb_buffer_t *, const void *, unsigned int)) \
	X(fl_hb_glyph_info *, hb_buffer_get_glyph_infos, (hb_buffer_t *, unsigned int *)) \
	X(fl_hb_glyph_position *, hb_buffer_get_glyph_positions, (hb_buffer_t *, unsigned int *)) \
	X(hb_unicode_funcs_t *, hb_unicode_funcs_get_default, (void)) \
	X(uint32_t, hb_unicode_script, (hb_unicode_funcs_t *, uint32_t)) \
	X(int, hb_script_get_horizontal_direction, (uint32_t)) \
	X(const char *, hb_version_string, (void))

#define FT_SYMS(X) \
	X(int, FT_Init_FreeType, (FT_Library *)) \
	X(int, FT_New_Face, (FT_Library, const char *, long, FT_Face *)) \
	X(int, FT_Done_Face, (FT_Face)) \
	X(int, FT_New_Size, (FT_Face, FT_Size *)) \
	X(int, FT_Activate_Size, (FT_Size)) \
	X(int, FT_Set_Char_Size, (FT_Face, long, long, unsigned int, unsigned int)) \
	X(void, FT_Set_Transform, (FT_Face, void *, long *)) \
	X(int, FT_Load_Glyph, (FT_Face, unsigned int, int32_t))

#define FC_SYMS(X) \
	X(FcConfig *, FcInitLoadConfigAndFonts, (void)) \
	X(FcPattern *, FcPatternCreate, (void)) \
	X(void, FcPatternDestroy, (FcPattern *)) \
	X(int, FcPatternAddString, (FcPattern *, const char *, const unsigned char *)) \
	X(int, FcPatternAddInteger, (FcPattern *, const char *, int)) \
	X(int, FcPatternAddCharSet, (FcPattern *, const char *, const FcCharSet *)) \
	X(int, FcPatternGetString, (const FcPattern *, const char *, int, unsigned char **)) \
	X(int, FcPatternGetInteger, (const FcPattern *, const char *, int, int *)) \
	X(int, FcPatternGetCharSet, (const FcPattern *, const char *, int, FcCharSet **)) \
	X(int, FcPatternGetBool, (const FcPattern *, const char *, int, int *)) \
	X(int, FcConfigSubstitute, (FcConfig *, FcPattern *, int)) \
	X(void, FcDefaultSubstitute, (FcPattern *)) \
	X(FcPattern *, FcFontMatch, (FcConfig *, FcPattern *, int *)) \
	X(FcCharSet *, FcCharSetCreate, (void)) \
	X(void, FcCharSetDestroy, (FcCharSet *)) \
	X(int, FcCharSetAddChar, (FcCharSet *, uint32_t)) \
	X(int, FcCharSetHasChar, (const FcCharSet *, uint32_t)) \
	X(int, FcWeightFromOpenType, (int))

#define DECLARE(ret, name, params) static ret(*p_##name) params;
HB_SYMS(DECLARE)
FT_SYMS(DECLARE)
FC_SYMS(DECLARE)

#define RESOLVE(ret, name, params) \
	if (!(p_##name = (ret(*) params)dlsym(h, #name))) return "missing symbol " #name;

static const char *resolve_hb(void *h) { HB_SYMS(RESOLVE) return NULL; }
static const char *resolve_ft(void *h) { FT_SYMS(RESOLVE) return NULL; }
static const char *resolve_fc(void *h) { FC_SYMS(RESOLVE) return NULL; }

static FT_Library ft_lib;
static FcConfig *fc_cfg;
static hb_unicode_funcs_t *hb_ufuncs;

const char *fl_load(const char *hb_path, int *which) {
	const char *err;

	// freetype first: a harfbuzz loaded by path finds its libfreetype.so.6
	// already mapped instead of searching for one
	*which = 1;
	void *ft = dlopen("libfreetype.so.6", RTLD_NOW | RTLD_LOCAL);
	if (!ft) return "libfreetype.so.6 not found";
	if ((err = resolve_ft(ft))) return err;
	if (p_FT_Init_FreeType(&ft_lib)) return "FT_Init_FreeType failed";

	*which = 2;
	void *fc = dlopen("libfontconfig.so.1", RTLD_NOW | RTLD_LOCAL);
	if (!fc) return "libfontconfig.so.1 not found";
	if ((err = resolve_fc(fc))) return err;
	if (!(fc_cfg = p_FcInitLoadConfigAndFonts())) return "FcInitLoadConfigAndFonts failed";

	*which = 0;
	void *hb = dlopen("libharfbuzz.so.0", RTLD_NOW | RTLD_LOCAL);
	if (!hb && hb_path) hb = dlopen(hb_path, RTLD_NOW | RTLD_LOCAL);
	if (!hb) return "libharfbuzz.so.0 not found";
	if ((err = resolve_hb(hb))) return err;
	hb_ufuncs = p_hb_unicode_funcs_get_default();
	return NULL;
}

const char *fl_hb_version(void) { return p_hb_version_string(); }

hb_blob_t *fl_hb_blob_create_from_file(const char *path) { return p_hb_blob_create_from_file(path); }
unsigned int fl_hb_blob_get_length(hb_blob_t *blob) { return p_hb_blob_get_length(blob); }
void fl_hb_blob_destroy(hb_blob_t *blob) { p_hb_blob_destroy(blob); }
hb_face_t *fl_hb_face_create(hb_blob_t *blob, unsigned int index) { return p_hb_face_create(blob, index); }
unsigned int fl_hb_face_get_upem(hb_face_t *face) { return p_hb_face_get_upem(face); }
void fl_hb_face_destroy(hb_face_t *face) { p_hb_face_destroy(face); }
// scaled to upem, so every position comes back in font units
hb_font_t *fl_hb_font_create(hb_face_t *face) {
	hb_font_t *font = p_hb_font_create(face);
	int upem = (int)p_hb_face_get_upem(face);
	p_hb_font_set_scale(font, upem, upem);
	return font;
}
void fl_hb_font_destroy(hb_font_t *font) { p_hb_font_destroy(font); }

int fl_hb_font_get_nominal_glyph(hb_font_t *font, uint32_t u, uint32_t *glyph) {
	return p_hb_font_get_nominal_glyph(font, u, glyph);
}

int fl_hb_font_get_h_extents(hb_font_t *font, fl_hb_font_extents *ext) {
	return p_hb_font_get_h_extents(font, ext);
}

int fl_hb_font_get_glyph_extents(hb_font_t *font, uint32_t glyph, fl_hb_glyph_extents *ext) {
	return p_hb_font_get_glyph_extents(font, glyph, ext);
}

uint32_t fl_hb_script(uint32_t cp) { return p_hb_unicode_script(hb_ufuncs, cp); }

// HB_DIRECTION_RTL
int fl_hb_script_rtl(uint32_t script) { return p_hb_script_get_horizontal_direction(script) == 5; }

int fl_shape(hb_font_t *font, const uint32_t *text, int text_len, int start, int n,
	int rtl, int track_concat, uint32_t script, fl_glyph *out, int cap) {
	hb_buffer_t *buf = p_hb_buffer_create();
	// hb_buffer_flag_produce_unsafe_to_concat
	if (track_concat) p_hb_buffer_set_flags(buf, 0x40);
	p_hb_buffer_add_utf32(buf, text, text_len, (unsigned int)start, n);
	// HB_DIRECTION_LTR / HB_DIRECTION_RTL
	p_hb_buffer_set_direction(buf, rtl ? 5 : 4);
	if (script) p_hb_buffer_set_script(buf, script);
	p_hb_buffer_guess_segment_properties(buf);
	p_hb_shape(font, buf, NULL, 0);

	unsigned int count = 0;
	fl_hb_glyph_info *info = p_hb_buffer_get_glyph_infos(buf, &count);
	fl_hb_glyph_position *pos = p_hb_buffer_get_glyph_positions(buf, &count);
	if ((int)count <= cap) {
		for (unsigned int i = 0; i < count; i++) {
			// unsafe to break or concatenate
			out[i].flags = track_concat ? info[i].mask & 3 : 0;
			out[i].gid = info[i].codepoint;
			out[i].cluster = info[i].cluster;
			out[i].x_advance = pos[i].x_advance;
			out[i].x_offset = pos[i].x_offset;
			out[i].y_offset = pos[i].y_offset;
		}
	}
	p_hb_buffer_destroy(buf);
	return (int)count;
}

FT_Face fl_ft_new_face(const char *path, long index, int *err) {
	FT_Face face = NULL;
	*err = p_FT_New_Face(ft_lib, path, index, &face);
	return *err ? NULL : face;
}

void fl_ft_done_face(FT_Face face) { p_FT_Done_Face(face); }

FT_Size fl_ft_new_size(FT_Face face, long em26, int *err) {
	FT_Size size = NULL;
	if ((*err = p_FT_New_Size(face, &size))) return NULL;
	if ((*err = p_FT_Activate_Size(size))) return NULL;
	// 72 dpi makes points pixels
	if ((*err = p_FT_Set_Char_Size(face, 0, em26, 72, 72))) return NULL;
	return size;
}

// FT_LOAD_RENDER
#define LOAD_RENDER (1L << 2)

int fl_ft_render(FT_Face face, FT_Size size, uint32_t gid, long dx26, long dy26, int load_flags,
	fl_ft_bitmap *bitmap, int *left, int *top) {
	int err;
	if ((err = p_FT_Activate_Size(size))) return err;
	long delta[2] = {dx26, dy26};
	p_FT_Set_Transform(face, NULL, delta);
	err = p_FT_Load_Glyph(face, gid, load_flags | LOAD_RENDER);
	p_FT_Set_Transform(face, NULL, NULL);
	if (err) return err;
	*bitmap = face->glyph->bitmap;
	*left = face->glyph->bitmap_left;
	*top = face->glyph->bitmap_top;
	return 0;
}

// FcMatchPattern, FC_SLANT_ITALIC, FC_SLANT_ROMAN
FcPattern *fl_fc_match(const char *family, int ot_weight, int italic, int has_char, uint32_t ch) {
	FcPattern *pat = p_FcPatternCreate();
	if (family) p_FcPatternAddString(pat, "family", (const unsigned char *)family);
	if (ot_weight > 0) p_FcPatternAddInteger(pat, "weight", p_FcWeightFromOpenType(ot_weight));
	p_FcPatternAddInteger(pat, "slant", italic ? 100 : 0);
	FcCharSet *cs = NULL;
	if (has_char) {
		cs = p_FcCharSetCreate();
		p_FcCharSetAddChar(cs, ch);
		p_FcPatternAddCharSet(pat, "charset", cs);
	}
	p_FcConfigSubstitute(fc_cfg, pat, 0);
	p_FcDefaultSubstitute(pat);
	int result = 0;
	FcPattern *match = p_FcFontMatch(fc_cfg, pat, &result);
	p_FcPatternDestroy(pat);
	if (cs) p_FcCharSetDestroy(cs);
	return match;
}

const char *fl_fc_string(FcPattern *p, const char *object, int n) {
	unsigned char *s = NULL;
	if (p_FcPatternGetString(p, object, n, &s) != 0) return NULL;
	return (const char *)s;
}

int fl_fc_int(FcPattern *p, const char *object, int n, int fallback) {
	int v = 0;
	return p_FcPatternGetInteger(p, object, n, &v) == 0 ? v : fallback;
}

int fl_fc_bool(FcPattern *p, const char *object, int n, int fallback) {
	int v = 0;
	return p_FcPatternGetBool(p, object, n, &v) == 0 ? v : fallback;
}

int fl_fc_has_char(FcPattern *p, uint32_t ch) {
	FcCharSet *cs = NULL;
	if (p_FcPatternGetCharSet(p, "charset", 0, &cs) != 0 || !cs) return 0;
	return p_FcCharSetHasChar(cs, ch);
}

void fl_fc_destroy(FcPattern *p) { p_FcPatternDestroy(p); }
