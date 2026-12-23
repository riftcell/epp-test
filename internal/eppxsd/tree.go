package eppxsd

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/cB-Sigma/xsd"
)

const (
	xmlnsAttr    = "xmlns"
	maxTreeDepth = 256
)

// errNotWellFormed marks parse failures; the text is kept for Raw only.
var errNotWellFormed = errors.New("not well-formed XML")

// buildTree parses a frame into an xsd.Element tree, keeping source prefixes (for readable
// error paths), the in-scope prefix bindings (for QName values) and line numbers.
// DOCTYPE declarations are refused, so no entity is ever expanded.
func buildTree(data []byte, maxElements int) (*xsd.Element, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = true
	type scope struct {
		el *xsd.Element
		ns map[string]string
		qn string // raw start name, for end-tag matching
	}
	var (
		stack []scope
		root  *xsd.Element
		count int
	)
	base := map[string]string{"xml": "http://www.w3.org/XML/1998/namespace"}
	lookup := func(ns map[string]string, prefix string, attr bool) (string, error) {
		if prefix == "" {
			if attr {
				return "", nil
			}
			return ns[""], nil
		}
		uri, ok := ns[prefix]
		if !ok {
			return "", fmt.Errorf("%w: unbound prefix %q", errNotWellFormed, prefix)
		}
		return uri, nil
	}
	for {
		tok, err := dec.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errNotWellFormed, err)
		}
		line, _ := dec.InputPos()
		switch x := tok.(type) {
		case xml.StartElement:
			if root != nil && len(stack) == 0 {
				return nil, fmt.Errorf("%w: content after the root element", errNotWellFormed)
			}
			if len(stack) >= maxTreeDepth {
				return nil, fmt.Errorf("%w: nesting deeper than %d", errNotWellFormed, maxTreeDepth)
			}
			count++
			if maxElements > 0 && count > maxElements {
				return nil, fmt.Errorf("%w: more than %d elements", errNotWellFormed, maxElements)
			}
			parent := base
			if len(stack) > 0 {
				parent = stack[len(stack)-1].ns
			}
			ns := parent
			copied := false
			for _, a := range x.Attr {
				switch {
				case a.Name.Space == "" && a.Name.Local == xmlnsAttr:
					if !copied {
						ns, copied = cloneNS(parent), true
					}
					ns[""] = a.Value
				case a.Name.Space == xmlnsAttr:
					if !copied {
						ns, copied = cloneNS(parent), true
					}
					ns[a.Name.Local] = a.Value
				}
			}
			uri, err := lookup(ns, x.Name.Space, false)
			if err != nil {
				return nil, err
			}
			e := &xsd.Element{Space: uri, Local: x.Name.Local, Prefix: x.Name.Space, Line: line}
			if copied || len(stack) == 0 {
				e.NS = ns
			} else {
				e.NS = parent
			}
			for _, a := range x.Attr {
				if (a.Name.Space == "" && a.Name.Local == xmlnsAttr) || a.Name.Space == xmlnsAttr {
					continue
				}
				auri, err := lookup(ns, a.Name.Space, true)
				if err != nil {
					return nil, err
				}
				e.Attrs = append(e.Attrs, xsd.Attr{Space: auri, Local: a.Name.Local, Prefix: a.Name.Space, Value: a.Value})
			}
			if len(stack) > 0 {
				p := stack[len(stack)-1].el
				p.Children = append(p.Children, e)
			} else {
				root = e
			}
			stack = append(stack, scope{el: e, ns: ns, qn: qname(x.Name)})
		case xml.EndElement:
			if len(stack) == 0 || stack[len(stack)-1].qn != qname(x.Name) {
				return nil, fmt.Errorf("%w: mismatched end tag </%s>", errNotWellFormed, qname(x.Name))
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].el.Text += string(x)
			} else if len(bytes.TrimSpace(x)) > 0 {
				return nil, fmt.Errorf("%w: text outside the root element", errNotWellFormed)
			}
		case xml.Directive:
			return nil, fmt.Errorf("%w: DOCTYPE and markup declarations are not allowed", errNotWellFormed)
		}
	}
	if root == nil || len(stack) != 0 {
		return nil, fmt.Errorf("%w: unexpected end of document", errNotWellFormed)
	}
	return root, nil
}

func cloneNS(m map[string]string) map[string]string {
	c := make(map[string]string, len(m)+1)
	for k, v := range m {
		c[k] = v
	}
	return c
}

func qname(n xml.Name) string {
	if n.Space == "" {
		return n.Local
	}
	return n.Space + ":" + n.Local
}

// isNotWellFormed reports whether err came from buildTree's parse failures.
func isNotWellFormed(err error) bool { return errors.Is(err, errNotWellFormed) }

// lastSegment returns the local name of the last path segment ("/epp/command/domain:create" -> "create").
func lastSegment(path string) string {
	if i := strings.LastIndex(path, "/"); i >= 0 {
		path = path[i+1:]
	}
	if i := strings.LastIndex(path, ":"); i >= 0 {
		path = path[i+1:]
	}
	if i := strings.IndexByte(path, '['); i >= 0 {
		path = path[:i]
	}
	return path
}
