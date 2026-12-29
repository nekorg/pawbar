#language slang 2026
import pawbar_v1;

[History(320)] [Animated]
struct Params {
    [Color("#3dff7a")] float4 phosphor;
    [Color("#c8ff4a")] float4 afterglow;
    [Default(1.0)] [Range(0, 3)] float bloom;
    [Default(0.5)] [Range(0, 1)] float scan;
    [Default(0.12)] [Range(0, 0.5)] float curve;
    [Default(1.0)] [Range(0, 1)] float mono;
    [Default(1.0)] [Range(0, 2)] float magnet;
    [Default(0.025)] [Range(0, 0.3)] float flicker;
    [Default(6.0)] [Range(0, 32)] float bezel;
    [Default(16.0)] [Range(0, 64)] float radius;
};

struct State {
    [Range(0, 4)] float boot;
    [Range(0, 8)] float held;
    float deg;
};

static const float TAU = 6.2831853;

State
update(State s, Ctx c, Params p) {
    float dt = clamp(c.dt, 0.0, 0.05);
    s.boot = min(4.0, s.boot + dt);
    if ((c.state & PRESS) != 0u) {
        s.held = min(8.0, s.held + dt);
    } else {
        if (s.held > 0.6)
            s.deg = 1.0;
        s.held = 0.0;
    }
    s.deg *= exp2(-dt / 0.32);
    if (s.deg < 0.002)
        s.deg = 0.0;
    return s;
}

float lum(float3 v) { return dot(v, float3(0.2126, 0.7152, 0.0722)); }

float hash(float2 q) { return frac(sin(dot(q, float2(12.9898, 78.233))) * 43758.5453); }

float3 hue(float h) {
    return saturate(abs(frac(h + float3(0.0, 2.0 / 3.0, 1.0 / 3.0)) * 6.0 - 3.0) - 1.0);
}

float sd_rbox(float2 q, float2 half, float r) {
    r = min(r, min(half.x, half.y));
    float2 d = abs(q) - (half - float2(r));
    return length(max(d, 0.0)) + min(max(d.x, d.y), 0.0) - r;
}

float2 rot(float2 v, float a) {
    float s = sin(a), k = cos(a);
    return float2(k * v.x - s * v.y, s * v.x + k * v.y);
}

float hist(Ctx c, float2 q) {
    return lum(c.history(q).rgb);
}

float pair(Ctx c, float x, float ty, float oy, float h) {
    float r0 = max(1.0, 2.0 * ty) + 0.5;
    float r1 = min(2.0 * ty + 1.0, h - 1.0) + 0.5;
    return 0.5 * (lum(c.sample(float2(x, oy + r0)).rgb) + lum(c.sample(float2(x, oy + r1)).rgb));
}

float2 energy(Ctx c, float2 q) {
    q = clamp(q, float2(0.5), c.size - float2(0.5));
    float now = lum(c.sample(q).rgb);
    float oy = c.s.origin.y;
    float rows = float(c.st.image_rows);
    float h = float(c.st.height);
    float u = clamp((q.y - oy) * 0.5, 0.5, rows - 0.5) - 0.5;
    float ty0 = floor(u);
    float ty1 = min(ty0 + 1.0, rows - 1.0);
    float lo = lerp(pair(c, q.x, ty0, oy, h), pair(c, q.x, ty1, oy, h), u - ty0);
    float d = lum(c.history(q).rgb) - lo;
    return float2(now, smoothstep(0.02, 0.08, d) * d * 0.94);
}

