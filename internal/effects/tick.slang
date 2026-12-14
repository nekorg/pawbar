#language slang 2026
// draws nothing anyone reads: kitty redraws every step while this group is on
import kitty_custom_shader_types;

public float4
fragment_main(float4 color, KittyTextures t, KittyCustomShaderData d) {
    return float4(0.0);
}
