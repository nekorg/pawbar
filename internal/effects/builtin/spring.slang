#language slang 2026
import pawbar_v1;

// spring pop of the segment from centre, overshooting into the margin
[Margin(6)]
struct Params {
    [Default(1)] [Range(0, 1)] float amount;
    float4 tint;
};

[Settle(450)]
struct State {
    [Set] [Default(1)] [Range(0, 1)] float target;
    [Set] [Default(1)] [Range(0, 1.5)] float pos;
    [Set] [Default(0)] [Range(-25, 25)] float vel;
};

State
update(State s, Ctx c, Params p) {
    float dt = clamp(c.dt, 0.0, 0.05);
    // omega 24 rad/s, zeta 0.55 -> ~12% overshoot, settles within 450 ms
    float k = 576.0;
    float d = 26.4;
    float h = dt * 0.5;
    for (int i = 0; i < 2; i++) {
        float acc = k * (s.target - s.pos) - d * s.vel;
        s.vel += acc * h;
        s.pos += s.vel * h;
    }
    if (abs(s.target - s.pos) < 0.001 && abs(s.vel) < 0.01) {
        s.pos = s.target;
        s.vel = 0.0;
    }
    return s;
}

float4
draw(float4 color, Ctx c, Params p, State s) {
    if (p.amount <= 0.0 || abs(s.pos - 1.0) < 0.002)
        return color;
    float mid = 0.5 * (c.rect.x + c.rect.z);
    float rect_half = 0.5 * (c.rect.z - c.rect.x);
    float half_w = min(rect_half * max(s.pos, 0.0), rect_half + 6.0);
    float dx = abs(c.px.x - mid);
    if (dx <= rect_half) {
        if (s.pos >= 1.0)
            return color;
        float mask = 1.0 - smoothstep(max(0.0, half_w - 1.5), half_w + 0.5, dx);
        float3 bg = c.bg.rgb * color.a;
        return float4(lerp(color.rgb, lerp(bg, color.rgb, mask), p.amount), color.a);
    }
    if (s.pos <= 1.0)
        return color;
    float mask = 1.0 - smoothstep(max(rect_half, half_w - 1.5), half_w + 0.5, dx);
    float edge_x = clamp(c.px.x, c.rect.x + 1.5, c.rect.z - 1.5);
    float4 chip = p.tint.a > 0.0 ? float4(p.tint.rgb * color.a, color.a) : c.sample(float2(edge_x, c.px.y));
    float k = mask * p.amount;
    return float4(lerp(color.rgb, chip.rgb, k), max(color.a, chip.a * k));
}
