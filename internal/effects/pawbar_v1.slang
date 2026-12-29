#language slang 2026
// the pawbar effect contract, version 1. an effect file:
//
//     import pawbar_v1;
//
//     [Margin(4)]
//     struct Params {
//         [Default(0.5)] [Range(0, 1)] float level;
//         [Color("@accent")] float4 tint;
//     };
//
//     float4 draw(float4 color, Ctx c, Params p) { ... }
//
// every field of Params is a parameter, filled in every frame: float, int,
// uint, bool and their vectors up to 4, or a Bulk of bytes. color is the
// pixel as kitty drew it, premultiplied, and draw returns it changed. draw
// runs only for pixels in the module, or within Margin pixels of it.
//
// kitty draws only when something changes. an effect that moves on its own
// says so: [Animated] gets frames while it is on screen, [Trigger(ms)] shows
// for ms after each trigger from Go, with c.since counting from it.
// [Linger(ms)] draws as usual and gets frames for ms after each trigger, for
// effects that react to c.triggered.
//
// an effect can keep state between frames in a second struct, passed to
// draw after Params:
//
//     struct State {
//         [Target(120)] float shown;        // eases toward what Go sets,
//                                           // halving the gap every 120 ms
//         [Set] [Range(0, 10)] float peak;  // takes what Go sets, once
//         float phase;                      // the effect's own
//     };
//     State update(State s, Ctx c, Params p) { ... }  // optional, every frame
//     float4 draw(float4 color, Ctx c, Params p, State s) { ... }
//
// state fields are float or float2 to float4, kept at 16 bits within their
// Range, 0 to 1 by default. an effect with update says how long it moves
// after Go sets something, [Settle(ms)], or is [Animated].
//
// [History(ms)] on Params keeps a fading copy of the bar, halving every ms,
// read with c.history. [Pixels] on Params instead gives the effect its own
// per-pixel state inside its rect (and margin), updated each frame by
// pixels(prev, c, p[, s]) and read with c.pixels. state, history and pixels
// need kitty's persist texture, so kitty newer than 0.51.1: on older ones Go
// eases Target fields itself, effects with update or Pixels are left out and
// c.history is transparent.

import kitty_custom_shader_types;
import strip;
import store;

// default for a number, or for every component of a vector
[__AttributeUsage(_AttributeTargets.Var)]
public struct DefaultAttribute { float v; };
// default for a float3 or float4 colour: "@name" from the theme or "#rrggbb"
[__AttributeUsage(_AttributeTargets.Var)]
public struct ColorAttribute { string v; };
// values outside are clamped before they reach the shader
[__AttributeUsage(_AttributeTargets.Var)]
public struct RangeAttribute { float lo; float hi; };
// how far outside its module the effect draws, in pixels
[__AttributeUsage(_AttributeTargets.Struct)]
public struct MarginAttribute { int px; };
[__AttributeUsage(_AttributeTargets.Struct)]
public struct AnimatedAttribute {};
[__AttributeUsage(_AttributeTargets.Struct)]
public struct TriggerAttribute { int ms; };
[__AttributeUsage(_AttributeTargets.Struct)]
public struct LingerAttribute { int ms; };
// most bytes a Bulk takes, 256 when not given
[__AttributeUsage(_AttributeTargets.Var)]
public struct MaxAttribute { int n; };
// a State field Go sets, applied once per set
[__AttributeUsage(_AttributeTargets.Var)]
public struct SetAttribute {};
// a State field easing toward what Go sets, the gap halving every ms
[__AttributeUsage(_AttributeTargets.Var)]
public struct TargetAttribute { int ms; };
// read-only seconds since Go last wrote another State field, saturating at 65.535
[__AttributeUsage(_AttributeTargets.Var)]
public struct AgeAttribute { string field; };
// how long an effect with update moves after Go sets its state
[__AttributeUsage(_AttributeTargets.Struct)]
public struct SettleAttribute { int ms; };
// keep a copy of the bar that halves every ms, for c.history
[__AttributeUsage(_AttributeTargets.Struct)]
public struct HistoryAttribute { int ms; };
// keep per-pixel state inside the module's rect and margin, updated by pixels()
[__AttributeUsage(_AttributeTargets.Struct)]
public struct PixelsAttribute {};
// shader pipeline stage: "bg", "bg_post", "fx" (default), or "fg"
[__AttributeUsage(_AttributeTargets.Struct)]
public struct StageAttribute { string stage; };

