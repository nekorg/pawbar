// Command pomodoro is a work and rest timer.
package main

import (
	"fmt"
	"log"
	"strconv"
	"time"

	pawbar "github.com/nekorg/pawbar/sdk/go"
)

func main() {
	var work, left time.Duration
	running := false

	bar := pawbar.New()

	bar.Init(func(o pawbar.Options) {
		work = o.Duration("work")
		left = work
	})

	bar.Every(time.Second, func() {
		if running && left > 0 {
			left -= time.Second
		}
	})

	bar.Verb("toggle", func(v pawbar.Verb) { running = !running })

	bar.Verb("menu", func(v pawbar.Verb) {
		v.Menu(
			pawbar.Row{ID: "reset", Label: "Start over"},
			pawbar.Row{ID: "25", Label: "25 minutes", Toggle: "radio", Checked: work == 25*time.Minute},
			pawbar.Row{ID: "50", Label: "50 minutes", Toggle: "radio", Checked: work == 50*time.Minute},
		)
	})

	bar.Picked(func(id string) {
		if n, err := strconv.Atoi(id); err == nil {
			work = time.Duration(n) * time.Minute
		}
		left = work
	})

	bar.Render(func() pawbar.Render {
		s := int(left.Seconds())
		r := pawbar.Render{Data: pawbar.Data{"left": fmt.Sprintf("%02d:%02d", s/60, s%60)}}
		if running {
			r.States = []string{"running"}
		}
		return r
	})

	if err := bar.Run(); err != nil {
		log.Fatal(err)
	}
}
