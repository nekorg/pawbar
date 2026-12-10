#language slang 2026
import pawbar_v1;

// twin glowing beam fronts racing outward from the cursor touch point
[Stage("fg")]
struct Params {
    [Default(1.0)] [Range(0, 1)] float progress;
    [Default(0.5)] [Range(0, 1)] float origin;
    bool hiding;
    [Default(1.0)] [Range(0, 3)] float glow;
    [Color("@accent")] float4 tint;
};

float4
draw(float4 color, Ctx c, Params p) {
    if (p.progress >= 0.999)
        return color;
    if (p.progress <= 0.001)
        return float4(0.0);

    float e = p.hiding ? pow(p.progress, 2.2) : (1.0 - pow(1.0 - p.progress, 3.0));
    float ox = p.origin * c.size.x;
    float max_d = max(1.0, max(ox, c.size.x - ox));
    float feather = max(24.0, c.size.x * 0.045);
    float front = lerp(-feather * 0.5, max_d + feather, e);
    float dist = abs(c.px.x - ox);

    float mask = 1.0 - smoothstep(front - feather, front + feather * 0.35, dist);
    float local_t = saturate((front - dist) / max(1.0, feather * 2.0));
    float sy = c.px.y + (1.0 - local_t) * c.size.y * 0.3;
    float4 base = float4(0.0);
    if (sy < c.size.y) {
        base = lerp(c.sample(float2(c.px.x, sy)), color, smoothstep(0.75, 1.0, local_t));
    }

    float edge_fade = sin(saturate(p.progress) * 3.14159265);
    float beam = exp(-pow((dist - front) / max(6.0, feather * 0.25), 2.0)) * edge_fade * p.glow;
    float3 rgb = p.tint.a > 0.0 ? p.tint.rgb : c.fg.rgb;

    float4 res = base * mask;
    res.rgb += rgb * beam * 0.85;
    res.a = saturate(res.a + beam * 0.65);
    return res;
}
