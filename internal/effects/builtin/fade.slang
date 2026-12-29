#language slang 2026
import pawbar_v1;

// crossfade using the fading history image, sharp everywhere at rest
[History(60)]
struct Params {
    [Default(1)] [Range(0, 1)] float strength;
};

// matches katnip store_bar for history row ty
float4
bar_pair(Ctx c, float ty, float h) {
    float r0 = max(1.0, 2.0 * ty) + 0.5;
    float r1 = min(2.0 * ty + 1.0, h - 1.0) + 0.5;
    float oy = c.s.origin.y;
    return 0.5 * (c.sample(float2(c.px.x, oy + r0)) + c.sample(float2(c.px.x, oy + r1)));
}

float4
draw(float4 color, Ctx c, Params p) {
    // the history has no background effects in it, so compare without them
    Ctx raw = c;
    raw.bd_tex = 0u;
    float4 hist = c.history(c.px);
    if (p.strength <= 0.0 || hist.a <= 0.0)
        return color;
    // reconstruct store_image on the current frame so unchanged pixels cancel out
    float h = float(c.st.height);
    float rows = floor((h + 1.0) * 0.5);
    float y = clamp((c.px.y - c.s.origin.y) * 0.5, 0.5, rows - 0.5);
    float u = y - 0.5;
    float ty0 = floor(u);
    float ty1 = min(ty0 + 1.0, rows - 1.0);
    float4 cur = lerp(bar_pair(raw, ty0, h), bar_pair(raw, ty1, h), u - ty0);
    float4 delta = hist - cur;
    float d = length(delta.rgb) + abs(delta.a);
    float k = p.strength * smoothstep(0.02, 0.06, d);
    float4 out_c = clamp(color + (delta - c.backdrop * delta.a) * k, 0.0, 1.0);
    return float4(min(out_c.rgb, float3(out_c.a)), out_c.a);
}
