// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

use resvg::{tiny_skia, usvg};

/// fits the canvas into w*h and returns premultiplied rgba. returns null on
/// failure; free the result with pawbar_svg_free(p, w*h*4).
#[no_mangle]
pub unsafe extern "C" fn pawbar_svg_render(
    data: *const u8,
    len: usize,
    css: *const u8,
    css_len: usize,
    w: u32,
    h: u32,
) -> *mut u8 {
    if data.is_null() || len == 0 {
        return std::ptr::null_mut();
    }
    let svg = std::slice::from_raw_parts(data, len);
    let mut opt = usvg::Options::default();
    if !css.is_null() && css_len > 0 {
        let s = std::slice::from_raw_parts(css, css_len);
        opt.style_sheet = Some(String::from_utf8_lossy(s).into_owned());
    }
    let Ok(tree) = usvg::Tree::from_data(svg, &opt) else {
        return std::ptr::null_mut();
    };
    let Some(mut pm) = tiny_skia::Pixmap::new(w, h) else {
        return std::ptr::null_mut();
    };
    let sz = tree.size();
    let scale = (w as f32 / sz.width()).min(h as f32 / sz.height());
    let x = (w as f32 - sz.width() * scale) * 0.5;
    let y = (h as f32 - sz.height() * scale) * 0.5;
    let ts = tiny_skia::Transform::from_scale(scale, scale).post_translate(x, y);
    resvg::render(&tree, ts, &mut pm.as_mut());
    // boxed slice so capacity == len and free can rebuild it exactly
    Box::into_raw(pm.take().into_boxed_slice()) as *mut u8
}

#[no_mangle]
pub unsafe extern "C" fn pawbar_svg_free(p: *mut u8, len: usize) {
    if !p.is_null() {
        drop(Box::from_raw(std::ptr::slice_from_raw_parts_mut(p, len)));
    }
}
