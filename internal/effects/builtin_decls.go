package effects

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
)

type staticBuiltin struct {
	sha256 string
	decl   Decl
}

// pre-baked declarations for unmodified shipped builtins, verified against
// slangc reflection by TestBuiltinDeclsAndFastParserMatchReflect.
var staticBuiltins = map[string]staticBuiltin{
	"edge_fade": {
		sha256: "8282a8bfec6c6cb81a98348b324726b2c0d244a8bac0bb66f95c3b9d7e14bf6f",
		decl: Decl{
			Params: []Param{
				{Name: "left", Kind: Float, N: 1, Lo: 0, Hi: 128, Offset: 0},
				{Name: "right", Kind: Float, N: 1, Default: 12, Lo: 0, Hi: 128, Offset: 4},
			},
		},
	},
	"fade": {
		sha256: "ab28f2a435cf5b209f380730b18559ce541180feab84ab7337c9e3069470ce30",
		decl: Decl{
			History: 60,
			Params: []Param{
				{Name: "strength", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 1, Offset: 0},
			},
		},
	},
	"flash": {
		sha256: "b2a9c6e5c3e912985de427f92287a5affe3c35edd00c058062159d0adb45588e",
		decl: Decl{
			Trigger: 1000,
			Params: []Param{
				{Name: "strength", Kind: Float, N: 1, Default: 0.4, Lo: 0, Hi: 1, Offset: 0},
				{Name: "duration", Kind: Float, N: 1, Default: 0.3, Lo: 0.05, Hi: 1, Offset: 4},
				{Name: "tint", Kind: Float, N: 4, Color: "#ffffff", Offset: 8},
			},
		},
	},
	"glow": {
		sha256: "236078b2313cd1b062eff996025b977ddb3e00c1c8f37cd3186a0f766abb3b40",
		decl: Decl{
			Params: []Param{
				{Name: "amount", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 1, Offset: 0},
				{Name: "tint", Kind: Float, N: 4, Offset: 4},
			},
		},
	},
	"gradient": {
		sha256: "0fc4c2edad98b2512215ecd40819313236df8a3b1582d5aac275251a4292d186",
		decl: Decl{
			Stage: StageBg,
			Params: []Param{
				{Name: "start", Kind: Float, N: 4, Color: "#7aa2f7", Offset: 0},
				{Name: "end", Kind: Float, N: 4, Color: "#bb9af7", Offset: 16},
				{Name: "opacity", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 1, Offset: 32},
				{Name: "vertical", Kind: Bool, N: 1, Offset: 36},
			},
		},
	},
	"indicator": {
		sha256: "34a47c9e178552c218260c309f98fb55cbdfbd6fccd2ce9c2b0083cc7e4cc0b1",
		decl: Decl{
			Stage:     StageBg,
			UsesRects: true,
			Params: []Param{
				{Name: "radius", Kind: Float, N: 1, Default: -1, Lo: -1, Hi: 64, Offset: 0},
				{Name: "inset_x", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 24, Offset: 4},
				{Name: "inset_y", Kind: Float, N: 1, Default: 4, Lo: 0, Hi: 24, Offset: 8},
				{Name: "opacity", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 1, Offset: 12},
				{Name: "fill", Kind: Float, N: 4, Color: "#89b4fa", Offset: 16},
				{Name: "hover_fill", Kind: Float, N: 4, Offset: 32},
				{Name: "border", Kind: Float, N: 4, Offset: 48},
				{Name: "border_width", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 8, Offset: 64},
			},
		},
	},
	"loading_stripes": {
		sha256: "4b8a4a062607b5eb20e0f5d1ee091a8ed3a0aa0d4c79838dd1fbb1ebfc87f674",
		decl: Decl{
			Animated: true,
			Params: []Param{
				{Name: "spacing", Kind: Float, N: 1, Default: 12, Lo: 4, Hi: 64, Offset: 0},
				{Name: "speed", Kind: Float, N: 1, Default: 1, Lo: 0.1, Hi: 5, Offset: 4},
				{Name: "strength", Kind: Float, N: 1, Default: 0.22, Lo: 0, Hi: 1, Offset: 8},
				{Name: "tint", Kind: Float, N: 4, Color: "#ffffff", Offset: 12},
			},
		},
	},
	"meter": {
		sha256: "9d103e206504739630ed50df89dd357736be1cf82e408c4f9253f816da27864f",
		decl: Decl{
			Linger: 3500,
			Params: []Param{
				{Name: "strength", Kind: Float, N: 1, Default: 0.15, Lo: 0, Hi: 1, Offset: 0},
				{Name: "tint", Kind: Float, N: 4, Offset: 4},
				{Name: "hold", Kind: Float, N: 1, Default: 1.5, Lo: 0, Hi: 3, Offset: 20},
			},
			State: []StateField{
				{Name: "level", N: 1, Mode: Target, Half: 60, Default: 0, Lo: 0, Hi: 1, Slot: 0},
			},
		},
	},
	"outline": {
		sha256: "dec4cd088f571a9fc0b4e18bc3acadbcd8ca6e5dbd9609afb437d2fe3b7c012c",
		decl: Decl{
			Params: []Param{
				{Name: "width", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 8, Offset: 0},
				{Name: "radius", Kind: Float, N: 1, Default: 4, Lo: 0, Hi: 64, Offset: 4},
				{Name: "inset", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 24, Offset: 8},
				{Name: "color", Kind: Float, N: 4, Color: "#7aa2f7", Offset: 12},
				{Name: "hover_only", Kind: Bool, N: 1, Offset: 28},
			},
		},
	},
	"pill": {
		sha256: "928fa18a096c570dd24f47b87c78a105fb4c18a4c0504c82d77c151ee49170dc",
		decl: Decl{
			Stage:   StageBg,
			HasMask: true,
			Params: []Param{
				{Name: "radius", Kind: Float, N: 1, Default: -1, Lo: -1, Hi: 64, Offset: 0},
				{Name: "inset_x", Kind: Float, N: 1, Default: 0, Lo: 0, Hi: 24, Offset: 4},
				{Name: "inset_y", Kind: Float, N: 1, Default: 3, Lo: 0, Hi: 24, Offset: 8},
				{Name: "opacity", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 1, Offset: 12},
				{Name: "fill", Kind: Float, N: 4, Color: "#24273a", Offset: 16},
				{Name: "hover_fill", Kind: Float, N: 4, Offset: 32},
				{Name: "border", Kind: Float, N: 4, Offset: 48},
				{Name: "border_width", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 8, Offset: 64},
			},
		},
	},
	"pulse": {
		sha256: "285fbb3f7f8a1787f21e66a853f97f0cab086dd399f25506b4f0a36d939c755b",
		decl: Decl{
			Animated: true,
			Params: []Param{
				{Name: "strength", Kind: Float, N: 1, Default: 0.3, Lo: 0, Hi: 1, Offset: 0},
				{Name: "speed", Kind: Float, N: 1, Default: 1, Lo: 0.1, Hi: 5, Offset: 4},
				{Name: "tint", Kind: Float, N: 4, Color: "#7aa2f7", Offset: 8},
			},
		},
	},
	"reveal.drop": {
		sha256: "8be71bf6ce47747ae3f801463cad0c94fb045c4a41cd8ec230bda12fcf16b86f",
		decl: Decl{
			Stage: StageFg,
			Params: []Param{
				{Name: "progress", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 1, Offset: 0},
				{Name: "origin", Kind: Float, N: 1, Default: 0.5, Lo: 0, Hi: 1, Offset: 4},
				{Name: "hiding", Kind: Bool, N: 1, Offset: 8},
				{Name: "spread", Kind: Float, N: 1, Default: 0.45, Lo: 0, Hi: 0.8, Offset: 12},
				{Name: "tint", Kind: Float, N: 4, Color: "@accent", Offset: 16},
			},
		},
	},
	"reveal.slide": {
		sha256: "9ffac91fd2b3ce9cfe66ea77f51e48dddf68407d9e2421a51e9f3551b73684bd",
		decl: Decl{
			Stage: StageFg,
			Params: []Param{
				{Name: "progress", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 1, Offset: 0},
				{Name: "origin", Kind: Float, N: 1, Default: 0.5, Lo: 0, Hi: 1, Offset: 4},
				{Name: "hiding", Kind: Bool, N: 1, Offset: 8},
				{Name: "tint", Kind: Float, N: 4, Color: "@accent", Offset: 12},
			},
		},
	},
	"ripple": {
		sha256: "bf150c9d8787fb717a63b92b77f6a6cbbec8042d471848de3ad477832bc1ec77",
		decl: Decl{
			Update: true,
			Settle: 700,
			Params: []Param{
				{Name: "strength", Kind: Float, N: 1, Default: 0.28, Lo: 0, Hi: 1, Offset: 0},
				{Name: "duration", Kind: Float, N: 1, Default: 0.38, Lo: 0.1, Hi: 2, Offset: 4},
				{Name: "tint", Kind: Float, N: 4, Offset: 8},
			},
			State: []StateField{
				{Name: "ox", N: 1, Default: 0.5, Lo: 0, Hi: 1, Slot: 0},
				{Name: "oy", N: 1, Default: 0.5, Lo: 0, Hi: 1, Slot: 1},
				{Name: "prog", N: 1, Default: 0, Lo: 0, Hi: 1, Slot: 2},
				{Name: "alpha", N: 1, Default: 0, Lo: 0, Hi: 1, Slot: 3},
				{Name: "held", N: 1, Default: 0, Lo: 0, Hi: 1, Slot: 4},
			},
		},
	},
	"segment": {
		sha256: "ac6a03f7a7b8071638174bf60dd4b8555cc7d9623b9ed8f821a165a06ec4587e",
		decl: Decl{
			Stage:   StageBg,
			HasMask: true,
			Params: []Param{
				{Name: "slant", Kind: Float, N: 1, Default: 10, Lo: -32, Hi: 32, Offset: 0},
				{Name: "radius", Kind: Float, N: 1, Default: 4, Lo: 0, Hi: 32, Offset: 4},
				{Name: "inset_x", Kind: Float, N: 1, Default: 0, Lo: 0, Hi: 24, Offset: 8},
				{Name: "inset_y", Kind: Float, N: 1, Default: 3, Lo: 0, Hi: 24, Offset: 12},
				{Name: "opacity", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 1, Offset: 16},
				{Name: "fill", Kind: Float, N: 4, Color: "#24273a", Offset: 20},
				{Name: "hover_fill", Kind: Float, N: 4, Offset: 36},
				{Name: "border", Kind: Float, N: 4, Offset: 52},
				{Name: "border_width", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 8, Offset: 68},
			},
		},
	},
	"shimmer": {
		sha256: "1a0094385f45c84611fbb8ca4dc9217c3b9bb816d4c179ff076ba31fd4577de7",
		decl: Decl{
			Animated: true,
			Params: []Param{
				{Name: "strength", Kind: Float, N: 1, Default: 0.28, Lo: 0, Hi: 1, Offset: 0},
				{Name: "speed", Kind: Float, N: 1, Default: 0.35, Lo: 0.05, Hi: 4, Offset: 4},
				{Name: "width", Kind: Float, N: 1, Default: 0.22, Lo: 0.04, Hi: 1, Offset: 8},
				{Name: "tilt", Kind: Float, N: 1, Default: 0.45, Lo: -2, Hi: 2, Offset: 12},
				{Name: "hover_only", Kind: Float, N: 1, Default: 0, Lo: 0, Hi: 1, Offset: 16},
				{Name: "tint", Kind: Float, N: 4, Color: "#ffffff", Offset: 20},
			},
		},
	},
	"spring": {
		sha256: "4c9496715f7cd7e0b9f325d21d2857f3a66e0b930cb3586f39d11a179cbbe5cc",
		decl: Decl{
			Margin: 6,
			Update: true,
			Settle: 450,
			Params: []Param{
				{Name: "amount", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 1, Offset: 0},
				{Name: "tint", Kind: Float, N: 4, Offset: 4},
			},
			State: []StateField{
				{Name: "target", N: 1, Mode: SetOnce, Default: 1, Lo: 0, Hi: 1, Slot: 0},
				{Name: "pos", N: 1, Mode: SetOnce, Default: 1, Lo: 0, Hi: 1.5, Slot: 1},
				{Name: "vel", N: 1, Mode: SetOnce, Default: 0, Lo: -25, Hi: 25, Slot: 2},
			},
		},
	},
	"status_dot": {
		sha256: "c47d4521b3c30e4d6fd37d3ed03b3bac78e9f1f3025cb30c8851b79bb9a633e4",
		decl: Decl{
			Params: []Param{
				{Name: "size", Kind: Float, N: 1, Default: 5, Lo: 2, Hi: 24, Offset: 0},
				{Name: "inset", Kind: Float, N: 1, Default: 2, Lo: 0, Hi: 24, Offset: 4},
				{Name: "x", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 1, Offset: 8},
				{Name: "y", Kind: Float, N: 1, Lo: 0, Hi: 1, Offset: 12},
				{Name: "color", Kind: Float, N: 4, Color: "#9ece6a", Offset: 16},
			},
		},
	},
	"underline": {
		sha256: "7f7e9d601e77b762b60d6d2ffe3226bc9e95d531310e5a6a43a2643346bceb7d",
		decl: Decl{
			Params: []Param{
				{Name: "height", Kind: Float, N: 1, Default: 3, Lo: 1, Hi: 16, Offset: 0},
				{Name: "color", Kind: Float, N: 4, Color: "#7aa2f7", Offset: 4},
				{Name: "hover_only", Kind: Bool, N: 1, Offset: 20},
				{Name: "center_out", Kind: Bool, N: 1, Offset: 24},
			},
		},
	},
}

func builtinDecl(name string, src []byte) (Decl, bool) {
	sb, ok := staticBuiltins[name]
	if !ok {
		return Decl{}, false
	}
	sum := sha256.Sum256(src)
	if hex.EncodeToString(sum[:]) != sb.sha256 {
		return Decl{}, false
	}
	d := sb.decl
	d.Params = slices.Clone(d.Params)
	d.State = slices.Clone(d.State)
	return d, true
}

// BuiltinDecls returns the shipped builtins' declarations, by name.
func BuiltinDecls() map[string]Decl {
	out := make(map[string]Decl, len(staticBuiltins))
	for name, sb := range staticBuiltins {
		out[name] = sb.decl
	}
	return out
}
