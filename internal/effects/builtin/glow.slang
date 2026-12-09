#language slang 2026
import pawbar_v1;

// soft underline along the bottom of the module, in the foreground colour
struct Params {
    [Default(1)] [Range(0, 1)] float amount;
};

float4
draw(float4 color, Ctx c, Params p) {
    if (p.amount <= 0.0)
        return color;
    bool press = (c.state & PRESS) != 0u;
    float line = max(1.0, round(c.size.y / 24.0));
    float feather = line * (press ? 1.8 : 3.0);
    float h = smoothstep(c.rect.x, c.rect.x + feather, c.px.x) * (1.0 - smoothstep(c.rect.z - feather, c.rect.z, c.px.x));
    // pixels up from the bottom edge
    float y = c.size.y - c.px.y;
    float line_k = press ? 0.85 : 0.55;
    float halo_k = press ? 0.24 : 0.14;
    float v = y < line ? line_k : halo_k * exp(-(y - line) / (c.size.y * 0.12));
    float k = p.amount * h * v;
    // keep the backbuffer's alpha, it is premultiplied
    return float4(lerp(color.rgb, c.fg.rgb * color.a, k), color.a);
}
