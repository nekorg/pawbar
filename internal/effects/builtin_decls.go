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
	"fade": {
		sha256: "95187d363bf2957382fc09c83a2a84033097ef7505a3a0e8afb5a0593074a35a",
		decl: Decl{
			History: 60,
			Params: []Param{
				{Name: "strength", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 1, Offset: 0},
			},
		},
	},
	"glow": {
		sha256: "94b5d35520332ac77c3931de397e2b8d17d23cc462c3efccddc2515180975c03",
		decl: Decl{
			Params: []Param{
				{Name: "amount", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 1, Offset: 0},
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
	"reveal.beam": {
		sha256: "2f56cbb298ef5cbf05400d801465f68d0d58c354a5634afff73f66358b8f298a",
		decl: Decl{
			Stage: StageFg,
			Params: []Param{
				{Name: "progress", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 1, Offset: 0},
				{Name: "origin", Kind: Float, N: 1, Default: 0.5, Lo: 0, Hi: 1, Offset: 4},
				{Name: "hiding", Kind: Bool, N: 1, Offset: 8},
				{Name: "glow", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 3, Offset: 12},
				{Name: "tint", Kind: Float, N: 4, Color: "@accent", Offset: 16},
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
	"reveal.holo": {
		sha256: "0054d5cc95ccab04ebe4836df68025d082e406142859469e3db948b3747b2e93",
		decl: Decl{
			Stage: StageFg,
			Params: []Param{
				{Name: "progress", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 1, Offset: 0},
				{Name: "origin", Kind: Float, N: 1, Default: 0.5, Lo: 0, Hi: 1, Offset: 4},
				{Name: "hiding", Kind: Bool, N: 1, Offset: 8},
				{Name: "split", Kind: Float, N: 1, Default: 18, Lo: 0, Hi: 48, Offset: 12},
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
