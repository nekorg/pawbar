#language slang 2026
import pawbar_v1;

// clean vertical slide and alpha fade from the top edge
[Stage("fg")]
struct Params {
    [Default(1.0)] [Range(0, 1)] float progress;
    [Default(0.5)] [Range(0, 1)] float origin;
    bool hiding;
    [Color("@accent")] float4 tint;
};

float4
draw(float4 color, Ctx c, Params p) {
    if (p.progress >= 0.999)
        return color;
    if (p.progress <= 0.001)
        return float4(0.0);

    float e = p.hiding ? pow(p.progress, 2.0) : (1.0 - pow(1.0 - p.progress, 3.0));
    float edge_y = e * c.size.y;
    float sy = c.px.y + (c.size.y - edge_y);

    float4 res = float4(0.0);
    if (sy < c.size.y) {
        float4 base = lerp(c.sample(float2(c.px.x, sy)), color, smoothstep(0.85, 1.0, e));
        res = base * smoothstep(0.0, 0.7, e);
    }

    float line = exp(-pow((c.px.y - (edge_y - 1.0)) / 1.5, 2.0)) * sin(p.progress * 3.14159265);
    float3 rgb = p.tint.a > 0.0 ? p.tint.rgb : c.fg.rgb;
    res.rgb += rgb * line * 0.45;
    res.a = saturate(res.a + line * 0.35);
    return res;
}
