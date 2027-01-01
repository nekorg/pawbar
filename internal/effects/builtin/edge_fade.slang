#language slang 2026
import pawbar_v1;

struct Params {
    [Range(0, 128)] float left;
    [Default(12)] [Range(0, 128)] float right;
};

float4 draw(float4 color, Ctx c, Params p) {
    float left = p.left > 0.0 ? smoothstep(0.0, p.left, c.px.x - c.rect.x) : 1.0;
    float right = p.right > 0.0 ? smoothstep(0.0, p.right, c.rect.z - c.px.x) : 1.0;
    return color * min(left, right);
}
