#language slang 2026
import pawbar_v1;

// a crisp rule along the bottom edge of the rect
struct Params {
    [Default(1.0)] [Range(0, 4)] float width;
    [Color("#1c1c1f")] float4 tint;
};

float4 draw(float4 color, Ctx c, Params p) {
    if (c.rect.w - c.px.y > p.width)
        return color;
    float4 src = float4(p.tint.rgb * p.tint.a, p.tint.a);
    return src + color * (1.0 - src.a);
}
