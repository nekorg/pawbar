#language slang 2026
import pawbar_v1;

// diagonal light sweep clipped cleanly to the enclosing bg shape mask
[Animated]
struct Params {
    [Default(0.28)] [Range(0, 1)] float strength;
    [Default(0.35)] [Range(0.05, 4)] float speed;
    [Default(0.22)] [Range(0.04, 1)] float width;
    [Default(0.45)] [Range(-2, 2)] float tilt;
    [Default(0.0)] [Range(0, 1)] float hover_only;
    [Color("#ffffff")] float4 tint;
};

float4 draw(float4 color, Ctx c, Params p) {
    if (p.strength <= 0.0 || c.clip <= 0.0)
        return color;
    float gate = lerp(1.0, c.hover, p.hover_only);
    if (gate <= 0.0)
        return color;

    float2 sz = max(c.rect.zw - c.rect.xy, float2(1.0));
    float2 uv = (c.px - c.rect.xy) / sz;
    // travel from -0.5 to 1.5 so the band enters and exits smoothly
    float phase = frac(c.time * p.speed) * 2.0 - 0.5;
    float diag = uv.x + (uv.y - 0.5) * p.tilt;
    float band = exp(-pow((diag - phase) / max(p.width, 0.01), 2.0));
    float k = saturate(band * p.strength * gate * c.clip);
    float3 rgb = p.tint.a > 0.0 ? p.tint.rgb : float3(1.0);
    return float4(lerp(color.rgb, rgb * color.a, k), color.a);
}
