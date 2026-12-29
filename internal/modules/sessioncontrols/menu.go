package sessioncontrols

import (
	"fmt"
	"os"

	"github.com/godbus/dbus/v5"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/menus/menu"
)

// sessionMenu builds the session-controls menu (reboot, poweroff, suspend,
// logout). Actions go through logind on the system bus; the connection
// lives for the menu's lifetime.
func sessionMenu() *menu.List {
	conn, obj, err := connect()
	if err != nil {
		logging.Log.Error().Msgf("session menu: %v", err)
		return &menu.List{Items: []menu.Item{
			{Label: "logind unavailable", Disabled: true},
		}}
	}

	call := func(fn func(dbus.BusObject)) func() {
		return func() { fn(obj) }
	}
	return &menu.List{
		Items: []menu.Item{
			{Glyph: "󰜉", Label: "Reboot", OnClick: call(reboot)},
			{Glyph: "", Label: "Poweroff", OnClick: call(poweroff)},
			{Glyph: "󰤄", Label: "Suspend", OnClick: call(suspend)},
			{Glyph: "󰍃", Label: "Logout", OnClick: func() { terminateSession(conn, obj) }},
		},
		OnClose: func() { _ = conn.Close() },
	}
}

func connect() (*dbus.Conn, dbus.BusObject, error) {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to connect system bus: %w", err)
	}
	obj := conn.Object(
		"org.freedesktop.login1",
		"/org/freedesktop/login1",
	)
	return conn, obj, nil
}

func reboot(obj dbus.BusObject) {
	logCall(obj.Call("org.freedesktop.login1.Manager.Reboot", 0, true))
}

func poweroff(obj dbus.BusObject) {
	logCall(obj.Call("org.freedesktop.login1.Manager.PowerOff", 0, true))
}

func suspend(obj dbus.BusObject) {
	logCall(obj.Call("org.freedesktop.login1.Manager.Suspend", 0, true))
}

func terminateSession(conn *dbus.Conn, obj dbus.BusObject) {
	path, err := ownSession(obj)
	if err != nil {
		logging.Log.Error().Msgf("logout: %v", err)
		return
	}
	logCall(conn.Object("org.freedesktop.login1", path).Call("org.freedesktop.login1.Session.Terminate", 0))
}

// ownSession asks logind for the session. a systemd user service has no
// XDG_SESSION_ID, "auto" gets the user's graphical session there.
func ownSession(obj dbus.BusObject) (dbus.ObjectPath, error) {
	id := os.Getenv("XDG_SESSION_ID")
	if id == "" {
		id = "auto"
	}
	var path dbus.ObjectPath
	if err := obj.Call("org.freedesktop.login1.Manager.GetSession", 0, id).Store(&path); err != nil {
		return "", fmt.Errorf("session %q: %w", id, err)
	}
	return path, nil
}

func logCall(call *dbus.Call) {
	if call.Err != nil {
		logging.Log.Error().Msgf("session menu: %v", call.Err)
	}
}
