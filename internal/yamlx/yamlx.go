// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package yamlx is the small layer pawbar's config code walks goccy's yaml
// tree through: node kinds, mapping pairs, positions, and a decode that
// treats null as "leave it alone".
package yamlx

import (
	"errors"
	"iter"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
	"github.com/goccy/go-yaml/token"
)

// Kind is the shape of a node once anchors, aliases and tags are looked
// through.
type Kind int

const (
	Null Kind = iota
	Scalar
	Map
	Seq
)

// Parse reads the first document of data. Aliases are replaced by what
// they point at and merge keys are expanded, so any subtree can be decoded
// on its own. An empty document gives a nil node.
func Parse(data []byte) (ast.Node, error) {
	f, err := parseBytes(data)
	if err != nil {
		return nil, err
	}
	// go-yaml hands a %YAML or %TAG directive over as a document of its own
	docs := f.Docs
	for len(docs) > 0 {
		if _, ok := docs[0].Body.(*ast.DirectiveNode); !ok {
			break
		}
		docs = docs[1:]
	}
	if len(docs) == 0 || docs[0].Body == nil {
		return nil, nil
	}
	r := resolver{anchors: map[string]ast.Node{}}
	return r.node(docs[0].Body), nil
}

type resolver struct{ anchors map[string]ast.Node }

func (r *resolver) node(n ast.Node) ast.Node {
	switch v := n.(type) {
	case *ast.AnchorNode:
		val := r.node(v.Value)
		r.anchors[v.Name.GetToken().Value] = val
		return val
	case *ast.AliasNode:
		if t, ok := r.anchors[v.Value.GetToken().Value]; ok {
			return t
		}
		return v
	case *ast.TagNode:
		v.Value = r.node(v.Value)
		return v
	case *ast.MappingValueNode:
		return r.node(ast.Mapping(v.GetToken(), false, v))
	case *ast.MappingNode:
		for _, mv := range v.Values {
			mv.Value = r.node(mv.Value)
		}
		r.merge(v)
		return v
	case *ast.SequenceNode:
		for i := range v.Values {
			v.Values[i] = r.node(v.Values[i])
		}
		return v
	}
	return n
}

// merge expands `<<` keys in place of the merge: explicit keys win, then
// earlier merge sources. Merged keys are placed at the `<<` so issues about
// them point somewhere in this mapping.
func (r *resolver) merge(m *ast.MappingNode) {
	seen := map[string]bool{}
	merges := false
	for _, mv := range m.Values {
		if _, ok := mv.Key.(*ast.MergeKeyNode); ok {
			merges = true
			continue
		}
		seen[KeyText(mv.Key)] = true
	}
	if !merges {
		return
	}
	out := make([]*ast.MappingValueNode, 0, len(m.Values))
	add := func(src ast.Node, at ast.Node) {
		sm, ok := src.(*ast.MappingNode)
		if !ok {
			return
		}
		for _, mv := range sm.Values {
			k := KeyText(mv.Key)
			if seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, ast.MappingValue(mv.GetToken(), NewString(k, at), mv.Value))
		}
	}
	for _, mv := range m.Values {
		if _, ok := mv.Key.(*ast.MergeKeyNode); !ok {
			out = append(out, mv)
			continue
		}
		if seq, ok := mv.Value.(*ast.SequenceNode); ok {
			for _, src := range seq.Values {
				add(src, mv.Key)
			}
		} else {
			add(mv.Value, mv.Key)
		}
	}
	m.Values = out
}

// unwrap looks through tags.
func unwrap(n ast.Node) ast.Node {
	for {
		t, ok := n.(*ast.TagNode)
		if !ok {
			return n
		}
		n = t.Value
	}
}

// KindOf reports n's shape; nil is Null.
func KindOf(n ast.Node) Kind {
	if n == nil {
		return Null
	}
	switch unwrap(n).(type) {
	case nil, *ast.NullNode:
		return Null
	case *ast.MappingNode, *ast.MappingValueNode:
		return Map
	case *ast.SequenceNode:
		return Seq
	}
	return Scalar
}

