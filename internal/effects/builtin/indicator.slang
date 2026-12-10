#language slang 2026
import pawbar_v1;

// spring-eased sliding active and hover pill indicator for workspaces and groups
[Stage("bg")]
struct Params {
    [Default(-1.0)] [Range(-1, 64)] float radius;
    [Default(1.0)] [Range(0, 24)] float inset_x;
    [Default(4.0)] [Range(0, 24)] float inset_y;
    [Default(1.0)] [Range(0, 1)] float opacity;
    [Color("#89b4fa")] float4 fill;
    float4 hover_fill;
    float4 border;
    [Default(1.0)] [Range(0, 8)] float border_width;
};

float sd_box_r(float2 px, float4 rect, float ix, float iy, float radius) {
    float2 center = 0.5 * (rect.xy + rect.zw);
    float2 half = max(0.5 * (rect.zw - rect.xy) - float2(ix, iy), float2(1.0));
    float r = radius < 0.0 ? min(half.x, half.y) : min(radius, min(half.x, half.y));
    float2 q = abs(px - center) - (half - float2(r));
    return length(max(q, 0.0)) + min(max(q.x, q.y), 0.0) - r;
}

float4 paint_pill(float4 dst, float2 px, float4 rect, float4 fill, float4 border, float bw, float ix, float iy, float radius, float alpha_scale) {
    float d = sd_box_r(px, rect, ix, iy, radius);
    float cov = smoothstep(0.75, -0.75, d);
    if (cov <= 0.0)
        return dst;
    float fa = saturate(fill.a * alpha_scale) * cov;
    float4 src = float4(fill.rgb * fa, fa);
    if (border.a > 0.0 && bw > 0.0) {
        float inner = smoothstep(0.75, -0.75, d + bw);
        float ba = saturate(cov - inner) * saturate(border.a * alpha_scale);
        float4 bsrc = float4(border.rgb * ba, ba);
        src = bsrc + src * (1.0 - bsrc.a);
    }
    return src + dst * (1.0 - src.a);
}

float4 draw(float4 color, Ctx c, Params p) {
    float4 out_c = color;
    if (c.has_hover && p.hover_fill.a > 0.0 && c.hover > 0.0) {
        out_c = paint_pill(out_c, c.px, c.hover_rect, p.hover_fill, float4(0.0), 0.0, p.inset_x, p.inset_y, p.radius, p.opacity * c.hover);
    }
    if (c.has_active) {
        out_c = paint_pill(out_c, c.px, c.active_rect, p.fill, p.border, p.border_width, p.inset_x, p.inset_y, p.radius, p.opacity);
    }
    return out_c;
}
