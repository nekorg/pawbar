#language slang 2026
import pawbar_v1;

[Animated]
struct Params {
    [Default(0.0)] [Range(0, 1)] float heat;
    [Color("#c8f7ff")] float4 tint;
};

float hash(float2 q) { return frac(sin(dot(q, float2(12.9898, 78.233))) * 43758.5453); }

float4
draw(float4 color, Ctx c, Params p) {
    if (p.heat <= 0.0)
        return color;
    float cw = 7.0;
    float x = c.px.x - c.rect.x;
    float col = floor(x / cw);
    float on = step(hash(float2(col, 1.3)), 0.25 + 0.75 * p.heat);
    if (on <= 0.0)
        return color;
    float ph = hash(float2(col, 9.1));
    float sp = 0.35 + 0.9 * hash(float2(col, 4.2));
    float h = c.rect.w - c.rect.y;
    float t = frac(c.time * sp * (0.4 + 1.4 * p.heat) + ph);
    float r = 0.9 + (1.0 + 1.6 * p.heat) * hash(float2(col, 6.6)) * (0.4 + 0.6 * t);
    float2 ctr = float2(c.rect.x + col * cw + cw * 0.5 + sin(c.time * 4.0 + ph * 6.28) * 1.2, c.rect.w + 3.0 - t * (h + 6.0));
    float d = length(c.px - ctr);
    float ring = smoothstep(r + 0.9, r, d) * smoothstep(r - 1.3, r - 0.4, d);
    float fill = smoothstep(r, r - 1.0, d) * 0.15;
    float k = saturate((ring + fill) * (0.5 + 0.5 * p.heat)) * smoothstep(1.0, 0.75, t);
    return float4(lerp(color.rgb, p.tint.rgb * color.a, k), color.a);
}
