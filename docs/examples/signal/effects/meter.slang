#language slang 2026
import pawbar_v1;

// signal's meter: a hard-edged level bar on the bottom edge over a dark
// track, shown while hovered and for hold seconds after a change. the text
// above is never touched
[Linger(3500)]
struct Params {
    [Default(1.0)] [Range(0, 1)] float strength;
    [Default(4.0)] [Range(1, 8)] float height;
    [Default(4.0)] [Range(0, 32)] float inset_x;
    float4 tint;
    [Color("#26262a")] float4 track;
    [Default(1.5)] [Range(0, 3)] float hold;
};

struct State {
    [Target(60)] [Range(0, 1)] float level;
};

float4
draw(float4 color, Ctx c, Params p, State s) {
    float shown = p.hold > 0.0 ? 1.0 - smoothstep(p.hold, p.hold + 0.3, c.triggered) : 0.0;
    float vis = max(c.hover, shown);
    if (vis <= 0.0 || p.strength <= 0.0 || c.clip <= 0.0)
        return color;
    if (c.rect.w - c.px.y > p.height)
        return color;
    float l = c.rect.x + p.inset_x, r = c.rect.z - p.inset_x;
    if (c.px.x < l || c.px.x > r)
        return color;
    float fill = l + (r - l) * s.level;
    float3 tint = p.tint.a > 0.0 ? p.tint.rgb : c.fg.rgb;
    float on = saturate(fill - c.px.x + 0.5);
    float3 rgb = lerp(p.track.rgb, tint, on);
    float a = p.strength * vis * c.clip;
    return float4(rgb, 1.0) * a + color * (1.0 - a);
}
