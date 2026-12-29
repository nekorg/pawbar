package powerprofiles

import (
	"github.com/nekorg/pawbar/internal/menus/menu"
)

// Menu builds the power-profile picker. active is the currently active
// profile name; set applies a new one (the caller's own bus connection
// and state subscription keep the bar in sync afterwards).
func profileMenu(active string, set func(profile string) error) *menu.List {
	mk := func(label, profile string) menu.Item {
		return menu.Item{
			Label:   label,
			Toggle:  menu.ToggleRadio,
			Checked: active == profile,
			OnClick: func() { _ = set(profile) },
		}
	}
	return &menu.List{
		Items: []menu.Item{
			mk("Performance", "performance"),
			mk("Balanced", "balanced"),
			mk("Power-saving", "power-saver"),
		},
	}
}
