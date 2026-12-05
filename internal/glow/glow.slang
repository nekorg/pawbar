#language slang 2026
import kitty_custom_shader_types;
import strip;

// underline glow under the module the bar's data strip names.
// fields: x0 u16, x1 u16 (content pixels, x1 exclusive), alpha u8
public float4
fragment_main(float4 color, KittyTextures t, KittyCustomShaderData d) {
    Strip s = strip_open(t, d);
    if (!s.ok) return color;
    color = strip_hide(s, color, t, d);
    float a = float(strip_u8(s, t, d, 4u)) / 255.0;
    if (a <= 0.0) return color;

    float2 vp = float2(d.viewport_size_pixels);
    float x = t.pos.x * vp.x - s.origin.x;
    float x0 = float(strip_u16(s, t, d, 0u));
    float x1 = float(strip_u16(s, t, d, 2u));
    // pixels up from the panel's bottom edge
    float y = t.pos.y * vp.y;

    float line = max(1.0, round(vp.y / 24.0));
    float feather = line * 3.0;
    float h = smoothstep(x0, x0 + feather, x) * (1.0 - smoothstep(x1 - feather, x1, x));
    float v = y < line ? 0.55 : 0.14 * exp(-(y - line) / (vp.y * 0.12));
    float k = a * h * v;
    // backbuffer is premultiplied, keep its alpha
    return float4(lerp(color.rgb, d.foreground.rgb * color.a, k), color.a);
}
