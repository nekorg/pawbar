// Command all uses everything there is. internal/plugin tests it, next to its
// python twin.
package main

import (
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	pawbar "github.com/nekorg/pawbar/sdk/go"
)

func main() {
	bar := pawbar.New()
	last, n := "", 0
	var menu *pawbar.Menu
	say := func(format string, args ...any) { last = fmt.Sprintf(format, args...) }

	bar.Init(func(o pawbar.Options) {
		say("init %s %s %d %v %d", o.String("name"), o.String("tint"), o.Int("share"), o.Strings("list"), len(bar.Monitors()))
	})
	bar.OptionsChanged(func(o pawbar.Options) { say("options %v", o.Duration("tick").Milliseconds()) })
	bar.MonitorsChanged(func(m []pawbar.Monitor) { say("monitors %d %v", len(m), m[0].CellWidth) })
	bar.Wake(func() { say("wake") })
	bar.EveryOption("tick", func() { n++ })
	bar.Hover(func(h pawbar.Hover) { say("hover %s %v", h.Item, h.In) })
	bar.Mouse(func(m pawbar.Mouse) { say("mouse %s %s %s %d %d", m.Item, m.Kind, m.Button, m.X, m.Y) })
	bar.Picked(func(id string) { say("picked %s", id) })
	bar.Load(func(id string) []pawbar.Row { return []pawbar.Row{{ID: "deep", Label: "from " + id}} })
	bar.Stop(func() {
		time.Sleep(100 * time.Millisecond)
		os.WriteFile("stopped", nil, 0o644)
	})

	rows := func(first string) []pawbar.Row {
		return []pawbar.Row{
			{ID: "one", Label: first, Toggle: "radio", Checked: true, Icon: &pawbar.Icon{Name: "firefox"}},
			{Separator: true},
			{Label: "sub", Submenu: []pawbar.Row{{ID: "in", Label: "inside", KeepOpen: true}}},
			{ID: "more", Label: "later", Submenu: true},
			{Label: "off", Disabled: true, Glyph: "x"},
		}
	}
	bar.Verb("menu", func(v pawbar.Verb) { menu = v.Menu(rows("first")...) })
	bar.Verb("update", func(pawbar.Verb) { menu.Update(rows("second")...) })
	bar.Verb("shut", func(pawbar.Verb) { menu.Close() })
	bar.Verb("gone", func(pawbar.Verb) { say("gone %v", menu.Closed()) })
	bar.Verb("args", func(v pawbar.Verb) {
		say("args %s %s %s %v %v", strings.Join(v.Args, "+"), v.Button, v.Item, v.Hover, v.Steps)
	})
	bar.Verb("fire", func(pawbar.Verb) {
		bar.Trigger(pawbar.Trigger{Effect: "meter", Item: "a", Set: pawbar.Data{"level": 1}})
	})
	bar.Verb("fail", func(pawbar.Verb) { bar.Error("broken <on> purpose") })
	bar.Verb("slow", func(pawbar.Verb) {
		go func() {
			time.Sleep(50 * time.Millisecond)
			bar.Do(func() { say("slow done") })
		}()
	})
	bar.Verb("print", func(pawbar.Verb) { fmt.Println("stray words") })
	bar.Verb("crash", func(pawbar.Verb) { panic("no handler for this") })
	bar.Verb("draw", func(v pawbar.Verb) {
		v.Draw(10, 4, func(c *pawbar.Canvas) {
			defer bar.Do(func() { say("painted") })
			paint(c)
		})
	})

	bar.Render(func() pawbar.Render {
		return pawbar.Render{Items: []pawbar.Item{{
			ID:      "a",
			Data:    pawbar.Data{"last": last, "n": n, "at": time.Unix(1500, 0), "yes": true},
			States:  []string{"on"},
			Icon:    &pawbar.Icon{Name: "firefox", Cells: 3},
			Effects: pawbar.Effects{"meter": {"level": 0.5}},
		}}}
	})
	if err := bar.Run(); err != nil {
		log.Fatal(err)
	}
}

func paint(c *pawbar.Canvas) {
	c.Raw()
	keys := make(chan byte)
	go func() {
		defer close(keys)
		b := []byte{0}
		for {
			if n, err := c.File().Read(b); n == 0 || err != nil {
				return
			}
			keys <- b[0]
		}
	}()
	for {
		w, h := c.Size()
		pw, _ := c.Pixels()
		fmt.Fprintf(c.File(), "size %dx%d %d %s %d %v.", w, h, pw, c.Theme().Colors["accent"], c.Theme().Padding[3], c.Keyboard())
		c.Ready()
		select {
		case <-c.Changed():
		case <-c.Context().Done():
			return
		case k := <-keys:
			switch k {
			case 'r':
				c.Resize(20, 5)
			case 'p':
				c.Pointer(true)
				c.Focus(true)
			case 'q', 0:
				return
			}
		}
	}
}
