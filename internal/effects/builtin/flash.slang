#language slang 2026
import pawbar_v1;

[Trigger(1000)]
struct Params {
    [Default(0.4)] [Range(0, 1)] float strength;
    [Default(0.3)] [Range(0.05, 1)] float duration;
    [Color("#ffffff")] float4 tint;
};

float4 draw(float4 color, Ctx c, Params p) {
    float fade = 1.0 - smoothstep(0.0, p.duration, c.since);
    float alpha = saturate(fade * p.strength * p.tint.a * c.clip);
    return float4(p.tint.rgb * alpha, alpha) + color * (1.0 - alpha);
}
