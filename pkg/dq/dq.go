// Document Query - A simple HTML Document query library
package dq

import (
	"fmt"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// Node Matcher
// Traverse the HTML node tree and match nodes based on the provided matcher.
// The structure of matcher is preserved in the tree.
// Traverse will visit nodes in the tree only once.
//
// This pkg doesn't provide a full CSS selector or jQuery selector.
//
// Selector
// ,: match multiple elements e.g. "div,span"
// []: match attribute e.g. "div[id]"
// [=]: match attribute value e.g. "div[role=note]"
// [*=]: match attribute contains e.g. "a[href*=#module-]"
// [^=]: match attribute prefix e.g. "a[href^=/3/library/]"
// [$=]: match attribute suffix e.g. "a[href$=.html]"
// #: match id e.g. "div#id"
// .: match class e.g. "div.class"; "div.a.b" requires both classes
//
// Each selector has an optional tag plus at most one qualifier. Id, class
// and bare attribute-name patterns are globs (filepath.Match). Attribute
// values may contain ',', '=' and operator characters, and may be quoted.
// Malformed selectors (e.g. "div[" or "#") match nothing.
//
// RecursiveNodeMatcher matches chains of selectors with CSS combinators, such
// as "ul > li > ol > li" or "div.main pre"; see its doc comment.
//
// Traverse semantics for NodeMatcher: a matcher fires on the first node
// along each root-to-leaf path that matches it, after which it is replaced
// by its sub-matchers for that node's subtree. Each matcher's handler is
// called at most once per node, in document order.

type Matcher interface {
	Match(n *html.Node) bool
	Handler(n *html.Node)
	SubMatchers() []Matcher
}

type MatchFunc func(*html.Node) bool

type MatchHandlerFunc func(*html.Node)

type NodeMatcher struct {
	matchFunc   MatchFunc
	handler     MatchHandlerFunc
	subMatchers []Matcher
}

func NewNodeMatcher(
	matchFunc MatchFunc,
	handler MatchHandlerFunc,
	children ...Matcher,
) *NodeMatcher {
	return &NodeMatcher{
		matchFunc:   matchFunc,
		handler:     handler,
		subMatchers: children,
	}
}

func (m *NodeMatcher) Match(n *html.Node) bool {
	if m.matchFunc != nil {
		return m.matchFunc(n)
	}
	return false
}

func (m *NodeMatcher) Handler(n *html.Node) {
	if m.handler != nil {
		m.handler(n)
	}
}

func (m *NodeMatcher) SubMatchers() []Matcher {
	return m.subMatchers
}

func Traverse(n *html.Node, ms []Matcher) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			var subMatchers []Matcher

			for _, m := range ms {
				if rm, ok := m.(*RecursiveNodeMatcher); ok {
					subMatchers = mergeUniqueMatchers(subMatchers, rm.advance(c)...)
					continue
				}
				if m.Match(c) {
					m.Handler(c)

					subMatchers = mergeUniqueMatchers(subMatchers, m.SubMatchers()...)
				} else {
					subMatchers = mergeUniqueMatchers(subMatchers, m)
				}
			}

			if len(subMatchers) == 0 {
				continue
			}

			// Traverse the child nodes of the current node
			Traverse(c, subMatchers)
		}
	}
}

func mergeUniqueMatchers(ma []Matcher, mb ...Matcher) []Matcher {
	seen := make(map[Matcher]bool)
	for _, m := range ma {
		seen[m] = true
	}
	for _, m := range mb {
		if !seen[m] {
			ma = append(ma, m)
			seen[m] = true
		}
	}
	return ma
}

// NewMatchFunc compiles a comma-separated selector list into a MatchFunc.
// The pattern is parsed once; malformed selectors match nothing.
func NewMatchFunc(pattern string) MatchFunc {
	sels := parseSelectorList(pattern)

	return func(n *html.Node) bool {
		for _, s := range sels {
			if s.match(n) {
				return true
			}
		}
		return false
	}
}

// HasChild reports whether any direct child element matches the selector.
func HasChild(n *html.Node, pattern string) bool {
	matchFn := NewMatchFunc(pattern)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && matchFn(c) {
			return true
		}
	}
	return false
}

// FindOne returns the first element in the subtree matching the selector,
// or nil if none is found. Searches the entire subtree depth-first.
func FindOne(root *html.Node, selector string) *html.Node {
	matchFn := NewMatchFunc(selector)
	return findOneRecursive(root, matchFn)
}

