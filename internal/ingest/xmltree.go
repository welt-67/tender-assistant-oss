package ingest

import (
	"encoding/xml"
	"io"
	"strings"
)

type node struct {
	name     string
	attrs    map[string]string
	text     string
	children []*node
}

func parseTree(r io.Reader) (*node, error) {
	dec := xml.NewDecoder(r)
	dec.Strict = false
	var stack []*node
	var root *node
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &node{name: t.Name.Local}
			for _, a := range t.Attr {
				if n.attrs == nil {
					n.attrs = map[string]string{}
				}
				n.attrs[a.Name.Local] = a.Value
			}
			if len(stack) > 0 {
				p := stack[len(stack)-1]
				p.children = append(p.children, n)
			} else if root == nil {
				root = n
			}
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text += string(t)
			}
		}
	}
	if root == nil {
		return nil, io.ErrUnexpectedEOF
	}
	return root, nil
}

func (n *node) all(path ...string) []*node {
	if n == nil {
		return nil
	}
	cur := []*node{n}
	for _, name := range path {
		var next []*node
		for _, c := range cur {
			for _, ch := range c.children {
				if ch.name == name {
					next = append(next, ch)
				}
			}
		}
		cur = next
	}
	return cur
}

func (n *node) first(path ...string) *node {
	if r := n.all(path...); len(r) > 0 {
		return r[0]
	}
	return nil
}

func (n *node) str(path ...string) string {
	if f := n.first(path...); f != nil {
		return strings.TrimSpace(f.text)
	}
	return ""
}

func (n *node) paragraphs(path ...string) string {
	f := n.first(path...)
	if f == nil {
		return ""
	}
	var parts []string
	for _, p := range f.all("P") {
		if s := strings.TrimSpace(p.text); s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) == 0 {
		return strings.TrimSpace(f.text)
	}
	return strings.Join(parts, "\n")
}
