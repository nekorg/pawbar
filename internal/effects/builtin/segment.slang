#language slang 2026
import pawbar_v1;

// slanted parallelogram badge backdrop with border and sdf clip mask
[Stage("bg")]
struct Params {
    [Default(10.0)] [Range(-32, 32)] float slant;
    [Default(4.0)] [Range(0, 32)] float radius;
    [Default(0.0)] [Range(0, 24)] float inset_x;
    [Default(3.0)] [Range(0, 24)] float inset_y;
    [Default(1.0)] [Range(0, 1)] float opacity;
    [Color("#24273a")] float4 fill;
    float4 hover_fill;
    float4 border;
    [Default(1.0)] [Range(0, 8)] float border_width;
};

float sd_segment(Ctx c, Params p) {
    float2 center = 0.5 * (c.rect.xy + c.rect.zw);
    float2 half = max(0.5 * (c.rect.zw - c.rect.xy) - float2(p.inset_x, p.inset_y), float2(1.0));
    float2 rel = c.px - center;
    float slope = p.slant / max(half.y * 2.0, 1.0);
    float2 skewed = float2(rel.x + rel.y * slope, rel.y);
    float2 shalf = float2(max(1.0, half.x - abs(p.slant) * 0.5), half.y);
    float r = min(p.radius, min(shalf.x, shalf.y));
    float2 q = abs(skewed) - (shalf - float2(r));
    float d = length(max(q, 0.0)) + min(max(q.x, q.y), 0.0) - r;
    return d / sqrt(1.0 + slope * slope);
}

float mask(Ctx c, Params p) {
    return smoothstep(0.75, -0.75, sd_segment(c, p));
}

float4 draw(float4 color, Ctx c, Params p) {
    float d = sd_segment(c, p);
    float cov = smoothstep(0.75, -0.75, d);
    if (cov <= 0.0)
        return color;

    float4 base = p.fill;
    if (p.hover_fill.a > 0.0) {
        base = lerp(base, p.hover_fill, c.hover);
    } else if (c.hover > 0.0) {
        base.rgb = lerp(base.rgb, min(base.rgb * 1.25 + 0.03, float3(1.0)), c.hover * 0.6);
    }
    if (c.press > 0.0) {
        base.rgb = lerp(base.rgb, base.rgb * 0.85, c.press * 0.5);
    }

    float fa = saturate(base.a * p.opacity) * cov;
    float4 src = float4(base.rgb * fa, fa);

    if (p.border.a > 0.0 && p.border_width > 0.0) {
        float inner = smoothstep(0.75, -0.75, d + p.border_width);
        float ba = saturate(cov - inner) * saturate(p.border.a * p.opacity);
        float4 bsrc = float4(p.border.rgb * ba, ba);
        src = bsrc + src * (1.0 - bsrc.a);
    }

    return src + color * (1.0 - src.a);
}
