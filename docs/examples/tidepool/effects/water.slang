#language slang 2026
import pawbar_v1;

[Pixels] [Animated]
struct Params {
    [Default(2.6)] [Range(0.5, 3.2)] float speed;
    [Default(0.993)] [Range(0.9, 0.9999)] float damping;
    [Default(1.0)] [Range(0, 4)] float wake;
    [Default(1.0)] [Range(0, 4)] float stones;
    [Default(0.6)] [Range(0, 4)] float splash;
    [Default(0.12)] [Range(0, 2)] float rain;
    [Default(28.0)] [Range(0, 120)] float refraction;
    [Default(1.0)] [Range(0, 3)] float caustics;
    [Default(-1.0)] [Range(-1, 64)] float radius;
    [Color("#0b3d4f")] float4 deep;
    [Color("#7fe7ff")] float4 light;
    [Default(0.3)] [Range(0, 0.5)] float viscosity;
    [Default(0)] [Range(0, 400)] float debug;
};

struct State {
    [Range(-64, 4096)] float2 pm;
    float seen;
    float held;
    float drop;
    [Range(-64, 4096)] float2 dp;
    [Range(0, 0.1)] float acc;
    float step;
    [Range(0, 64)] float rk;
    float rain;
};

static const float STEP = 1.0 / 60.0;

static const float SX = 5.0;
static const float SY = 4.0;

State
update(State s, Ctx c, Params p) {
    // pixels() runs a frame behind on this state: what it just stepped on is spent
    if (s.step > 0.5) {
        s.drop = 0.0;
        s.rain = 0.0;
        s.pm = c.mouse;
    }
    if (s.seen < 0.5)
        s.pm = c.mouse;

    bool press = (c.state & PRESS) != 0u;
    if (press && s.held < 0.5) {
        s.drop = 1.0;
        s.dp = c.mouse;
    }
    s.held = press ? 1.0 : 0.0;

    float rk = fmod(floor(c.time * max(p.rain, 1e-3)), 64.0);
    if (p.rain > 0.0 && s.seen > 0.5 && abs(rk - s.rk) > 0.5)
        s.rain = 1.0;
    s.rk = rk;

    // fixed rate sim, otherwise pointer motion speeds kitty's frames and the waves with them
    s.acc += clamp(c.dt, 0.0, 0.05);
    s.step = 0.0;
    if (s.acc >= STEP) {
        s.step = 1.0;
        s.acc = min(s.acc - STEP, STEP);
    }
    s.seen = 1.0;
    return s;
}

float h_at(Ctx c, float2 q) {
    float2 lo = float2(0.5, c.s.origin.y + 1.0);
    float2 hi = float2(c.size.x - 0.5, c.s.origin.y + float(c.st.image_rows) * 2.0 - 1.0);
    return c.pixels(clamp(q, lo, hi)).r * 2.0 - 1.0;
}

float hash(float2 q) { return frac(sin(dot(q, float2(12.9898, 78.233))) * 43758.5453); }

float seg_dist(float2 q, float2 a, float2 b) {
    float2 ab = b - a;
    float t = saturate(dot(q - a, ab) / max(dot(ab, ab), 1e-4));
    return length(q - a - ab * t);
}

bool on_bar(Ctx c, float2 m) {
    return m.x >= 0.0 && m.y >= 0.0 && m.x < c.size.x && m.y < c.size.y;
}

