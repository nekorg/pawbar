#language slang 2026
import pawbar_v1;

struct Params {
    [Default(3)] [Range(1, 16)] float height;
    [Color("#7aa2f7")] float4 color;
    bool hover_only;
    bool center_out;
};

float4 draw(float4 color, Ctx c, Params p) {
    float coverage = saturate(p.height - (c.rect.w - c.px.y) + 0.5);
    if (p.hover_only) {
        if (p.center_out) {
            float middle = (c.rect.x + c.rect.z) * 0.5;
            float reach = (c.rect.z - c.rect.x) * 0.5 * c.hover;
            coverage *= min(saturate(reach - abs(c.px.x - middle) + 0.5), 2.0 * reach);
        } else {
            coverage *= c.hover;
        }
    }
    float alpha = saturate(coverage * p.color.a * c.clip);
    return float4(p.color.rgb * alpha, alpha) + color * (1.0 - alpha);
}