// bytes from Go, read with Ctx.byte_at; len is how many came this frame
public struct Bulk {
    public uint len;
    uint off;
    bool paged;
};

// Ctx.state bits: HOVER while the pointer is on the module, PRESS while a
// non-scroll mouse button is held on it
public static const uint HOVER = 1u;
public static const uint PRESS = 2u;

public struct Ctx {
    // this pixel in content pixels from the top left, centres at .5
    public float2 px;
    // the module: x0, y0, x1, y1 in content pixels, x1 and y1 exclusive
    public float4 rect;
    // horizontal pixel padding (left, right) requested by the module
    public float2 pad_px;
    // the content area in pixels
    public float2 size;
    public uint state;
    // eased pointer states (0..1), smooth even without persist texture
    public float hover;
    public float press;
    // active bg shape coverage mask (0..1), 1.0 when none
    public float clip;
    // spring-eased active child/region rect and hovered child/region rect (x0, y0, x1, y1)
    public float4 active_rect;
    public float4 hover_rect;
    public bool has_active;
    public bool has_hover;
    // backdrop color from bg/bg_post pass at this pixel, premultiplied
    public float4 backdrop;
    // seconds since Trigger (for Trigger effects) or since state last changed
    // or Trigger (whichever is newer), saturating at 65.535
    public float since;
    // seconds since Go last triggered the effect, saturating at 65.535, also
    // when it never did. pointer changes leave it alone
    public float triggered;
    // the pointer in content pixels, stays at the last position once it left the bar
    public float2 mouse;
    // kitty's colours, linear rgb
    public float4 fg;
    public float4 bg;
    // seconds, wraps every hour
    public float time;
    // seconds since kitty's last frame
    public float dt;
    // pawbar holds the effect still: time is 0, update and pixels do not run
    public bool paused;

    KittyTextures t;
    KittyCustomShaderData d;
    Strip s;
    Store st;
    // the first slot of this module's state, NO_SLOTS for none
    uint slots;
    // backdrop texture selector: 0 none, 1 texture a, 2 texture b
    public uint bd_tex;

    // backdrop from bg/bg_post pass at content pixel p, premultiplied
    public float4 sample_backdrop(float2 p) {
        if (bd_tex == 0u)
            return float4(0.0);
        float2 vp = float2(d.viewport_size_pixels);
        float2 uv = float2((s.origin.x + p.x) / vp.x, 1.0 - p.y / vp.y);
        return bd_tex == 2u ? t.b.Sample(uv) : t.a.Sample(uv);
    }

    // the bar as kitty drew it (composited over backdrop when active) at content pixel p, premultiplied
    public float4 sample(float2 p) {
        float2 vp = float2(d.viewport_size_pixels);
        // keep off the strip row where katnip metadata sits
        float qy = abs(p.y - s.origin.y - 0.5) < 1.0 ? s.origin.y + 1.5 : p.y;
        float2 q = float2(s.origin.x + p.x, qy);
        float4 fg_c = t.backbuffer.Sample(float2(q.x / vp.x, 1.0 - q.y / vp.y));
        if (bd_tex == 0u)
            return fg_c;
        float4 bd = sample_backdrop(p);
        return fg_c + bd * (1.0 - fg_c.a);
    }

    // byte i of b, 0 past its end
    public uint byte_at(Bulk b, uint i) {
        if (i >= b.len)
            return 0u;
        return b.paged ? store_u8(st, t, d, b.off + i) : data_byte(s, t, d, b.off + i);
    }

    // byte i of b as 0 to 1
    public float unorm_at(Bulk b, uint i) { return float(byte_at(b, i)) / 255.0; }

    // the bar as it was, fading, at content pixel p, premultiplied.
    // transparent unless the effect declares History and kitty keeps state
    public float4 history(float2 p) {
        return stored(p);
    }