func findOneRecursive(n *html.Node, matchFn MatchFunc) *html.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && matchFn(c) {
			return c
		}
		if found := findOneRecursive(c, matchFn); found != nil {
			return found
		}
	}
	return nil
}

// FindAll returns all elements in the subtree matching the selector.
// Searches the entire subtree depth-first.
func FindAll(root *html.Node, selector string) []*html.Node {
	matchFn := NewMatchFunc(selector)
	var results []*html.Node
	findAllRecursive(root, matchFn, &results)
	return results
}

func findAllRecursive(n *html.Node, matchFn MatchFunc, results *[]*html.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && matchFn(c) {
			*results = append(*results, c)
		}
		findAllRecursive(c, matchFn, results)
	}
}

// FindDirectChild returns the first direct child element matching the selector,
// or nil if none is found. Only checks immediate children, not deeper descendants.
func FindDirectChild(n *html.Node, selector string) *html.Node {
	matchFn := NewMatchFunc(selector)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && matchFn(c) {
			return c
		}
	}
	return nil
}

// GetAttr returns the value of the named attribute, or "" if not found.
func GetAttr(n *html.Node, key string) string {
	for _, attr := range n.Attr {
		if attr.Key == key {
			return strings.TrimSpace(attr.Val)
		}
	}
	return ""
}

// GetHref is a convenience shorthand for GetAttr(n, "href").
func GetHref(n *html.Node) string {
	return GetAttr(n, "href")
}

// NodeFilter returns true to include a child node, false to skip it.
type NodeFilter func(n *html.Node) bool

// DefaultNodeFilter skips anchor elements with aria-label attributes
// (headerlink anchors commonly found on documentation sites).
func DefaultNodeFilter(n *html.Node) bool {
	if n.Type == html.ElementNode && n.Data == "a" && hasAttr(n, "aria-label") {
		return false
	}
	return true
}

// InnerText extracts text content from a node using the default filter.
func InnerText(n *html.Node, recurse bool) string {
	return InnerTextWithFilter(n, recurse, DefaultNodeFilter)
}

// InnerTextWithFilter extracts text content from a node, skipping child nodes
// for which filter returns false. When recurse is true, element children are
// recursively processed and surrounded by spaces.
func InnerTextWithFilter(n *html.Node, recurse bool, filter NodeFilter) string {
	var text string
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && !filter(c) {
			continue
		}

		if c.Type == html.TextNode {
			text += strings.TrimSpace(c.Data)
		}

		if recurse && c.Type == html.ElementNode {
			text += fmt.Sprintf(" %s ", InnerTextWithFilter(c, recurse, filter))
		}
	}
	return strings.TrimSpace(text)
}

// RawInnerText returns the untrimmed text content of n, skipping headerlink
// anchors (<a aria-label=...>). With recurse false only n's direct text
// children are included.
func RawInnerText(n *html.Node, recurse bool) string {
	if n.Type == html.TextNode {
		return n.Data
	}

	var text strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "a" && hasAttr(c, "aria-label") {
			continue
		}
		if !recurse && c.Type != html.TextNode {
			continue
		}
		text.WriteString(RawInnerText(c, recurse))
	}
	return text.String()
}

// RecursiveNodeMatcher matches a chain of simple selectors joined by CSS
// combinators: "A > B" requires B to be a direct child of A, and "A B"
// allows B to be any descendant of A. The handler fires on a node that
// matches the last step when its ancestors satisfy the earlier steps, as in
// CSS. A leading ">" (e.g. "> li") anchors the first step to the direct
// children of the node passed to Traverse. A malformed pattern (empty, or
// with a dangling or doubled ">") matches nothing.
//
// When recursive is false the handler fires only on outermost matches: once
// it has fired on a node, the chain is not searched again below that node
// (only the child matchers are). When recursive is true every matching node
// fires, including ones nested inside an earlier match.
//
// After each firing, the child matchers become active for that node's
// subtree. Within one Traverse the handler fires at most once per node.
type RecursiveNodeMatcher struct {
	spec *recursiveSpec
	// For the node being visited, step j may match when:
	//   child[j] is a child combinator and parentDone[j], or
	//   child[j] is a descendant combinator and ancestorDone[j].
	// parentDone[j]: the parent completed steps 0..j-1 (for j == 0: the
	// parent is the Traverse root). ancestorDone[j]: some proper ancestor did.
	parentDone   []bool
	ancestorDone []bool
}

type recursiveSpec struct {
	steps       []MatchFunc
	child       []bool // child[j]: the combinator before step j is ">"
	handler     MatchHandlerFunc
	recursive   bool
	subMatchers []Matcher
}

