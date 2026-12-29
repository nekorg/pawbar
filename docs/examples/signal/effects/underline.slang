#language slang 2026
import pawbar_v1;

// a short bar resting on the bottom edge of the module. hover_only fades it
// in with the pointer, which is per workspace, unlike the hover state
struct Params {
    [Default(2.0)] [Range(0, 8)] float height;
    [Default(6.0)] [Range(0, 32)] float inset_x;
    [Color("@accent")] float4 tint;
    bool hover_only;
};

float4 draw(float4 color, Ctx c, Params p) {
    if (c.rect.w - c.px.y > p.height)
        return color;
    float l = c.rect.x + p.inset_x, r = c.rect.z - p.inset_x;
    float cov = saturate(c.px.x - l + 0.5) * saturate(r - c.px.x + 0.5);
    if (p.hover_only)
        cov *= c.hover;
    float4 src = float4(p.tint.rgb, 1.0) * (p.tint.a * cov);
    return src + color * (1.0 - src.a);
}
