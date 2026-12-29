#language slang 2026
import pawbar_v1;

// soft underline along the bottom of the module
struct Params {
    [Default(1)] [Range(0, 1)] float amount;
    float4 tint;
};

float4
draw(float4 color, Ctx c, Params p) {
    if (p.amount <= 0.0 || c.clip <= 0.0)
        return color;
    float pr = max(c.press, (c.state & PRESS) != 0u ? 1.0 : 0.0);
    float line = max(1.0, round(c.size.y / 24.0));
    float feather = line * lerp(3.0, 1.8, pr);
    float h = smoothstep(c.rect.x, c.rect.x + feather, c.px.x) * (1.0 - smoothstep(c.rect.z - feather, c.rect.z, c.px.x));
    // pixels up from the bottom edge
    float y = c.rect.w - c.px.y;
    float line_k = lerp(0.55, 0.85, pr);
    float halo_k = lerp(0.14, 0.24, pr);
    float v = y < line ? line_k : halo_k * exp(-(y - line) / (c.size.y * 0.12));
    float3 rgb = p.tint.a > 0.0 ? p.tint.rgb : c.fg.rgb;
    float k = p.amount * h * v * c.clip;
    // keep the backbuffer's alpha, it is premultiplied
    return float4(lerp(color.rgb, rgb * color.a, k), color.a);
}