// NewRecursiveNodeMatcher creates a new recursive matcher
// pattern: CSS-style chain like "ul > li > ol > li" or "ul li ol li"
// handler: function to call when the full pattern matches
// recursive: if true, nested matches inside an earlier match also fire
// children: additional matchers to apply below each match
func NewRecursiveNodeMatcher(
	pattern string,
	handler MatchHandlerFunc,
	recursive bool,
	children ...Matcher,
) *RecursiveNodeMatcher {
	spec := &recursiveSpec{
		handler:     handler,
		recursive:   recursive,
		subMatchers: children,
	}
	if sels, child, ok := parseChain(pattern); ok {
		for _, sel := range sels {
			spec.steps = append(spec.steps, NewMatchFunc(sel))
		}
		spec.child = child
	}

	n := len(spec.steps)
	m := &RecursiveNodeMatcher{spec: spec, parentDone: make([]bool, n), ancestorDone: make([]bool, n)}
	if n > 0 {
		m.parentDone[0], m.ancestorDone[0] = true, true
	}
	return m
}

// parseChain splits a pattern into simple selectors and the combinator
// before each one. Whitespace and '>' inside [...] belong to the selector.
func parseChain(pattern string) (sels []string, child []bool, ok bool) {
	var cur strings.Builder
	depth := 0
	pendingChild := false
	flush := func() {
		if cur.Len() > 0 {
			sels = append(sels, cur.String())
			child = append(child, pendingChild)
			cur.Reset()
			pendingChild = false
		}
	}
	for i := 0; i < len(pattern); i++ {
		ch := pattern[i]
		switch {
		case depth > 0:
			if ch == ']' {
				depth--
			}
			cur.WriteByte(ch)
		case ch == '[':
			depth++
			cur.WriteByte(ch)
		case ch == '>':
			flush()
			if pendingChild {
				return nil, nil, false // "a > > b"
			}
			pendingChild = true
		case ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r':
			flush()
		default:
			cur.WriteByte(ch)
		}
	}
	flush()
	if pendingChild || len(sels) == 0 { // trailing ">" or empty
		return nil, nil, false
	}
	return sels, child, true
}

// can reports whether step j may match the node being visited.
func (m *RecursiveNodeMatcher) can(j int) bool {
	if m.spec.child[j] {
		return m.parentDone[j]
	}
	return m.ancestorDone[j]
}

// completes reports whether n matches the final step in the current state.
func (m *RecursiveNodeMatcher) completes(n *html.Node) bool {
	last := len(m.spec.steps) - 1
	return last >= 0 && m.can(last) && m.spec.steps[last](n)
}

// Match reports whether n matches any step it is currently eligible for.
func (m *RecursiveNodeMatcher) Match(n *html.Node) bool {
	for j := range m.spec.steps {
		if m.can(j) && m.spec.steps[j](n) {
			return true
		}
	}
	return false
}

// Handler calls the handler if n completes the chain.
func (m *RecursiveNodeMatcher) Handler(n *html.Node) {
	if m.completes(n) && m.spec.handler != nil {
		m.spec.handler(n)
	}
}

// SubMatchers returns the child matchers that become active below a match.
// Traverse does not use it: the next state depends on the node, see advance.
func (m *RecursiveNodeMatcher) SubMatchers() []Matcher {
	return m.spec.subMatchers
}

// advance visits n and returns the matchers active for n's children.
func (m *RecursiveNodeMatcher) advance(n *html.Node) []Matcher {
	steps := len(m.spec.steps)
	if steps == 0 {
		return nil
	}

	// done[j]: n completes steps 0..j.
	parentDone := make([]bool, steps)
	ancestorDone := make([]bool, steps)
	ancestorDone[0] = m.ancestorDone[0] // step 0 under " " stays eligible everywhere
	for j := range steps - 1 {
		done := m.can(j) && m.spec.steps[j](n)
		parentDone[j+1] = done
		ancestorDone[j+1] = m.ancestorDone[j+1] || done
	}
	fired := m.completes(n)

	next := m
	if !slices.Equal(parentDone, m.parentDone) || !slices.Equal(ancestorDone, m.ancestorDone) {
		next = &RecursiveNodeMatcher{spec: m.spec, parentDone: parentDone, ancestorDone: ancestorDone}
	}

	if !fired {
		return []Matcher{next}
	}

	if m.spec.handler != nil {
		m.spec.handler(n)
	}
	out := append([]Matcher(nil), m.spec.subMatchers...)
	if m.spec.recursive {
		out = append(out, next)
	}
	return out
}
