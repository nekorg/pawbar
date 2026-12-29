package config

import "github.com/nekorg/pawbar/internal/module"

// include every configured output because panels share a pipeline.
func (f *File) RequiredEffects() map[string]bool {
	names := make(map[string]bool)
	f.addRequiredEffects(names)
	for _, output := range f.OutputNames() {
		f.For(output).addRequiredEffects(names)
	}
	return names
}

func (f *File) addRequiredEffects(names map[string]bool) {
	add := func(fx *module.Effects, glow bool) {
		if fx == nil {
			return
		}
		for name, spec := range fx.Items {
			if !spec.Off && (name != "glow" || glow) {
				names[name] = true
			}
		}
	}
	addTooltip := func(tip *module.TooltipSpec) {
		if tip != nil && !tip.Clear && tip.Formatter() != nil && tip.Effects != nil && !tip.Effects.Clear {
			add(tip.Effects, false)
		}
	}

	bar, _ := Compile(f)
	add(bar.Settings.Effects, false)
	add(bar.Menus.Effects, true)
	if reveal := bar.Settings.FullscreenReveal; reveal.On && reveal.Val.Effect.Name != "" {
		names[reveal.Val.Effect.Name] = true
	}
	for _, group := range bar.Groups {
		add(group.Effects, false)
		addTooltip(group.Tooltip)
	}
	for _, inst := range bar.Instances() {
		if inst.Err != nil || inst.Table == nil {
			continue
		}
		interactive := inst.Def.HandlesMouse
		for btn, actions := range inst.On {
			interactive = interactive || (btn != HoverState && len(actions) > 0)
		}
		addBlock := func(block module.Block, attached bool) {
			fx := block.Effects
			add(fx, false)
			if interactive {
				if glow := fx.GlowSpec(); glow == nil || !glow.Off {
					names["glow"] = true
				}
			}
			addTooltip(block.Tooltip)
			if !attached {
				return
			}
			for _, name := range inst.Def.AttachedEffects {
				if fx == nil || (!fx.Clear && !fx.Items[name].Off) {
					names[name] = true
				}
			}
		}
		// each enabled effect comes from the base block or from a state
		for _, t := range []*Table{inst.Table, inst.Table.Item()} {
			if t == nil {
				continue
			}
			attached := !inst.Def.Items || t == inst.Table.Item()
			addBlock(t.ResolveBlock(nil), attached)
			for _, state := range t.stateOrder {
				addBlock(t.ResolveBlock([]string{state}), attached)
			}
		}
	}
}
