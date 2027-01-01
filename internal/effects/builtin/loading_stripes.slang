#language slang 2026
import pawbar_v1;

[Animated]
struct Params {
    [Default(12)] [Range(4, 64)] float spacing;
    [Default(1)] [Range(0.1, 5)] float speed;
    [Default(0.22)] [Range(0, 1)] float strength;
    [Color("#ffffff")] float4 tint;
};

float4 draw(float4 color, Ctx c, Params p) {
    float2 pos = c.px - c.rect.xy;
    float phase = frac(c.time * p.speed);
    float stripe = abs(frac((pos.x + pos.y) / p.spacing - phase) - 0.5);
    float feather = 0.7 / p.spacing;
    float coverage = 1.0 - smoothstep(0.25 - feather, 0.25 + feather, stripe);
    float alpha = saturate(coverage * p.strength * p.tint.a * c.clip);
    return float4(p.tint.rgb * alpha, alpha) + color * (1.0 - alpha);
}