float4
draw(float4 color, Ctx c, Params p, State s) {
    float2 sz = c.size;
    float2 C = sz * 0.5;
    float2 px = c.px;

    float d_case = sd_rbox(px - C, C - float2(0.5), p.radius);
    float a_case = smoothstep(0.75, -0.75, d_case);
    if (a_case <= 0.0)
        return float4(0.0);

    float2 half = max(C - float2(p.bezel), float2(4.0));
    float2 n = (px - C) / half;
    float2 q = n;
    q.y *= 1.0 + p.curve * n.x * n.x;
    q.x *= 1.0 + p.curve * 0.04 * n.y * n.y;
    float d_glass = sd_rbox(q * half, half, p.radius * 0.6);
    float a_glass = smoothstep(1.0, -1.0, d_glass);

    float3 plastic = lerp(float3(0.060, 0.058, 0.052), float3(0.13, 0.125, 0.11), saturate(1.0 - px.y / sz.y));
    plastic *= 1.0 - 0.5 * smoothstep(6.0, 0.0, d_glass);
    if (a_glass <= 0.0)
        return float4(plastic * a_case, a_case);

    float2 sp = C + q * half;

    float t = s.boot;
    float expo = 1.0;
    float open = 1.0;
    float line = 0.0;
    if (t < 1.8) {
        float la = smoothstep(0.05, 0.38, t);
        float lb = smoothstep(0.38, 0.72, t);
        float lw = max(2.0, half.x * la);
        float lh = max(1.2, half.y * lb);
        float dx = abs(px.x - C.x), dy = abs(px.y - C.y);
        open = smoothstep(lh + 1.0, lh - 1.0, dy) * smoothstep(lw + 2.0, lw - 2.0, dx);
        line = (1.0 - lb) * exp(-dy * dy / 3.0) * smoothstep(lw + 6.0, lw - 6.0, dx) * smoothstep(0.02, 0.1, t);
        expo = 1.0 + 3.0 * (1.0 - lb) * la + 0.7 * exp(-max(0.0, t - 0.72) * 4.0);
    }

    float2 dm = sp - c.mouse;
    float R = sz.y * 1.4;
    float mag = c.hover * p.magnet * exp(-dot(dm, dm) / (R * R));
    if (mag > 0.002)
        sp = c.mouse + rot(dm, mag * 0.9);

    float charge = smoothstep(0.15, 0.8, s.held);
    float w = s.deg;
    sp.x += sin(c.time * 57.0 + px.y * 0.21 + px.x * 0.013) * (w * 14.0 + charge * 1.2);
    sp.y += cos(c.time * 43.0 + px.x * 0.031) * (w * 4.0 + charge * 0.6);

    float2 conv = float2(mag * 5.0 + w * 6.0 + 0.6 * abs(n.x), 0.0);
    float2 er = energy(c, sp - conv);
    float2 eg = energy(c, sp);
    float2 eb = energy(c, sp + conv);

    float3 rgb;
    if (p.mono > 0.5) {
        float3 now = p.phosphor.rgb * float3(er.x, eg.x, eb.x);
        float3 glow = p.afterglow.rgb * float3(er.y, eg.y, eb.y);
        float hot = smoothstep(0.7, 1.0, eg.x);
        rgb = now + glow + float3(0.75, 1.0, 0.8) * hot * 0.35;
    } else {
        rgb = float3(er.x + er.y, eg.x + eg.y, eb.x + eb.y) * c.sample(clamp(sp, float2(0.5), sz - float2(0.5))).rgb;
    }

    float b = 0.0;
    [unroll] for (int ring = 0; ring < 3; ring++) {
        float r = 4.0 + float(ring * ring) * 2.5 + float(ring) * 2.5;
        float wgt = exp(-float(ring * ring) * 0.6);
        [unroll] for (int k = 0; k < 8; k++) {
            float a = (float(k) + 0.5 * float(ring)) * (TAU / 8.0);
            b += wgt * hist(c, sp + float2(cos(a), sin(a) * 0.6) * r);
        }
    }
    b *= 0.33;
    rgb += p.phosphor.rgb * b * 0.11 * p.bloom;

    float period = max(2.0, floor(sz.y / 22.0));
    float sl = 0.5 + 0.5 * cos(TAU * px.y / period);
    float L = lum(rgb);
    rgb *= lerp(1.0, 0.5 + 0.5 * sl, p.scan * (1.0 - 0.6 * saturate(L)));
    uint col = uint(px.x) % 3u;
    float3 grille = col == 0u ? float3(1.0, 0.88, 0.88) : (col == 1u ? float3(0.88, 1.0, 0.88) : float3(0.88, 0.88, 1.0));
    rgb *= lerp(float3(1.0), grille, 0.35);

    if (mag > 0.002) {
        float ang = atan2(dm.y, dm.x) / TAU;
        rgb = lerp(rgb, hue(ang + c.time * 0.15) * (L * 1.6 + 0.04), saturate(mag * 0.85));
    }
    if (w > 0.002) {
        float3 wash = hue(px.x / sz.x * 2.0 - c.time * 1.7 + px.y * 0.01);
        rgb = lerp(rgb, wash * (lum(rgb) * 1.8 + 0.15 * w), saturate(w * 0.9));
        rgb += w * w * 0.35;
    }
    if (charge > 0.0)
        rgb *= 1.0 + charge * 0.15 * sin(c.time * TAU * 50.0);

    float3 glass = float3(0.004, 0.016, 0.008);
    float vig = 1.0 - 0.45 * pow(abs(n.x), 8.0) - 0.3 * n.y * n.y;
    rgb = (glass + rgb * expo) * vig;
    rgb *= 1.0 - p.flicker * hash(float2(floor(c.time * 30.0), 1.7));
    rgb *= 1.0 + 0.035 * sin(n.x * 4.7 - c.time * 0.9);
    rgb += (hash(px + frac(c.time) * 97.0) - 0.5) * 0.022;
    rgb += float3(0.07, 0.08, 0.075) * exp(-pow((n.y + 0.78) / 0.22, 2.0)) * (1.0 - 0.6 * abs(n.x));

    rgb = rgb * open + p.phosphor.rgb * line * 2.5 + float3(line);
    rgb = max(rgb, float3(0.0));

    float3 outc = lerp(plastic, rgb, a_glass);
    return float4(outc * a_case, a_case);
}