    // per-pixel state at content pixel p, premultiplied.
    // transparent unless the effect declares Pixels and kitty keeps state
    public float4 pixels(float2 p) {
        return stored(p);
    }

    float4 stored(float2 p) {
        float y = p.y - s.origin.y;
        if (!st.valid || y < 0.0 || y >= float(st.image_rows) * 2.0)
            return float4(0.0);
        return store_image(st, t, d, float2(p.x, y));
    }
};

// what follows is for the code pawbar generates, effects have no use for it

static const uint FORMAT = 5u;
static const uint ENTRY = 25u;
// pawbar's fields, the store's follow
static const uint FIELDS = 4u;
static const uint FLAG_BG_ACTIVE = 1u;
static const uint AUX_ACTIVE = 1u;
static const uint AUX_HOVER = 2u;
static const uint STATE_PAUSED = 0x80u;
public static const uint NO_SLOTS = 0xffffu;
public static const uint NO_CLIP = 0xffu;

public struct Pv1Frame {
    public Strip s;
    public Store st;
    public uint count;
    public bool bg_active;
    public float bg_alpha;
    KittyTextures t;
    KittyCustomShaderData d;
};

public struct Pv1Entry {
    public uint effect;
    public uint params;
    public uint clip_idx;
    public uint aux;
    public Ctx c;
};

uint
data_byte(Strip s, KittyTextures t, KittyCustomShaderData d, uint off) {
    uint3 p = strip_data_px(s, t, d, off / 3u);
    uint k = off % 3u;
    return k == 0u ? p.x : (k == 1u ? p.y : p.z);
}

uint
data_u16(Strip s, KittyTextures t, KittyCustomShaderData d, uint off) {
    return data_byte(s, t, d, off) * 256u + data_byte(s, t, d, off + 1u);
}

// parameters are 4 big endian bytes per component
public uint
pv1_u32(Ctx c, uint off) {
    return data_u16(c.s, c.t, c.d, off) * 65536u + data_u16(c.s, c.t, c.d, off + 2u);
}
// kitty links at glsl_150, which has no bit casts: decode the float by hand
public float pv1_float(Ctx c, uint off) {
    uint u = pv1_u32(c, off);
    uint e = (u >> 23u) & 0xffu;
    float m = float(u & 0x7fffffu) / 8388608.0;
    float v = e == 0u ? m * exp2(-126.0) : (1.0 + m) * exp2(float(e) - 127.0);
    return (u >> 31u) != 0u ? -v : v;
}
// int(uint) keeps the bits in glsl
public int pv1_int(Ctx c, uint off) { return int(pv1_u32(c, off)); }
public uint pv1_uint(Ctx c, uint off) { return pv1_u32(c, off); }
public bool pv1_bool(Ctx c, uint off) { return pv1_u32(c, off) != 0u; }
static const uint BULK_PAGED = 0x8000u;

// a Bulk is its data offset and length, u16 each; bit 15 of len marks paged store
public Bulk pv1_bulk(Ctx c, uint off) {
    Bulk b;
    b.off = data_u16(c.s, c.t, c.d, off);
    uint raw = data_u16(c.s, c.t, c.d, off + 2u);
    b.paged = (raw & BULK_PAGED) != 0u;
    b.len = raw & 0x7fffu;
    if (b.paged && (!c.st.valid || !store_ready(c.st, c.t, c.d, b.off, b.len)))
        b.len = 0u;
    return b;
}

public Pv1Frame
pv1_open(KittyTextures t, KittyCustomShaderData d) {
    Pv1Frame f;
    f.s = strip_open(t, d);
    f.t = t;
    f.d = d;
    f.count = 0u;
    f.bg_active = false;
    f.bg_alpha = 1.0;
    f.st = store_open_at(t, d, FIELDS);
    if (f.s.ok && f.s.field_px > 1u && strip_u8(f.s, t, d, 0u) == FORMAT) {
        f.count = strip_u8(f.s, t, d, 1u);
        uint flags = strip_u8(f.s, t, d, 2u);
        f.bg_active = (flags & FLAG_BG_ACTIVE) != 0u;
        f.bg_alpha = float(strip_u8(f.s, t, d, 3u)) / 255.0;
    }
    return f;
}

