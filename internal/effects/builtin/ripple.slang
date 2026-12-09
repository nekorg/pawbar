#language slang 2026
import pawbar_v1;

// material ink ripple expanding from the click point across the whole module
struct Params {
    [Default(0.28)] [Range(0, 1)] float strength;
    [Default(0.38)] [Range(0.1, 2.0)] float duration;
    float4 tint;
};

[Settle(700)]
struct State {
    [Default(0.5)] float ox;
    [Default(0.5)] float oy;
    float prog;
    float alpha;
    float held;
};

State
update(State s, Ctx c, Params p) {
    float dt = clamp(c.dt, 0.0, 0.05);
    bool press = (c.state & PRESS) != 0u;
    if (press && s.held < 0.5) {
        bool in_x = c.mouse.x >= c.rect.x && c.mouse.x <= c.rect.z;
        bool in_y = c.mouse.y >= c.rect.y && c.mouse.y <= c.rect.w;
        s.ox = in_x ? saturate((c.mouse.x - c.rect.x) / max(1.0, c.rect.z - c.rect.x)) : 0.5;
        s.oy = in_y ? saturate((c.mouse.y - c.rect.y) / max(1.0, c.rect.w - c.rect.y)) : 0.5;
        s.prog = 0.0;
        s.alpha = 1.0;
    }
    s.held = press ? 1.0 : 0.0;
    if (s.alpha > 0.002) {
        s.prog = min(1.0, s.prog + dt / max(0.1, p.duration));
        if (!press) {
            float half_life = s.prog < 1.0 ? 0.24 : 0.09;
            s.alpha *= exp2(-dt / half_life);
            if (s.alpha < 0.004)
                s.alpha = 0.0;
        }
    }
    return s;
}

float4
draw(float4 color, Ctx c, Params p, State s) {
    if (p.strength <= 0.0 || s.alpha <= 0.0)
        return color;
    float2 org = float2(lerp(c.rect.x, c.rect.z, s.ox), lerp(c.rect.y, c.rect.w, s.oy));
    float max_dx = max(org.x - c.rect.x, c.rect.z - org.x);
    float max_dy = max(org.y - c.rect.y, c.rect.w - org.y);
    float R = length(float2(max_dx, max_dy)) + 12.0;
    float e = 1.0 - pow(1.0 - s.prog, 3.0);
    float rad = max(4.0, R * e);
    float disc = 1.0 - smoothstep(rad - 12.0, rad + 2.0, length(c.px - org));
    float3 rgb = p.tint.a > 0.0 ? p.tint.rgb : c.fg.rgb;
    float k = saturate(p.strength * s.alpha * disc);
    return float4(lerp(color.rgb, rgb * color.a, k), color.a);
}
