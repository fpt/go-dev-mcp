package dq

import (
	"path/filepath"
	"strings"

	"golang.org/x/net/html"
)

// selector is one parsed simple selector: an optional tag name plus at most
// one qualifier (#id, .class[.class...], or [attr...]).
type selector struct {
	tag string
	// exactly one of the following qualifiers is set (or none, for a bare tag)
	id      string   // glob pattern for the id attribute
	classes []string // glob patterns; every one must match some class
	attr    *attrSelector
}

type attrSelector struct {
	key string // glob pattern when op == "", exact key otherwise
	op  string // "", "=", "*=", "^=", "$="
	val string
}

// parseSelectorList parses a comma-separated selector list. Malformed
// entries are dropped, so they match nothing rather than panicking.
func parseSelectorList(pattern string) []selector {
	var sels []selector
	for _, part := range splitTopLevel(pattern) {
		if s, ok := parseSelector(strings.TrimSpace(part)); ok {
			sels = append(sels, s)
		}
	}
	return sels
}

// splitTopLevel splits on commas that are not inside [...], so attribute
// values may contain commas (e.g. "a[title=a,b]"). Inside brackets, quoted
// values may also contain ']' (e.g. `a[title="x],y"]`).
func splitTopLevel(pattern string) []string {
	var parts []string
	depth, start := 0, 0
	var quote byte
	for i := 0; i < len(pattern); i++ {
		ch := pattern[i]
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'':
			if depth > 0 {
				quote = ch
			}
		case '[':
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, pattern[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, pattern[start:])
}

func parseSelector(s string) (selector, bool) {
	if s == "" {
		return selector{}, false
	}

	// Precedence matches the historical behaviour: '[' first, then '#', then '.'.
	// That keeps "a[href$=.html]" and "div#a.b" (id "a.b") working.
	if i := strings.IndexByte(s, '['); i >= 0 {
		if !strings.HasSuffix(s, "]") {
			return selector{}, false
		}
		attr, ok := parseAttrExpr(s[i+1 : len(s)-1])
		if !ok {
			return selector{}, false
		}
		return selector{tag: s[:i], attr: attr}, validTag(s[:i])
	}

	if i := strings.IndexByte(s, '#'); i >= 0 {
		id := s[i+1:]
		return selector{tag: s[:i], id: id}, id != "" && validTag(s[:i])
	}

	if i := strings.IndexByte(s, '.'); i >= 0 {
		classes := strings.Split(s[i+1:], ".")
		for _, c := range classes {
			if c == "" {
				return selector{}, false
			}
		}
		return selector{tag: s[:i], classes: classes}, validTag(s[:i])
	}

	return selector{tag: s}, validTag(s)
}

func validTag(tag string) bool {
	return !strings.ContainsAny(tag, "#.[] \t\n")
}

// parseAttrExpr parses the inside of [...]. The operator is located at the
// first '=' (optionally preceded by '*', '^' or '$'), so values may contain
// operator characters, e.g. "data-x=a*=b".
func parseAttrExpr(expr string) (*attrSelector, bool) {
	eq := strings.IndexByte(expr, '=')
	if eq < 0 {
		key := strings.TrimSpace(expr)
		return &attrSelector{key: key}, key != ""
	}

	opStart, op := eq, "="
	if eq > 0 && strings.IndexByte("*^$", expr[eq-1]) >= 0 {
		opStart, op = eq-1, expr[eq-1:eq+1]
	}
	key := strings.TrimSpace(expr[:opStart])
	if key == "" {
		return nil, false
	}
	return &attrSelector{key: key, op: op, val: unquote(expr[eq+1:])}, true
}

// unquote strips one pair of matching surrounding quotes, as in a[href="x"].
func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}

func (s selector) match(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	if s.tag != "" && n.Data != s.tag {
		return false
	}
	switch {
	case s.attr != nil:
		return s.attr.match(n)
	case s.id != "":
		return hasID(n, s.id)
	case len(s.classes) > 0:
		for _, c := range s.classes {
			if !hasClass(n, c) {
				return false
			}
		}
		return true
	default:
		return true
	}
}

func (a *attrSelector) match(n *html.Node) bool {
	if a.op == "" {
		return hasAttr(n, a.key)
	}
	for _, attr := range n.Attr {
		if attr.Key != a.key {
			continue
		}
		switch a.op {
		case "=":
			return attr.Val == a.val
		case "*=":
			return strings.Contains(attr.Val, a.val)
		case "^=":
			return strings.HasPrefix(attr.Val, a.val)
		case "$=":
			return strings.HasSuffix(attr.Val, a.val)
		}
	}
	return false
}

func hasID(n *html.Node, pattern string) bool {
	for _, attr := range n.Attr {
		if attr.Key == "id" {
			match, err := filepath.Match(pattern, attr.Val)
			return err == nil && match
		}
	}
	return false
}

func hasClass(n *html.Node, pattern string) bool {
	for _, attr := range n.Attr {
		if attr.Key == "class" {
			for _, class := range strings.Fields(attr.Val) {
				if match, err := filepath.Match(pattern, class); err == nil && match {
					return true
				}
			}
			return false
		}
	}
	return false
}

func hasAttr(n *html.Node, pattern string) bool {
	for _, attr := range n.Attr {
		if match, err := filepath.Match(pattern, attr.Key); err == nil && match {
			return true
		}
	}
	return false
}