// IsNull reports whether n is absent or yaml null.
func IsNull(n ast.Node) bool { return KindOf(n) == Null }

// IsMap reports whether n is a mapping.
func IsMap(n ast.Node) bool { return KindOf(n) == Map }

// IsSeq reports whether n is a sequence.
func IsSeq(n ast.Node) bool { return KindOf(n) == Seq }

// IsScalar reports whether n is a scalar; null counts, as it does in yaml.
func IsScalar(n ast.Node) bool { k := KindOf(n); return k == Scalar || k == Null }

// IsBool reports whether n is a yaml bool.
func IsBool(n ast.Node) bool { _, ok := Bool(n); return ok }

// IsString reports whether n is a string scalar, quoted or not.
func IsString(n ast.Node) bool {
	if t, ok := n.(*ast.TagNode); ok {
		return t.Start.Value == "!!str"
	}
	switch n.(type) {
	case *ast.StringNode, *ast.LiteralNode:
		return true
	}
	return false
}

// Bool returns n's value when it is a yaml bool.
func Bool(n ast.Node) (bool, bool) {
	b, ok := unwrap(n).(*ast.BoolNode)
	if !ok {
		return false, false
	}
	return b.Value, true
}

// Text is a scalar's value as written, unquoted; "" for anything else.
func Text(n ast.Node) string {
	switch v := unwrap(n).(type) {
	case *ast.StringNode:
		return v.Value
	case *ast.LiteralNode:
		return v.Value.Value
	case *ast.NullNode, *ast.MappingNode, *ast.MappingValueNode, *ast.SequenceNode, nil:
		return ""
	case ast.ScalarNode:
		return v.GetToken().Value
	}
	return ""
}

// KeyText is a mapping key's text.
func KeyText(k ast.Node) string {
	if _, ok := k.(*ast.MergeKeyNode); ok {
		return "<<"
	}
	return Text(k)
}

// Pairs walks a mapping's keys and values in order; nothing for anything
// else.
func Pairs(n ast.Node) iter.Seq2[ast.Node, ast.Node] {
	return func(yield func(ast.Node, ast.Node) bool) {
		switch m := unwrap(n).(type) {
		case *ast.MappingNode:
			for _, mv := range m.Values {
				if !yield(mv.Key, mv.Value) {
					return
				}
			}
		case *ast.MappingValueNode:
			yield(m.Key, m.Value)
		}
	}
}

// Len is the number of pairs in a mapping or items in a sequence.
func Len(n ast.Node) int {
	switch v := unwrap(n).(type) {
	case *ast.MappingNode:
		return len(v.Values)
	case *ast.MappingValueNode:
		return 1
	case *ast.SequenceNode:
		return len(v.Values)
	}
	return 0
}

// Items is a sequence's elements; nil for anything else.
func Items(n ast.Node) []ast.Node {
	if s, ok := unwrap(n).(*ast.SequenceNode); ok {
		return s.Values
	}
	return nil
}

// Sub is the value under key in mapping n, or nil.
func Sub(n ast.Node, key string) ast.Node {
	for k, v := range Pairs(n) {
		if KeyText(k) == key {
			return v
		}
	}
	return nil
}

// Pos is where n starts, 1-based; zero for nil.
func Pos(n ast.Node) (line, col int) {
	if n == nil {
		return 0, 0
	}
	tk := n.GetToken()
	if m, ok := n.(*ast.MappingNode); ok && !m.IsFlowStyle && len(m.Values) > 0 {
		tk = nil
		// a block mapping's token is its first colon, and merging may have
		// reordered its keys: take the earliest one
		for _, mv := range m.Values {
			k := mv.Key.GetToken()
			if k == nil || k.Position == nil {
				continue
			}
			if tk == nil || tk.Position == nil || k.Position.Line < tk.Position.Line ||
				(k.Position.Line == tk.Position.Line && k.Position.Column < tk.Position.Column) {
				tk = k
			}
		}
	}
	if tk == nil || tk.Position == nil {
		return 0, 0
	}
	return tk.Position.Line, tk.Position.Column
}

