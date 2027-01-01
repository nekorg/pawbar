#language slang 2026
import pawbar_v1;

struct Params {
    [Default(5)] [Range(2, 24)] float size;
    [Default(2)] [Range(0, 24)] float inset;
    [Default(1)] [Range(0, 1)] float x;
    [Range(0, 1)] float y;
    [Color("#9ece6a")] float4 color;
};

float4 draw(float4 color, Ctx c, Params p) {
    float2 half_size = (c.rect.zw - c.rect.xy) * 0.5;
    float radius = min(p.size * 0.5, min(half_size.x, half_size.y));
    float2 padding = min(radius + p.inset, half_size);
    float2 center = lerp(c.rect.xy + padding, c.rect.zw - padding, float2(p.x, p.y));
    float alpha = saturate(radius - length(c.px - center) + 0.5) * p.color.a;
    return float4(p.color.rgb * alpha, alpha) + color * (1.0 - alpha);
}
