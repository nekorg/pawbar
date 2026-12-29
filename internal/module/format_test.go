package module

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFormatRenderBasics(t *testing.T) {
	f := MustFormat("{icon} {vol}%")
	got, err := f.Render(P{"icon": "V", "vol": 42})
	if err != nil {
		t.Fatal(err)
	}
	if got != "V 42%" {
		t.Errorf("got %q", got)
	}
}

func TestFormatEscapes(t *testing.T) {
	f := MustFormat("{{{vol}}}")
	got, err := f.Render(P{"vol": 1})
	if err != nil {
		t.Fatal(err)
	}
	if got != "{1}" {
		t.Errorf("got %q, want {1}", got)
	}
}

func TestFormatSpecs(t *testing.T) {
	cases := []struct {
		format string
		data   P
		want   string
	}{
		{"{vol:3}", P{"vol": 5}, "  5"},
		{"{load:.2f}", P{"load": 1.5}, "1.50"},
		{"{name:-4}|", P{"name": "ab"}, "ab  |"},
		{"{n:x}", P{"n": 255}, "ff"},
		{"{vol:.1f}", P{"vol": 68}, "68.0"},
		{"{vol:5.1f}", P{"vol": uint8(68)}, " 68.0"},
		{"{fmt(vol, '.1f')}", P{"vol": 68}, "68.0"},
	}
	for _, c := range cases {
		got, err := MustFormat(c.format).Render(c.data)
		if err != nil {
			t.Errorf("%s: %v", c.format, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s: got %q want %q", c.format, got, c.want)
		}
	}
}

func TestFormatTime(t *testing.T) {
	ts := time.Date(2026, 7, 19, 14, 32, 5, 0, time.UTC)
	got, err := MustFormat("{time:%Y-%m-%d %H:%M}").Render(P{"time": ts})
	if err != nil {
		t.Fatal(err)
	}
	if got != "2026-07-19 14:32" {
		t.Errorf("got %q", got)
	}
}

func TestFormatMissingPlaceholder(t *testing.T) {
	_, err := MustFormat("{nope}").Render(P{})
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("want error naming the placeholder, got %v", err)
	}
}

func TestFormatCompileErrors(t *testing.T) {
	for _, bad := range []string{
		"{unclosed", "dangling}", "{}",
		"{title~0}", "{title~-1}", "{title~x}", "{~}",
	} {
		if _, err := CompileFormat(bad); err == nil {
			t.Errorf("%q should not compile", bad)
		}
	}
}

func TestFormatShrinkParts(t *testing.T) {
	data := P{"icon": ">", "title": "Song", "artists": "Band"}
	cases := []struct {
		format string
		want   []Part
	}{
		{
			// Elastic pieces split out; the rigid text around them
			// coalesces, so the layout sees as few pieces as possible.
			format: "{icon} {title~} • {artists~}",
			want: []Part{
				{Text: "> "},
				{Text: "Song", Shrink: 1},
				{Text: " • "},
				{Text: "Band", Shrink: 1},
			},
		},
		{
			format: "{title~2} {artists~3}",
			want: []Part{
				{Text: "Song", Shrink: 2},
				{Text: " "},
				{Text: "Band", Shrink: 3},
			},
		},
		{
			// No marker means the whole thing is one rigid piece, as before.
			format: "{icon} {title}",
			want:   []Part{{Text: "> Song"}},
		},
		{
			// A spec still applies to an elastic placeholder.
			format: "{title~2:.2s}",
			want:   []Part{{Text: "So", Shrink: 2}},
		},
	}
	for _, c := range cases {
		got, err := MustFormat(c.format).RenderParts(0, data)
		if err != nil {
			t.Errorf("%s: %v", c.format, err)
			continue
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %v\nwant %v", c.format, got, c.want)
		}
	}
}

