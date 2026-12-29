package icon

import (
	"bytes"
	"encoding/xml"
	"image"
	"io"
	"strings"
)

// black is foreground. the other three channels carry independent role weights.
const symbolicCSS = `
[data-paw-fill="fg"] { fill:#000 !important }
[data-paw-fill="success"] { fill:#f00 !important }
[data-paw-fill="warning"] { fill:#0f0 !important }
[data-paw-fill="error"] { fill:#00f !important }
[data-paw-fill="none"] { fill:none !important }
[data-paw-stroke="fg"] { stroke:#000 !important }
[data-paw-stroke="success"] { stroke:#f00 !important }
[data-paw-stroke="warning"] { stroke:#0f0 !important }
[data-paw-stroke="error"] { stroke:#00f !important }
[data-paw-stroke="none"] { stroke:none !important }
`

type paints struct{ fill, stroke string }

func (p *paints) set(name, value string) {
	switch name {
	case "fill", "stroke":
		role := "fg"
		if value == "none" {
			role = "none"
		}
		if name == "fill" {
			p.fill = role
		} else {
			p.stroke = role
		}
	}
}

func (p *paints) attributes(attrs []xml.Attr) {
	var style, classes string
	for _, a := range attrs {
		if a.Name.Space != "" {
			continue
		}
		switch a.Name.Local {
		case "style":
			style = a.Value
		case "class":
			classes = a.Value
		default:
			p.set(a.Name.Local, a.Value)
		}
	}
	for field := range strings.SplitSeq(style, ";") {
		k, v, ok := strings.Cut(field, ":")
		if ok {
			p.set(strings.TrimSpace(k), strings.TrimSpace(v))
		}
	}
	var role string
	for _, c := range strings.Fields(classes) {
		switch c {
		case "stroke":
			p.fill, p.stroke = "none", "fg"
		case "transparent-fill":
			p.fill = "none"
		case "foreground-fill":
			p.fill = "fg"
		case "foreground-stroke":
			p.stroke = "fg"
		case "success", "warning", "error":
			role = c
		case "success-fill", "warning-fill", "error-fill":
			p.fill = strings.TrimSuffix(c, "-fill")
		case "success-stroke", "warning-stroke", "error-stroke":
			p.stroke = strings.TrimSuffix(c, "-stroke")
		}
	}
	if role != "" {
		if p.fill == "none" && p.stroke != "none" {
			p.stroke = role
		} else {
			p.fill = role
		}
	}
}

// keep the original xml and stylesheet intact, especially masks and clip paths.
func decodeSymbolic(r io.Reader, w, h int) (image.Image, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	stack := []paints{{"fg", "none"}}
	var out bytes.Buffer
	var prev int64
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.StartElement:
			switch t.Name.Local {
			case "mask", "clipPath", "filter", "pattern", "linearGradient", "radialGradient":
				if err := dec.Skip(); err != nil {
					return nil, err
				}
				continue
			}
			p := stack[len(stack)-1]
			p.attributes(t.Attr)
			stack = append(stack, p)
			switch t.Name.Local {
			case "path", "rect", "circle", "ellipse", "line", "polygon", "polyline":
				pos := dec.InputOffset() - 1
				if data[pos-1] == '/' {
					pos--
				}
				out.Write(data[prev:pos])
				out.WriteString(` data-paw-fill="` + p.fill + `" data-paw-stroke="` + p.stroke + `"`)
				prev = pos
			}
		}
	}
	out.Write(data[prev:])
	return render(out.Bytes(), symbolicCSS, w, h)
}