// backbuffer pixel at t.pos in premultiplied linear rgba, hiding the strip row
public float4
pv1_fg_premul(Pv1Frame f) {
    float2 vp = float2(f.d.viewport_size_pixels);
    float2 p = floor(float2(f.t.pos.x * vp.x, (1.0 - f.t.pos.y) * vp.y));
    if (p.y == f.s.origin.y && p.x >= f.s.origin.x && p.x < f.s.origin.x + float(f.s.width))
        return f.t.backbuffer.Sample(f.t.pos - float2(0.0, 1.0 / vp.y));
    return f.t.backbuffer.Sample(f.t.pos);
}

// convert premultiplied rgba back to straight rgba for kitty's pipeline_fragment_main
public float4
pv1_unpremul(float4 c) {
    return c.a > 1e-6 ? float4(c.rgb / c.a, c.a) : float4(0.0);
}

// entry i of the module table: x0, x1, effect, state, since, params, slots, y0, y1, padL, padR, hover, press, clip_idx, aux, triggered
public Pv1Entry
pv1_entry(Pv1Frame f, uint i) {
    uint base = (f.st.ok && f.st.pages > 0u) ? f.st.page_texels * 3u : 0u;
    uint o = base + i * ENTRY;
    float2 vp = float2(f.d.viewport_size_pixels);
    Pv1Entry e;
    e.effect = data_byte(f.s, f.t, f.d, o + 4u);
    e.params = data_u16(f.s, f.t, f.d, o + 8u);
    e.clip_idx = data_byte(f.s, f.t, f.d, o + 20u);
    e.aux = data_u16(f.s, f.t, f.d, o + 21u);
    e.c.px = float2(f.t.pos.x * vp.x - f.s.origin.x, (1.0 - f.t.pos.y) * vp.y);
    e.c.size = float2(float(f.s.width), vp.y);
    uint y0 = data_u16(f.s, f.t, f.d, o + 12u);
    uint y1 = data_u16(f.s, f.t, f.d, o + 14u);
    float fy1 = y1 > 0u ? float(y1) : e.c.size.y;
    e.c.rect = float4(float(data_u16(f.s, f.t, f.d, o)), float(y0), float(data_u16(f.s, f.t, f.d, o + 2u)), fy1);
    // WholePanel in frame.go
    if (e.c.rect.z >= 65535.0)
        e.c.rect.xz = float2(-f.s.origin.x, vp.x - f.s.origin.x);
    e.c.pad_px = float2(float(data_byte(f.s, f.t, f.d, o + 16u)), float(data_byte(f.s, f.t, f.d, o + 17u)));
    uint state = data_byte(f.s, f.t, f.d, o + 5u);
    e.c.state = state & ~STATE_PAUSED;
    e.c.paused = (state & STATE_PAUSED) != 0u;
    e.c.hover = float(data_byte(f.s, f.t, f.d, o + 18u)) / 255.0;
    e.c.press = float(data_byte(f.s, f.t, f.d, o + 19u)) / 255.0;
    e.c.clip = 1.0;
    e.c.active_rect = float4(0.0);
    e.c.hover_rect = float4(0.0);
    e.c.has_active = false;
    e.c.has_hover = false;
    e.c.backdrop = float4(0.0);
    e.c.since = float(data_u16(f.s, f.t, f.d, o + 6u)) / 1000.0;
    e.c.triggered = float(data_u16(f.s, f.t, f.d, o + 23u)) / 1000.0;
    float4 m = f.d.mouse_pos;
    e.c.mouse = float2(m.x * vp.x - f.s.origin.x, (1.0 - m.y) * vp.y);
    e.c.fg = f.d.foreground;
    e.c.bg = f.d.active_window_background;
    e.c.time = e.c.paused ? 0.0 : f.d.wrapped_time(3600u);
    e.c.dt = f.d.time_since_last_render;
    e.c.t = f.t;
    e.c.d = f.d;
    e.c.s = f.s;
    e.c.st = f.st;
    e.c.slots = data_u16(f.s, f.t, f.d, o + 10u);
    e.c.bd_tex = 0u;
    return e;
}

