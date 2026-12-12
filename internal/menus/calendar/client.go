package calendar

import (
	"github.com/nekorg/pawbar/internal/menus/calendar/tui"
	"github.com/nekorg/pawbar/pkg/menus"
	"github.com/nekorg/pawbar/pkg/menus/menu"
)

// Spec is the calendar menu: a custom-drawn month view.
func Spec() menu.Spec {
	return menu.Spec{Name: "calendar", Width: 21, Height: 8}
}

func init() {
	menus.Register("calendar", tui.App)
}
