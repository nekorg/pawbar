// Command cores shows how busy the cpu is, with a menu drawn by hand.
package main

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	pawbar "github.com/nekorg/pawbar/sdk/go"
)

// the graph, in cells
const width, height = 60, 8

type stats struct {
	hist  []float64
	cores []float64
}

func main() {
	bar := pawbar.New()
	now := stats{hist: make([]float64, width)}
	var last [][]int

	sample := func() {
		next, err := readStat()
		if err != nil {
			bar.Error(err.Error())
			return
		}
		if last != nil {
			busy := compare(last, next)
			now = stats{hist: append(slices.Clone(now.hist[1:]), busy[0]), cores: busy[1:]}
		}
		last = next
	}
	bar.Init(func(pawbar.Options) { sample() })
	bar.Every(time.Second, sample)

	bar.Render(func() pawbar.Render {
		return pawbar.Render{Data: pawbar.Data{"pct": int(now.hist[width-1]*100 + 0.5)}}
	})

	bar.Verb("graph", func(v pawbar.Verb) {
		v.Draw(width, height+2+(runtime.NumCPU()+3)/4, func(c *pawbar.Canvas) {
			paint(c, func() (s stats) {
				bar.Do(func() { s = now })
				return s
			})
		})
	})

	if err := bar.Run(); err != nil {
		log.Fatal(err)
	}
}

func readStat() (out [][]int, err error) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	for sc := bufio.NewScanner(f); sc.Scan(); {
		words := strings.Fields(sc.Text())
		if len(words) < 9 || !strings.HasPrefix(words[0], "cpu") {
			continue
		}
		row := make([]int, 8)
		for i := range row {
			row[i], _ = strconv.Atoi(words[i+1])
		}
		out = append(out, row)
	}
	return out, nil
}

func compare(last, next [][]int) []float64 {
	busy := make([]float64, min(len(last), len(next)))
	for i := range busy {
		all, idle := 0, 0
		for j := range next[i] {
			d := next[i][j] - last[i][j]
			all += d
			if j == 3 || j == 4 {
				idle += d
			}
		}
		busy[i] = 1 - float64(idle)/float64(max(all, 1))
	}
	return busy
}

var keys = regexp.MustCompile(`\x1b\[<\d+|\x1b\[[IO]|\x1b\[[\d;]*[A-Za-z~]|\x1b|[^\x1b]`)

func paint(c *pawbar.Canvas, get func() stats) {
	if err := c.Raw(); err != nil {
		log.Print(err)
		return
	}
	fmt.Fprint(c.File(), "\x1b[?1004h\x1b[?1003h\x1b[?1016h") // tell us about focus and the pointer
	quit := make(chan struct{})
	go func() {
		defer close(quit)
		inside, buf := false, make([]byte, 4096)
		for {
			n, err := c.File().Read(buf)
			if err != nil {
				return
			}
			for _, k := range keys.FindAllString(string(buf[:n]), -1) {
				switch {
				case k == "\x1b", k == "q":
					return
				case k == "\x1b[I", k == "\x1b[O":
					c.Focus(k == "\x1b[I")
				case strings.HasPrefix(k, "\x1b[<"):
					button, _ := strconv.Atoi(k[3:])
					if in := button&256 == 0; in != inside {
						inside = in
						c.Pointer(in)
					}
				}
			}
		}
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		draw(c, get())
		c.Ready()
		select {
		case <-tick.C:
		case <-c.Changed():
		case <-quit:
			return
		case <-c.Context().Done():
			return
		}
	}
}

func rgb(hex string, layer int) string {
	n, _ := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	return fmt.Sprintf("\x1b[%d;2;%d;%d;%dm", layer, n>>16&255, n>>8&255, n&255)
}

func or(s ...string) string {
	i := slices.IndexFunc(s, func(s string) bool { return s != "" })
	return s[i]
}

func draw(c *pawbar.Canvas, s stats) {
	t := c.Theme()
	top, left := t.Padding[0], t.Padding[3]
	fg, bg := or(t.Fg, "#ffffff"), or(t.Bg, "#000000")
	hot, dim := rgb(or(t.Colors["accent"], fg), 38), rgb(or(t.Disabled.Fg, fg), 38)
	var out []string
	for r := range height { // eighths of a cell, from the bottom up
		line := hot
		for _, v := range s.hist {
			line += string([]rune(" ▁▂▃▄▅▆▇█")[max(0, min(8, int(v*height*8+0.5)-(height-1-r)*8))])
		}
		out = append(out, line)
	}
	out = append(out, dim+fmt.Sprintf("%-*snow", width-3, "a minute ago"), "")
	for i, v := range s.cores {
		n := int(v*10 + 0.5)
		core := fmt.Sprintf("%s%2d %s%s%s%s", dim, i, hot, strings.Repeat("━", n), dim, strings.Repeat("─", 10-n))
		if i%4 == 0 {
			out = append(out, core)
		} else {
			out[len(out)-1] += " " + core
		}
	}
	var b strings.Builder
	b.WriteString("\x1b[?2026h\x1b[?25l" + rgb(bg, 48) + "\x1b[2J")
	for i, line := range out {
		fmt.Fprintf(&b, "\x1b[%d;%dH%s\x1b[K", top+1+i, left+1, line)
	}
	b.WriteString("\x1b[?2026l")
	fmt.Fprint(c.File(), b.String())
}
