#language slang 2026
import pawbar_v1;

[Stage("bg")]
struct Params {
    [Color("#7aa2f7")] float4 start;
    [Color("#bb9af7")] float4 end;
    [Default(1)] [Range(0, 1)] float opacity;
    bool vertical;
};

float4 draw(float4 color, Ctx c, Params p) {
    float2 uv = (c.px - c.rect.xy) / max(c.rect.zw - c.rect.xy, float2(1.0));
    float t = saturate(p.vertical ? uv.y : uv.x);
    float4 start = float4(p.start.rgb * p.start.a, p.start.a);
    float4 end = float4(p.end.rgb * p.end.a, p.end.a);
    float4 fill = lerp(start, end, t) * p.opacity;
    return fill + color * (1.0 - fill.a);
}