public Ctx
pv1_load_rects(Pv1Frame f, Ctx c, uint aux) {
    if (aux == 0u)
        return c;
    uint rflags = data_byte(f.s, f.t, f.d, aux);
    uint roff = aux + 1u;
    if ((rflags & AUX_ACTIVE) != 0u) {
        uint ay0 = data_u16(f.s, f.t, f.d, roff + 2u);
        uint ay1 = data_u16(f.s, f.t, f.d, roff + 6u);
        c.active_rect = float4(float(data_u16(f.s, f.t, f.d, roff)), float(ay0), float(data_u16(f.s, f.t, f.d, roff + 4u)), ay1 > 0u ? float(ay1) : c.size.y);
        c.has_active = true;
        roff += 8u;
    }
    if ((rflags & AUX_HOVER) != 0u) {
        uint hy0 = data_u16(f.s, f.t, f.d, roff + 2u);
        uint hy1 = data_u16(f.s, f.t, f.d, roff + 6u);
        c.hover_rect = float4(float(data_u16(f.s, f.t, f.d, roff)), float(hy0), float(data_u16(f.s, f.t, f.d, roff + 4u)), hy1 > 0u ? float(hy1) : c.size.y);
        c.has_hover = true;
    }
    return c;
}

public bool
pv1_inside(Pv1Entry e, float margin) {
    float4 r = e.c.rect + float4(-margin, -margin, margin, margin);
    return all(e.c.px >= r.xy) && all(e.c.px < r.zw);
}

public bool
pv1_inside_x(Pv1Entry e, float margin) {
    return e.c.px.x >= e.c.rect.x - margin && e.c.px.x < e.c.rect.z + margin;
}

public float4
pv1_pixels_prev(Store st, KittyTextures t) {
    return st.valid ? t.persist.Sample(t.pos) : float4(0.0);
}

public float4
pv1_keep(float4 v) {
    return store_keep(v);
}

// a context for compiling an effect alone
public Ctx
pv1_stub(KittyTextures t, KittyCustomShaderData d) {
    return pv1_entry(pv1_open(t, d), 0u).c;
}

// state, for the generated code. a slot texel holds a value, unorm within its
// range, the sequence number of the last write from Go it took, and the
// saturating age since that write in ms (0 to 65535). sequence 0 is a texel
// nobody wrote

public uint pv1_u16(Ctx c, uint off) { return data_u16(c.s, c.t, c.d, off); }

public bool pv1_has_slots(Ctx c) { return c.slots != NO_SLOTS && c.st.ok; }

// slot i of the module: value, sequence, time, as stored
public float3
pv1_slot(Ctx c, uint i) {
    return pv1_has_slots(c) ? store_slot(c.st, c.t, c.d, c.slots + i) : float3(0.0);
}

public uint pv1_seq(float3 slot) { return uint(round(slot.y * 65535.0)); }

// saturating seconds since Go last wrote this slot, 0 to 65.535
public float pv1_age(float3 slot) { return slot.z * 65.535; }

// the slot holds what an earlier owner left, or nothing: Go's writes since
// alloc, the sequence the slot was given out at, are this owner's
public bool
pv1_stale(uint seq, uint alloc, uint held) {
    return held == 0u || ((seq - held) & 0xffffu) > ((seq - alloc) & 0xffffu);
}

// v a step closer to target, the gap halving every half_ms. moves at least
// one 16 bit step, so it lands on the target exactly
public float
pv1_ease(float v, float target, float dt, float half_ms, float lo, float hi) {
    float step = (hi - lo) / 65535.0;
    float n = lerp(target, v, exp2(-dt * 1000.0 / half_ms));
    if (abs(target - n) <= step)
        return target;
    if (abs(n - v) < step)
        n = v + sign(target - v) * step;
    return n;
}

// a value as a slot texel, see pv1_slot
public float4
pv1_slot_texel(float v, float lo, float hi, uint seq, float age_ms) {
    return float4(saturate((v - lo) / (hi - lo)), float(seq) / 65535.0, saturate(age_ms / 65535.0), 1.0);
}