// Decode decodes n into v. Null leaves v as it was, so decoding layer after
// layer onto one value merges them.
func Decode(n ast.Node, v any) error {
	if IsNull(n) {
		return nil
	}
	return yaml.NodeToValue(n, v)
}

// Unmarshal decodes a whole document into v, resolving anchors first.
func Unmarshal(data []byte, v any) error {
	n, err := Parse(data)
	if err != nil {
		return err
	}
	return Decode(n, v)
}

// Message is err without goccy's position prefix and source excerpt, for
// issues that carry their own position.
func Message(err error) string {
	var ye yaml.Error
	if errors.As(err, &ye) {
		return ye.GetMessage()
	}
	msg := err.Error()
	if strings.HasPrefix(msg, "[") {
		if _, rest, ok := strings.Cut(msg, "] "); ok {
			msg = rest
		}
	}
	msg, _, _ = strings.Cut(msg, "\n")
	return msg
}

// SetString replaces a string scalar's value in place.
func SetString(n ast.Node, s string) bool {
	switch v := unwrap(n).(type) {
	case *ast.StringNode:
		v.Value = s
		return true
	case *ast.LiteralNode:
		v.Value.Value = s
		return true
	}
	return false
}

// NewString makes a string scalar placed where at is, for nodes synthesised
// from shorthand.
func NewString(s string, at ast.Node) *ast.StringNode {
	tk := token.New(s, s, posOf(at))
	n := ast.String(tk)
	n.Value = s
	return n
}

// NewMap makes a one-key mapping placed where at is.
func NewMap(key string, val ast.Node, at ast.Node) *ast.MappingNode {
	tk := token.New(":", ":", posOf(at))
	k := NewString(key, at)
	return ast.Mapping(tk, true, ast.MappingValue(tk, k, val))
}

func posOf(at ast.Node) *token.Position {
	line, col := Pos(at)
	return &token.Position{Line: line, Column: col}
}

func parseBytes(data []byte) (*ast.File, error) { return parser.ParseBytes(data, 0) }

// ErrPos is where a yaml library error points, or zeros.
func ErrPos(err error) (line, col int) {
	var ye yaml.Error
	if errors.As(err, &ye) {
		if tk := ye.GetToken(); tk != nil && tk.Position != nil {
			return tk.Position.Line, tk.Position.Column
		}
	}
	return 0, 0
}

// Canonical serialises n's content without positions or styling, so two
// trees compare equal when they would decode the same.
func Canonical(n ast.Node) []byte {
	var b []byte
	var walk func(ast.Node)
	walk = func(n ast.Node) {
		switch KindOf(n) {
		case Null:
			b = append(b, 'n')
		case Scalar:
			if IsString(n) {
				b = append(b, 's')
			} else {
				b = append(b, 'v')
			}
			b = strconv.AppendQuote(b, Text(n))
		case Map:
			b = append(b, '{')
			for k, v := range Pairs(n) {
				b = strconv.AppendQuote(b, KeyText(k))
				b = append(b, ':')
				walk(v)
				b = append(b, ',')
			}
			b = append(b, '}')
		case Seq:
			b = append(b, '[')
			for _, it := range Items(n) {
				walk(it)
				b = append(b, ',')
			}
			b = append(b, ']')
		}
	}
	walk(n)
	return b
}

// Line is Pos's line.
func Line(n ast.Node) int { l, _ := Pos(n); return l }

// Col is Pos's column.
func Col(n ast.Node) int { _, c := Pos(n); return c }

// IsInt reports whether n is an integer scalar.
func IsInt(n ast.Node) bool {
	_, ok := unwrap(n).(*ast.IntegerNode)
	return ok
}

// IsNumber reports whether n is a numeric scalar.
func IsNumber(n ast.Node) bool {
	switch unwrap(n).(type) {
	case *ast.IntegerNode, *ast.FloatNode, *ast.InfinityNode, *ast.NanNode:
		return true
	}
	return false
}

// AsMap is n as a mapping node, or nil.
func AsMap(n ast.Node) *ast.MappingNode {
	m, _ := unwrap(n).(*ast.MappingNode)
	return m
}
