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

import kitty_custom_shader_types;
import strip;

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
// most bytes a Bulk takes, 256 when not given
[__AttributeUsage(_AttributeTargets.Var)]
public struct MaxAttribute { int n; };

// bytes from Go, read with Ctx.byte_at; len is how many came this frame
public struct Bulk {
    public uint len;
    uint off;
};

// Ctx.state bits
public static const uint HOVER = 1u;
public static const uint PRESS = 2u;

public struct Ctx {
    // this pixel in content pixels from the top left, centres at .5
    public float2 px;
    // the module: x0, y0, x1, y1 in content pixels, x1 and y1 exclusive
    public float4 rect;
    // the content area in pixels
    public float2 size;
    public uint state;
    // seconds since state last changed
    public float since;
    // the pointer in content pixels, outside size when it is elsewhere
    public float2 mouse;
    // kitty's colours, linear rgb
    public float4 fg;
    public float4 bg;
    // seconds, wraps every hour
    public float time;

    KittyTextures t;
    KittyCustomShaderData d;
    Strip s;

    // the bar as kitty drew it at content pixel p, premultiplied
    public float4 sample(float2 p) {
        float2 vp = float2(d.viewport_size_pixels);
        float2 q = s.origin + p;
        return t.backbuffer.Sample(float2(q.x / vp.x, 1.0 - q.y / vp.y));
    }

    // byte i of b, 0 past its end
    public uint byte_at(Bulk b, uint i) {
        return i < b.len ? data_byte(s, t, d, b.off + i) : 0u;
    }

    // byte i of b as 0 to 1
    public float unorm_at(Bulk b, uint i) { return float(byte_at(b, i)) / 255.0; }
};

// what follows is for the code pawbar generates, effects have no use for it

static const uint FORMAT = 1u;
static const uint ENTRY = 12u;

public struct Pv1Frame {
    public Strip s;
    public uint count;
    KittyTextures t;
    KittyCustomShaderData d;
};

public struct Pv1Entry {
    public uint effect;
    public uint params;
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
// a Bulk is its data offset and length, u16 each
public Bulk pv1_bulk(Ctx c, uint off) {
    Bulk b;
    b.off = data_u16(c.s, c.t, c.d, off);
    b.len = data_u16(c.s, c.t, c.d, off + 2u);
    return b;
}

public Pv1Frame
pv1_open(KittyTextures t, KittyCustomShaderData d) {
    Pv1Frame f;
    f.s = strip_open(t, d);
    f.t = t;
    f.d = d;
    f.count = 0u;
    if (f.s.ok && f.s.field_px > 0u && strip_u8(f.s, t, d, 0u) == FORMAT)
        f.count = strip_u8(f.s, t, d, 1u);
    return f;
}

// entry i of the module table: x0 u16, x1 u16, effect u8, state u8, since
// u16 ms, params u16, two spare bytes
public Pv1Entry
pv1_entry(Pv1Frame f, uint i) {
    uint o = i * ENTRY;
    float2 vp = float2(f.d.viewport_size_pixels);
    Pv1Entry e;
    e.effect = data_byte(f.s, f.t, f.d, o + 4u);
    e.params = data_u16(f.s, f.t, f.d, o + 8u);
    e.c.px = float2(f.t.pos.x * vp.x, (1.0 - f.t.pos.y) * vp.y) - f.s.origin;
    // kitty centres the cell grid, the padding is the same top and bottom
    e.c.size = float2(float(f.s.width), vp.y - 2.0 * f.s.origin.y);
    e.c.rect = float4(float(data_u16(f.s, f.t, f.d, o)), 0.0, float(data_u16(f.s, f.t, f.d, o + 2u)), e.c.size.y);
    e.c.state = data_byte(f.s, f.t, f.d, o + 5u);
    e.c.since = float(data_u16(f.s, f.t, f.d, o + 6u)) / 1000.0;
    float4 m = f.d.mouse_pos;
    e.c.mouse = float2(m.x * vp.x, (1.0 - m.y) * vp.y) - f.s.origin;
    e.c.fg = f.d.foreground;
    e.c.bg = f.d.background;
    e.c.time = f.d.wrapped_time(3600u);
    e.c.t = f.t;
    e.c.d = f.d;
    e.c.s = f.s;
    return e;
}

public bool
pv1_inside(Pv1Entry e, float margin) {
    float4 r = e.c.rect + float4(-margin, -margin, margin, margin);
    return all(e.c.px >= r.xy) && all(e.c.px < r.zw);
}

// a context for compiling an effect alone
public Ctx
pv1_stub(KittyTextures t, KittyCustomShaderData d) {
    return pv1_entry(pv1_open(t, d), 0u).c;
}