float4
pixels(float4 prev, Ctx c, Params p, State s) {
    float2 q = c.px;
    float3 W = float3(0.299, 0.587, 0.114);
    float lum_now = (dot(c.sample(q - float2(2.0, 0.0)).rgb, W) + dot(c.sample(q).rgb, W) + dot(c.sample(q + float2(2.0, 0.0)).rgb, W)) / 3.0;
    if (s.seen < 0.5)
        return float4(0.5, 0.5, lum_now, 1.0);
    if (s.step < 0.5)
        return prev;
    float hc = h_at(c, q);
    float hp = prev.g * 2.0 - 1.0;
    float hl = h_at(c, q - float2(SX, 0.0));
    float hr = h_at(c, q + float2(SX, 0.0));
    float hu = h_at(c, q - float2(0.0, SY));
    float hd = h_at(c, q + float2(0.0, SY));
    float ax = (p.speed / SX) * (p.speed / SX);
    float ay = (p.speed / SY) * (p.speed / SY);
    float hn = 2.0 * hc - hp + ax * (hl + hr - 2.0 * hc) + ay * (hu + hd - 2.0 * hc);
    float near = 0.25 * (h_at(c, q - float2(1.0, 0.0)) + h_at(c, q + float2(1.0, 0.0)) + h_at(c, q - float2(0.0, 2.0)) + h_at(c, q + float2(0.0, 2.0)));
    hn += p.viscosity * (near - hc);
    hn *= p.damping;

    if (on_bar(c, c.mouse) && on_bar(c, s.pm)) {
        float v = max(length(c.mouse - s.pm) - 0.5, 0.0);
        float d = seg_dist(q, s.pm, c.mouse);
        hn -= p.wake * 0.045 * min(v, 40.0) / 40.0 * exp(-d * d / 60.0);
    }
    if (s.drop > 0.5) {
        float2 dd = q - s.dp;
        hn -= p.stones * 0.9 * exp(-dot(dd, dd) / 140.0);
    }

    float lum_was = prev.b;
    if (abs(lum_now - lum_was) > 0.04)
        hn -= p.splash * 0.12 * (lum_now - lum_was);

    if (s.rain > 0.5) {
        float2 rp = float2(hash(float2(s.rk, 3.1)) * c.size.x, c.s.origin.y + hash(float2(s.rk, 7.7)) * float(c.st.image_rows) * 2.0);
        float2 dd = q - rp;
        hn -= 0.35 * exp(-dot(dd, dd) / 40.0);
    }

    hn = clamp(hn, -1.0, 1.0);
    return float4(hn * 0.5 + 0.5, hc * 0.5 + 0.5, lum_now, 1.0);
}

float sd_rbox(float2 q, float2 half, float r) {
    r = min(r, min(half.x, half.y));
    float2 d = abs(q) - (half - float2(r));
    return length(max(d, 0.0)) + min(max(d.x, d.y), 0.0) - r;
}

float4
draw(float4 color, Ctx c, Params p, State s) {
    float2 px = c.px;
    float2 C = c.size * 0.5;
    float rad = p.radius < 0.0 ? C.y : p.radius;
    float dcase = sd_rbox(px - C, C - float2(0.5), rad);
    float a = smoothstep(0.75, -0.75, dcase);
    if (a <= 0.0)
        return float4(0.0);

    float h = h_at(c, px);
    if (p.debug > 0.0) {
        float4 raw = c.pixels(px);
        return float4(saturate(0.5 + h * p.debug), saturate(0.5 - h * p.debug), raw.b, 1.0);
    }
    float gx = (h_at(c, px + float2(2.0, 0.0)) - h_at(c, px - float2(2.0, 0.0))) * 0.25;
    float gy = (h_at(c, px + float2(0.0, 2.0)) - h_at(c, px - float2(0.0, 2.0))) * 0.25;
    float lap = h_at(c, px + float2(SX, 0.0)) + h_at(c, px - float2(SX, 0.0))
              + h_at(c, px + float2(0.0, SY)) + h_at(c, px - float2(0.0, SY)) - 4.0 * h;

    float2 off = float2(gx, gy) * p.refraction * 8.0;
    float2 sp = clamp(px + off, float2(0.5), c.size - float2(0.5));
    float4 under = c.sample(sp) + (color - c.sample(px));

    float depth = saturate(px.y / c.size.y);
    float3 water = lerp(p.light.rgb * 0.22, p.deep.rgb, depth);
    float3 rgb = under.rgb + water * 0.35;

    float caus = smoothstep(0.004, 0.06, -lap) * p.caustics;
    rgb += p.light.rgb * caus * 0.5;

    float3 n = normalize(float3(-gx * 30.0, -gy * 30.0, 1.0));
    float3 L = normalize(float3(-0.35, -0.8, 0.5));
    float3 r = reflect(-L, n);
    float spec = pow(saturate(r.z), 60.0);
    rgb += float3(1.0) * spec * 0.6 * saturate(length(float2(gx, gy)) * 40.0);

    float edge = smoothstep(4.0, 0.0, -dcase);
    rgb += p.light.rgb * edge * 0.35 * (0.6 + 0.4 * (1.0 - depth));
    rgb += float3(0.6, 0.85, 1.0) * exp(-pow((px.y - c.size.y * 0.12) / (c.size.y * 0.08), 2.0)) * 0.06;

    return float4(rgb * a, a);
}
