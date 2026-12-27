// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package pawbar

import (
	"bufio"
	"encoding/json"
	"io"
	"slices"
	"testing"
	"time"
)

// talk runs a plugin with the test as its pawbar.
type talk struct {
	t    *testing.T
	in   *io.PipeWriter
	out  *bufio.Scanner
	done chan error
}

func start(t *testing.T, b *Bar, options string) *talk {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	c := &talk{t, inW, bufio.NewScanner(outR), make(chan error, 1)}
	go func() {
		c.done <- b.serve(inR, outW)
		outW.Close()
	}()
	t.Cleanup(func() { inW.Close(); outR.Close() })
	c.say(`{"type":"init","protocol":1,"options":` + options + `,"monitors":[{"name":"a","width":1,"height":1,"scale":1},{"name":"b","width":1,"height":1,"scale":1}]}`)
	return c
}

func (c *talk) say(line string) {
	c.t.Helper()
	if _, err := io.WriteString(c.in, line+"\n"); err != nil {
		c.t.Fatal(err)
	}
}

func (c *talk) hear(want string) {
	c.t.Helper()
	timer := time.AfterFunc(5*time.Second, func() { c.in.CloseWithError(io.ErrClosedPipe) })
	defer timer.Stop()
	if !c.out.Scan() {
		c.t.Fatalf("nothing, not %s", want)
	}
	if got := c.out.Text(); got != want {
		c.t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestRenderEach(t *testing.T) {
	b := New()
	on := "a"
	b.RenderEach(func(m Monitor) Render {
		if m.Name != on {
			return Render{}
		}
		return Render{Data: Data{"x": m.Name}}
	})
	b.Verb("next-one", func(Verb) { on = "b" })
	c := start(t, b, `{}`)
	c.hear(`{"type":"render","data":{"x":"a"},"monitor":"a"}`)
	c.hear(`{"type":"render","monitor":"b"}`)
	c.say(`{"type":"verb","name":"next-one","args":[]}`)
	c.hear(`{"type":"render","monitor":"a"}`)
	c.hear(`{"type":"render","data":{"x":"b"},"monitor":"b"}`)
	c.in.Close()
	if err := <-c.done; err != nil {
		t.Error(err)
	}
}

func TestShown(t *testing.T) {
	// no data is a module that is hidden, empty data is one to show
	b := New()
	b.Render(func() Render { return Render{Data: Data{}} })
	start(t, b, `{}`).hear(`{"type":"render","data":{}}`)
}

func TestUnknown(t *testing.T) {
	b := New()
	n := 0
	b.Render(func() Render { return Render{Data: Data{"n": n}} })
	b.Wake(func() { n++ })
	c := start(t, b, `{}`)
	c.hear(`{"type":"render","data":{"n":0}}`)
	c.say(`{"type":"from the future","x":1}`)
	c.say(`no json`)
	c.say(`{"type":"wake","new":true}`)
	c.hear(`{"type":"render","data":{"n":1}}`)
}

func TestSlowTicks(t *testing.T) {
	b := New()
	n := 0
	b.Render(func() Render { return Render{} })
	b.Every(time.Millisecond, func() { n++; time.Sleep(20 * time.Millisecond) })
	c := start(t, b, `{}`)
	c.hear(`{"type":"render"}`)
	time.Sleep(200 * time.Millisecond)
	c.in.Close()
	<-c.done
	if n > 12 {
		t.Errorf("%d ticks piled up", n)
	}
}

func TestOptions(t *testing.T) {
	var o Options
	if err := json.Unmarshal([]byte(`{"d":1.5,"n":3,"b":true,"s":"x","l":["a","b"]}`), &o); err != nil {
		t.Fatal(err)
	}
	if o.Duration("d") != 1500*time.Millisecond || o.Int("n") != 3 || o.Float("d") != 1.5 || !o.Bool("b") ||
		o.String("s") != "x" || !slices.Equal(o.Strings("l"), []string{"a", "b"}) {
		t.Errorf("%v", o)
	}
}

func TestOpenCheck(t *testing.T) {
	b := New()
	b.Verb("x", func(v Verb) {
		if !v.Menu(Row{ID: "a"}).Closed() {
			t.Error("a menu without a verb that opens one")
		}
	})
	c := start(t, b, `{}`)
	c.say(`{"type":"verb","name":"x","args":[]}`)
	c.hear(`{"type":"error","text":"Menu: the verb \"x\" needs menu: true in plugin.yaml"}`)
}
