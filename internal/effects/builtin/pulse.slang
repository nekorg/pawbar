#language slang 2026
import pawbar_v1;

[Animated]
struct Params {
    [Default(0.3)] [Range(0, 1)] float strength;
    [Default(1)] [Range(0.1, 5)] float speed;
    [Color("#7aa2f7")] float4 tint;
};

float4 draw(float4 color, Ctx c, Params p) {
    float wave = 0.5 - 0.5 * cos(6.2831853 * frac(c.time * p.speed));
    float alpha = saturate(wave * p.strength * p.tint.a * c.clip);
    return float4(lerp(color.rgb, p.tint.rgb * color.a, alpha), color.a);
}
