#language slang 2026
import pawbar_v1;

// holographic chromatic materialize sweeping outward from the cursor
[Stage("fg")]
struct Params {
    [Default(1.0)] [Range(0, 1)] float progress;
    [Default(0.5)] [Range(0, 1)] float origin;
    bool hiding;
    [Default(18.0)] [Range(0, 48)] float split;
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
    float spread = 0.55;
    float span = 1.0 - spread;

    float local_t;
    if (!p.hiding) {
        local_t = saturate((p.progress - nd * spread) / span);
    } else {
        float u = 1.0 - p.progress;
        local_t = 1.0 - saturate((u - (1.0 - nd) * spread) / span);
    }
    if (local_t <= 0.001)
        return float4(0.0);

    float front_env = sin(local_t * 3.14159265);
    float band = floor(c.px.y / 3.0);
    float h = frac(sin(band * 127.1 + floor(p.progress * 18.0) * 311.7) * 43758.5453) * 2.0 - 1.0;
    float jitter = h * front_env * (1.0 - local_t) * p.split * 0.45;

    float shift = pow(1.0 - local_t, 1.25) * p.split;
    float vshift = (1.0 - local_t) * 1.5;
    float max_x = max(0.5, c.size.x - 0.5);
    float max_y = max(1.5, c.size.y - 0.5);
    float bx = c.px.x + jitter;

    float4 sr = c.sample(float2(clamp(bx - shift, 0.0, max_x), clamp(c.px.y - vshift, 1.5, max_y)));
    float4 sg = c.sample(float2(clamp(bx, 0.0, max_x), c.px.y));
    float4 sb = c.sample(float2(clamp(bx + shift, 0.0, max_x), clamp(c.px.y + vshift, 1.5, max_y)));
    float4 holo = float4(sr.r, sg.g, sb.b, max(sg.a, max(sr.a, sb.a)));

    float scan = 0.55 + 0.45 * sin(c.px.y * (3.14159265 / 2.5));
    holo.rgb *= lerp(scan, 1.0, smoothstep(0.55, 1.0, local_t));

    float4 base = lerp(holo, color, smoothstep(0.75, 1.0, local_t));
    float alpha = smoothstep(0.0, 0.55, local_t);
    float4 res = base * alpha;

    float lead = exp(-pow((local_t - 0.18) / 0.16, 2.0)) * smoothstep(0.0, 0.08, local_t) * sin(saturate(p.progress) * 3.14159265);
    float shimmer = front_env * (0.45 + 0.55 * scan);
    float3 rgb = p.tint.a > 0.0 ? p.tint.rgb : c.fg.rgb;
    res.rgb += rgb * (lead * 0.75 + shimmer * 0.25);
    res.a = saturate(res.a + lead * 0.55 + shimmer * 0.18);
    return res;
}
