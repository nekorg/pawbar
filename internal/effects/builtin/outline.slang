#language slang 2026
import pawbar_v1;

struct Params {
    [Default(1)] [Range(0, 8)] float width;
    [Default(4)] [Range(0, 64)] float radius;
    [Default(1)] [Range(0, 24)] float inset;
    [Color("#7aa2f7")] float4 color;
    bool hover_only;
};

float4 draw(float4 color, Ctx c, Params p) {
    float2 center = (c.rect.xy + c.rect.zw) * 0.5;
    float2 half_size = (c.rect.zw - c.rect.xy) * 0.5 - p.inset;
    if (min(half_size.x, half_size.y) <= 0.0)
        return color;

    float radius = min(p.radius, min(half_size.x, half_size.y));
    float2 q = abs(c.px - center) - (half_size - radius);
    float dist = length(max(q, 0.0)) + min(max(q.x, q.y), 0.0) - radius;
    float coverage = saturate(0.5 - dist) - saturate(0.5 - dist - p.width);
    float alpha = saturate(coverage * p.color.a * (p.hover_only ? c.hover : 1.0));
    return float4(p.color.rgb * alpha, alpha) + color * (1.0 - alpha);
}
