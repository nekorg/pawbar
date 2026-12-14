#language slang 2026
import pawbar_v1;

// eased left to right fill across the segment, on hover and for a while
// after the level changes
[Linger(3500)]
struct Params {
    [Default(0.15)] [Range(0, 1)] float strength;
    float4 tint;
    // seconds it shows after a change, 0 for hover only
    [Default(1.5)] [Range(0, 3)] float hold;
};

struct State {
    [Target(60)] [Range(0, 1)] float level;
};

float4
draw(float4 color, Ctx c, Params p, State s) {
    float shown = p.hold > 0.0 ? 1.0 - smoothstep(p.hold, p.hold + 0.3, c.triggered) : 0.0;
    float vis = max(c.hover, shown);
    if (vis <= 0.0 || p.strength <= 0.0 || s.level <= 0.0 || c.clip <= 0.0)
        return color;
    float w = c.rect.z - c.rect.x;
    float x = c.px.x - c.rect.x;
    float fill_w = w * s.level;
    float feather = max(2.0, c.size.y * 0.12);
    float f = min(feather, fill_w);
    float left = smoothstep(0.0, min(2.0, fill_w), x);
    float right = 1.0 - smoothstep(fill_w - f, fill_w, x);
    float3 rgb = p.tint.a > 0.0 ? p.tint.rgb : c.fg.rgb;
    float k = p.strength * vis * left * right * c.clip;
    return float4(lerp(color.rgb, rgb * color.a, k), color.a);
}
