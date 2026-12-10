#language slang 2026
import pawbar_v1;

// liquid curtain unrolling downward from the cursor touch point
[Stage("fg")]
struct Params {
    [Default(1.0)] [Range(0, 1)] float progress;
    [Default(0.5)] [Range(0, 1)] float origin;
    bool hiding;
    [Default(0.45)] [Range(0, 0.8)] float spread;
    [Color("@accent")] float4 tint;
};

float4
draw(float4 color, Ctx c, Params p) {
    if (p.progress >= 0.999)
        return color;
    if (p.progress <= 0.001)
        return float4(0.0);

    float ox = p.origin * c.size.x;
    float max_d = max(1.0, max(ox, c.size.x - ox));
    float nd = abs(c.px.x - ox) / max_d;
    float span = max(0.05, 1.0 - p.spread);

    float local_t;
    if (!p.hiding) {
        local_t = saturate((p.progress - nd * p.spread) / span);
    } else {
        float u = 1.0 - p.progress;
        local_t = 1.0 - saturate((u - (1.0 - nd) * p.spread) / span);
    }

    float e = p.hiding ? (local_t * local_t * (3.0 - 2.0 * local_t)) : (1.0 - pow(1.0 - local_t, 3.0));
    float edge_y = e * c.size.y;
    float sy = c.px.y + (c.size.y - edge_y);

    float4 res = float4(0.0);
    if (sy < c.size.y) {
        float4 base = lerp(c.sample(float2(c.px.x, sy)), color, smoothstep(0.8, 1.0, e));
        float alpha = smoothstep(0.0, 0.65, e);
        res = base * alpha;
    }

    float crest = exp(-pow((c.px.y - edge_y) / 2.2, 2.0)) * sin(local_t * 3.14159265);
    float3 rgb = p.tint.a > 0.0 ? p.tint.rgb : c.fg.rgb;
    res.rgb += rgb * crest * 0.55;
    res.a = saturate(res.a + crest * 0.45);
    return res;
}