// Render must stay the concatenation of the parts, so nothing that only
// wants the flat string has to care about shrinking.
func TestFormatShrinkRenderUnchanged(t *testing.T) {
	data := P{"title": "Song", "artists": "Band"}
	plain, err := MustFormat("{title} • {artists}").Render(data)
	if err != nil {
		t.Fatal(err)
	}
	elastic, err := MustFormat("{title~2} • {artists~}").Render(data)
	if err != nil {
		t.Fatal(err)
	}
	if plain != elastic {
		t.Errorf("shrink markers changed the rendered text: %q vs %q", plain, elastic)
	}
}

func TestFormatShrinkPlaceholderNames(t *testing.T) {
	got := MustFormat("{title~2:.60s} {artists~}").Placeholders()
	want := []string{"title", "artists"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestExprShrink(t *testing.T) {
	data := P{"title": "Song", "artists": "Band", "vol": 42}
	cases := []struct {
		name string
		src  string
		want []Part
	}{
		{
			name: "default weight",
			src:  `{shrink(title)} • {artists}`,
			want: []Part{{Text: "Song", Shrink: 1}, {Text: " • Band"}},
		},
		{
			name: "explicit weight",
			src:  `{shrink(title, 2)}/{shrink(artists, 3)}`,
			want: []Part{
				{Text: "Song", Shrink: 2},
				{Text: "/"},
				{Text: "Band", Shrink: 3},
			},
		},
		{
			name: "no shrink call is one rigid part",
			src:  `{title} {vol + 0}%`,
			want: []Part{{Text: "Song 42%"}},
		},
		{
			name: "concatenating after shrink keeps the marks",
			src:  `{shrink(title) + "!"}`,
			want: []Part{{Text: "Song", Shrink: 1}, {Text: "!"}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := MustFormat(c.src).RenderParts(0, data)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("got %v want %v", got, c.want)
			}
			for _, p := range got {
				if strings.Contains(p.Text, "\x00") {
					t.Errorf("part %q leaked a delimiter", p.Text)
				}
			}
		})
	}
}

// rewriting shrink's output destroys the marks; the text must still come
// through as rigid text without leaking control bytes
func TestExprShrinkMangledDegradesToRigid(t *testing.T) {
	got, err := MustFormat(`{shrink(title)[1:]}`).RenderParts(0, P{"title": "Song"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Shrink != 0 {
		t.Errorf("want one rigid part, got %v", got)
	}
	for _, p := range got {
		if strings.Contains(p.Text, "\x00") {
			t.Errorf("part %q leaked a delimiter", p.Text)
		}
	}
}

func TestExprFunctionErrorsFailTheBrace(t *testing.T) {
	for _, bad := range []string{
		`{shrink(title, 0)}`,
		`{shrink(title, -1)}`,
		`{shrink()}`,
		`{shrink(title, 1, 2)}`,
		`{style(title, "nocolour")}`,
		`{fmt(title)}`,
		`{clamp(title, 0, 1)}`,
	} {
		got, err := MustFormat("a " + bad + " b").Render(P{"title": "Song"})
		if err == nil {
			t.Errorf("%q should report an error", bad)
		}
		if got != "a "+failMark+" b" {
			t.Errorf("%q: got %q, want the rest rendered around %s", bad, got, failMark)
		}
	}
}

func TestFormatPlaceholders(t *testing.T) {
	f := MustFormat("{a} {b} {a:3}")
	got := f.Placeholders()
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("got %v", got)
	}
}

func TestTimeGranularity(t *testing.T) {
	cases := []struct {
		format string
		want   time.Duration
	}{
		{"{time:%H:%M:%S}", time.Second},
		{"{time:%H:%M}", time.Minute},
		{"{time:%Y-%m-%d}", 24 * time.Hour},
		{"{time:%H}", time.Hour},
		{"{vol:3} {icon}", 0},
		{"{t:%H:%M} {u:%S}", time.Second},
	}
	for _, c := range cases {
		if got := MustFormat(c.format).TimeGranularity(); got != c.want {
			t.Errorf("%s: got %v want %v", c.format, got, c.want)
		}
	}
}

func TestExprRender(t *testing.T) {
	cases := []struct {
		src  string
		data P
		want string
	}{
		{"{icon} {round(vol)}%", P{"icon": "V", "vol": 41.6}, "V 42%"},
		{"{now / max * 100}", P{"now": 30, "max": 100}, "30"},
		{"{muted ? 'M' : 'V'}", P{"muted": true}, "M"},
		{"{fmt(load, '.1f')}", P{"load": 1.25}, "1.2"},
		{"{fmt(time, '%H')}", P{"time": time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)}, "09"},
		{"{clamp(v, 0, 10)}", P{"v": 42}, "10"},
		{"{title | trimSuffix(' - Firefox') | upper()}", P{"title": "docs - Firefox"}, "DOCS"},
		{"{len(title) > 3 ? title[:3] : title}", P{"title": "pawbar"}, "paw"},
		{"{({a: 1}).a}", P{}, "1"},
		{"{'}' + x}", P{"x": "y"}, "}y"},
		{"{let d = v * 2; d + 1}", P{"v": 4}, "9"},
	}
	for _, c := range cases {
		got, err := MustFormat(c.src).Render(c.data)
		if err != nil {
			t.Errorf("%s: %v", c.src, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s: got %q want %q", c.src, got, c.want)
		}
	}
}

func TestExprCompileErrors(t *testing.T) {
	for _, bad := range []string{"{vol +}", "{ }", "{unknownfn(vol)}", "{ {a: 1}.a }"} {
		if _, err := CompileFormat(bad); err == nil {
			t.Errorf("%q should fail to compile", bad)
		}
	}
	_, err := CompileFormat("{ {a: 1}.a }")
	if err == nil || !strings.Contains(err.Error(), "parentheses") {
		t.Errorf("want the parentheses hint, got %v", err)
	}
}

func TestMissingPlaceholderFailsOnlyItsBrace(t *testing.T) {
	got, err := MustFormat("{a} {b + 1} {c}").Render(P{"a": "x", "c": "z"})
	if err == nil {
		t.Fatal("want an error for the missing placeholder")
	}
	if got != "x "+failMark+" z" {
		t.Errorf("got %q", got)
	}
	got, err = MustFormat("{a} {b}").Render(P{"a": "x"})
	if err == nil || got != "x "+failMark {
		t.Errorf("plain name: got %q err %v", got, err)
	}
}

func TestExprPlaceholdersAndGranularity(t *testing.T) {
	f := MustFormat("{fmt(time, '%H:%M:%S')} {now / max} {let x = 1; x}")
	if got := f.Placeholders(); !slices.Equal(got, []string{"time", "now", "max"}) {
		t.Errorf("placeholders = %v", got)
	}
	if got := f.TimeGranularity(); got != time.Second {
		t.Errorf("granularity = %v", got)
	}
}

func TestExprShrinkSurvivesCase(t *testing.T) {
	for _, src := range []string{`{upper(shrink(title, 2, 'middle'))}`, `{upper(style(shrink(title, 2, 'middle'), 'bold #ffaa00'))}`} {
		got, err := MustFormat(src).RenderParts(0, P{"title": "Song"})
		if err != nil || len(got) != 1 || got[0].Text != "SONG" || got[0].Shrink != 2 || got[0].Elide != ElideMiddle {
			t.Errorf("%s: %+v, %v", src, got, err)
		}
	}
	got, _ := MustFormat(`{upper(style(title, 'bold #ffaa00'))}`).RenderParts(0, P{"title": "Song"})
	if len(got) != 1 || got[0].Style.Fg != "#ffaa00" {
		t.Errorf("style lost: %+v", got)
	}
}

func TestNumberSpecOnOpenText(t *testing.T) {
	for v, want := range map[any]string{"abc": "abc", true: "true", 1.25: "1.2"} {
		if got, err := MustFormat(`{x:.1f}`).Render(P{"x": v}); err != nil || got != want {
			t.Errorf("%v: %q, %v", v, got, err)
		}
	}
}
