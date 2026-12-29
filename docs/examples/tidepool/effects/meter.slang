#language slang 2026
import pawbar_v1;

struct Params {
    [Default(0.5)] [Range(0, 1)] float strength;
    float4 tint;
};

struct State {
    [Target(140)] [Range(0, 1)] float level;
    [Age("level")] float age;
};

float4
draw(float4 color, Ctx c, Params p, State s) {
    if (p.strength <= 0.0 || c.clip <= 0.0)
        return color;
    float w = max(1.0, c.rect.z - c.rect.x);
    float y0 = c.rect.y + 0.18 * (c.rect.w - c.rect.y);
    float y1 = c.rect.w - 0.18 * (c.rect.w - c.rect.y);
    float u = (c.px.x - c.rect.x) / w * 2.0 - 1.0;
    float slosh = exp(-s.age * 2.2) * sin(s.age * 13.0) * 0.22 * (y1 - y0) * u;
    float ripple = sin(c.px.x * 0.22 + c.time * 3.5) * 0.9 + sin(c.px.x * 0.07 - c.time * 1.7) * 0.6;
    float yw = lerp(y1, y0, saturate(s.level)) + slosh + ripple;
    float below = smoothstep(yw - 0.8, yw + 0.8, c.px.y) * step(c.px.y, y1 + 2.0);
    float line = exp(-pow(c.px.y - yw, 2.0) / 1.6) * step(c.px.y, y1 + 2.0);
    float3 rgb = p.tint.a > 0.0 ? p.tint.rgb : c.fg.rgb;
    float k = p.strength * c.clip;
    float3 outc = lerp(color.rgb, rgb * color.a, below * k * 0.45) + rgb * line * k * 0.9;
    return float4(min(outc, float3(color.a)), color.a);
}
