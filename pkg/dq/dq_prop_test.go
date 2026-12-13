package dq

// Property-based tests for dq.
//
// Generators produce small random element trees and selectors drawn from a
// deliberately tiny alphabet, so matches are frequent and failing cases
// shrink to something readable. Each property compares the implementation
// against an oracle written as directly as possible from the documented
// semantics, structured differently from the implementation:
//
//   - selectors are generated as structs (gSel) and rendered to strings, so
//     the oracle tests the parser, not just the matching;
//   - Traverse is checked per root-to-node path rather than top-down by
//     matcher sets.
//
// Reproduce a failure with the -rapid.seed printed in the test output.

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"

	"golang.org/x/net/html"
	"pgregory.net/rapid"
)

// ---------------------------------------------------------------------------
// Tree generator

var (
	genTag       = rapid.SampledFrom([]string{"div", "span", "a", "ul", "li"})
	genClassName = rapid.SampledFrom([]string{"x", "y", "z", "x-1"})
	genAttrKey   = rapid.SampledFrom([]string{"href", "title", "data-x"})
	// Attribute values use characters that are meaningful in selector syntax.
	genAttrVal = rapid.StringOfN(rapid.SampledFrom([]rune("ab,=*^$.#] ")), 0, 4, -1)
	genText    = rapid.SampledFrom([]string{"x", " y ", "\n", "x y", ""})
)

func genElement(t *rapid.T, depth int) *html.Node {
	n := &html.Node{Type: html.ElementNode, Data: genTag.Draw(t, "tag")}

	if rapid.Bool().Draw(t, "hasClass") {
		cls := rapid.SliceOfN(genClassName, 1, 3).Draw(t, "classes")
		n.Attr = append(n.Attr, html.Attribute{Key: "class", Val: strings.Join(cls, " ")})
	}
	if rapid.Bool().Draw(t, "hasID") {
		n.Attr = append(n.Attr, html.Attribute{Key: "id", Val: genClassName.Draw(t, "id")})
	}
	for _, key := range rapid.SliceOfNDistinct(genAttrKey, 0, 2, rapid.ID).Draw(t, "attrKeys") {
		n.Attr = append(n.Attr, html.Attribute{Key: key, Val: genAttrVal.Draw(t, "attrVal")})
	}
	if n.Data == "a" && rapid.Bool().Draw(t, "ariaLabel") {
		n.Attr = append(n.Attr, html.Attribute{Key: "aria-label", Val: "link"})
	}

	if depth > 0 {
		for range rapid.IntRange(0, 3).Draw(t, "nchildren") {
			if rapid.IntRange(0, 2).Draw(t, "childKind") == 0 {
				n.AppendChild(&html.Node{Type: html.TextNode, Data: genText.Draw(t, "text")})
			} else {
				n.AppendChild(genElement(t, depth-1))
			}
		}
	}
	return n
}

func genDoc(t *rapid.T) *html.Node {
	doc := &html.Node{Type: html.DocumentNode}
	doc.AppendChild(genElement(t, rapid.IntRange(0, 4).Draw(t, "depth")))
	return doc
}

// preorder returns every element strictly below root, in document order.
func preorder(root *html.Node) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode {
				out = append(out, c)
			}
			walk(c)
		}
	}
	walk(root)
	return out
}

// elementPath returns the elements from the top of the tree down to n.
func elementPath(n *html.Node) []*html.Node {
	var p []*html.Node
	for x := n; x != nil; x = x.Parent {
		if x.Type == html.ElementNode {
			p = append(p, x)
		}
	}
	slices.Reverse(p)
	return p
}

// ---------------------------------------------------------------------------
// Selector generator and oracle

type gSel struct {
	tag     string
	kind    string // "tag", "id", "class", "attr", "attrOp"
	names   []string
	key     string
	op      string
	val     string
	quoted  bool
	spacing bool // render list separators as ", " instead of ","
}

func genSel(t *rapid.T, allowValues bool) gSel {
	kinds := []string{"tag", "id", "class", "attr"}
	if allowValues {
		kinds = append(kinds, "attrOp")
	}
	s := gSel{
		tag:  rapid.SampledFrom([]string{"", "div", "span", "a", "li"}).Draw(t, "selTag"),
		kind: rapid.SampledFrom(kinds).Draw(t, "selKind"),
	}
	globName := rapid.SampledFrom([]string{"x", "y", "x-1", "x*", "*"})
	switch s.kind {
	case "tag":
		if s.tag == "" {
			s.tag = "div"
		}
	case "id":
		s.names = []string{globName.Draw(t, "selID")}
	case "class":
		s.names = rapid.SliceOfN(globName, 1, 2).Draw(t, "selClasses")
	case "attr":
		s.key = rapid.SampledFrom([]string{"href", "title", "data-*", "aria-label"}).Draw(t, "selKey")
	case "attrOp":
		s.key = genAttrKey.Draw(t, "selKey")
		s.op = rapid.SampledFrom([]string{"=", "*=", "^=", "$="}).Draw(t, "selOp")
		s.val = genAttrVal.Draw(t, "selVal")
		// An unquoted value cannot end in ']' or contain "]," unambiguously.
		s.quoted = strings.Contains(s.val, "]") || rapid.Bool().Draw(t, "quoted")
	}
	return s
}

func (s gSel) String() string {
	switch s.kind {
	case "id":
		return s.tag + "#" + s.names[0]
	case "class":
		return s.tag + "." + strings.Join(s.names, ".")
	case "attr":
		return s.tag + "[" + s.key + "]"
	case "attrOp":
		v := s.val
		if s.quoted {
			v = `"` + v + `"`
		}
		return s.tag + "[" + s.key + s.op + v + "]"
	default:
		return s.tag
	}
}

func attrOf(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

func glob(pattern, s string) bool {
	ok, err := filepath.Match(pattern, s)
	return err == nil && ok
}

// oracle is the documented meaning of one simple selector.
func (s gSel) oracle(n *html.Node) bool {
	if n.Type != html.ElementNode || (s.tag != "" && n.Data != s.tag) {
		return false
	}
	switch s.kind {
	case "id":
		id, ok := attrOf(n, "id")
		return ok && glob(s.names[0], id)
	case "class":
		cls, _ := attrOf(n, "class")
		return !slices.ContainsFunc(s.names, func(p string) bool {
			return !slices.ContainsFunc(strings.Fields(cls), func(c string) bool { return glob(p, c) })
		})
	case "attr":
		return slices.ContainsFunc(n.Attr, func(a html.Attribute) bool { return glob(s.key, a.Key) })
	case "attrOp":
		v, ok := attrOf(n, s.key)
		if !ok {
			return false
		}
		switch s.op {
		case "=":
			return v == s.val
		case "*=":
			return strings.Contains(v, s.val)
		case "^=":
			return strings.HasPrefix(v, s.val)
		default:
			return strings.HasSuffix(v, s.val)
		}
	}
	return true
}

type gSelList []gSel

func genSelList(t *rapid.T) gSelList {
	list := gSelList{genSel(t, true)}
	for i := range rapid.IntRange(0, 2).Draw(t, "extraSels") {
		s := genSel(t, true)
		s.spacing = rapid.Bool().Draw(t, fmt.Sprintf("spacing%d", i))
		list = append(list, s)
	}
	return list
}

func (l gSelList) String() string {
	var b strings.Builder
	for i, s := range l {
		if i > 0 {
			b.WriteString(",")
			if s.spacing {
				b.WriteString(" ")
			}
		}
		b.WriteString(s.String())
	}
	return b.String()
}

func (l gSelList) oracle(n *html.Node) bool {
	return slices.ContainsFunc(l, func(s gSel) bool { return s.oracle(n) })
}

// ---------------------------------------------------------------------------
// Selector and Find* properties

func TestPropMatchFuncAgreesWithOracle(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		doc := genDoc(t)
		sels := genSelList(t)
		pattern := sels.String()
		matchFn := NewMatchFunc(pattern)

		for _, n := range preorder(doc) {
			if got, want := matchFn(n), sels.oracle(n); got != want {
				t.Fatalf("selector %q on %s: got %v, want %v", pattern, renderNode(n), got, want)
			}
		}
	})
}

func TestPropFindAgreesWithOracle(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		doc := genDoc(t)
		sels := genSelList(t)
		pattern := sels.String()

		want := slices.DeleteFunc(preorder(doc), func(n *html.Node) bool { return !sels.oracle(n) })
		got := FindAll(doc, pattern)
		if !slices.Equal(got, want) {
			t.Fatalf("FindAll(%q): got %d nodes, want %d", pattern, len(got), len(want))
		}

		var wantOne *html.Node
		if len(want) > 0 {
			wantOne = want[0]
		}
		if one := FindOne(doc, pattern); one != wantOne {
			t.Fatalf("FindOne(%q) is not the first match in document order", pattern)
		}

		// Direct-child lookups, checked at every element.
		for _, n := range preorder(doc) {
			var wantChild *html.Node
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if sels.oracle(c) {
					wantChild = c
					break
				}
			}
			if got := FindDirectChild(n, pattern); got != wantChild {
				t.Fatalf("FindDirectChild(%q) mismatch under %s", pattern, renderNode(n))
			}
			if got := HasChild(n, pattern); got != (wantChild != nil) {
				t.Fatalf("HasChild(%q) = %v under %s", pattern, got, renderNode(n))
			}
		}
	})
}

// No selector string, however malformed, may panic. Malformed input is
// expected to match nothing, but that is not asserted: only robustness.
func TestPropArbitrarySelectorsDoNotPanic(t *testing.T) {
	genPattern := rapid.OneOf(
		rapid.String(),
		rapid.StringOf(rapid.SampledFrom([]rune("div[]#.,=*^$\"' >ax"))),
	)
	rapid.Check(t, func(t *rapid.T) {
		doc := genDoc(t)
		pattern := genPattern.Draw(t, "pattern")

		FindAll(doc, pattern)
		FindOne(doc, pattern)
		for _, n := range preorder(doc) {
			HasChild(n, pattern)
			FindDirectChild(n, pattern)
		}
		Traverse(doc, []Matcher{
			NewNodeMatcher(NewMatchFunc(pattern), func(*html.Node) {}),
			NewRecursiveNodeMatcher(pattern, func(*html.Node) {}, rapid.Bool().Draw(t, "recursive")),
		})
	})
}

// ---------------------------------------------------------------------------
// Traverse with NodeMatcher trees

type gMatcher struct {
	id   int
	sel  gSelList
	subs []*gMatcher
}

func genMatcherForest(t *rapid.T) []*gMatcher {
	nextID := 0
	var gen func(depth int) *gMatcher
	gen = func(depth int) *gMatcher {
		m := &gMatcher{id: nextID, sel: genSelList(t)}
		nextID++
		if depth > 0 {
			for range rapid.IntRange(0, 2).Draw(t, "nsubs") {
				m.subs = append(m.subs, gen(depth-1))
			}
		}
		return m
	}
	var forest []*gMatcher
	for range rapid.IntRange(1, 2).Draw(t, "nroots") {
		forest = append(forest, gen(rapid.IntRange(0, 2).Draw(t, "mdepth")))
	}
	return forest
}

type firing struct {
	matcher int
	node    *html.Node
}

func buildMatchers(forest []*gMatcher, record func(id int, n *html.Node)) []Matcher {
	var build func(g *gMatcher) Matcher
	build = func(g *gMatcher) Matcher {
		var subs []Matcher
		for _, s := range g.subs {
			subs = append(subs, build(s))
		}
		return NewNodeMatcher(NewMatchFunc(g.sel.String()), func(n *html.Node) { record(g.id, n) }, subs...)
	}
	var ms []Matcher
	for _, g := range forest {
		ms = append(ms, build(g))
	}
	return ms
}

// traverseOracle: along the path to each node, a matcher fires on the first
// node (at or after its parent's firing position) that it matches.
func traverseOracle(doc *html.Node, forest []*gMatcher) map[firing]int {
	want := map[firing]int{}
	for _, c := range preorder(doc) {
		path := elementPath(c)
		var walk func(g *gMatcher, from int)
		walk = func(g *gMatcher, from int) {
			for i := from; i < len(path); i++ {
				if !g.sel.oracle(path[i]) {
					continue
				}
				if i == len(path)-1 {
					want[firing{g.id, c}]++
				} else {
					for _, s := range g.subs {
						walk(s, i+1)
					}
				}
				return
			}
		}
		for _, g := range forest {
			walk(g, 0)
		}
	}
	return want
}

func TestPropTraverseNodeMatcherAgreesWithOracle(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		doc := genDoc(t)
		forest := genMatcherForest(t)

		order := map[*html.Node]int{}
		for i, n := range preorder(doc) {
			order[n] = i
		}

		got := map[firing]int{}
		lastPos := -1
		ms := buildMatchers(forest, func(id int, n *html.Node) {
			got[firing{id, n}]++
			if order[n] < lastPos {
				t.Fatalf("handler for matcher %d called out of document order", id)
			}
			lastPos = order[n]
		})
		Traverse(doc, ms)

		assertFirings(t, got, traverseOracle(doc, forest))
	})
}

func assertFirings(t *rapid.T, got, want map[firing]int) {
	t.Helper()
	for f, n := range got {
		if n > 1 {
			t.Fatalf("matcher %d fired %d times on %s", f.matcher, n, renderNode(f.node))
		}
		if want[f] == 0 {
			t.Fatalf("matcher %d fired unexpectedly on %s", f.matcher, renderNode(f.node))
		}
	}
	for f := range want {
		if got[f] == 0 {
			t.Fatalf("matcher %d did not fire on %s", f.matcher, renderNode(f.node))
		}
	}
}

// ---------------------------------------------------------------------------
// RecursiveNodeMatcher

func TestPropRecursiveNodeMatcherAgreesWithOracle(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		doc := genDoc(t)
		// Chain steps are whitespace-separated, so no attribute values.
		steps := rapid.SliceOfN(
			rapid.Custom(func(t *rapid.T) gSel { return genSel(t, false) }), 1, 3,
		).Draw(t, "steps")
		recursive := rapid.Bool().Draw(t, "recursive")
		// child[j]: the combinator before step j is ">" (j == 0: leading ">").
		child := make([]bool, len(steps))
		var b strings.Builder
		for j, st := range steps {
			child[j] = rapid.IntRange(0, 2).Draw(t, "combinator") == 0
			switch {
			case child[j]:
				b.WriteString(rapid.SampledFrom([]string{">", " > ", " >", "> "}).Draw(t, "childSep"))
			case j > 0:
				b.WriteString(" ")
			}
			b.WriteString(st.String())
		}
		pattern := b.String()
		var withSub *gSel
		if rapid.Bool().Draw(t, "withSub") {
			s := genSel(t, true)
			withSub = &s
		}

		const chainID, subID = 0, 1
		got := map[firing]int{}
		var subs []Matcher
		if withSub != nil {
			subs = append(subs, NewNodeMatcher(NewMatchFunc(withSub.String()),
				func(n *html.Node) { got[firing{subID, n}]++ }))
		}
		m := NewRecursiveNodeMatcher(pattern, func(n *html.Node) { got[firing{chainID, n}]++ }, recursive, subs...)
		Traverse(doc, []Matcher{m})

		// Oracle, written as CSS matching by backtracking over the path:
		// at(j, i) holds when path[i] matches step j and its ancestors
		// satisfy steps 0..j-1 under the combinators. path[0] is a child of
		// the Traverse root (the document), which a leading ">" requires.
		css := func(c *html.Node) bool {
			path := elementPath(c)
			var at func(j, i int) bool
			at = func(j, i int) bool {
				if !steps[j].oracle(path[i]) {
					return false
				}
				switch {
				case j == 0:
					return !child[0] || i == 0
				case child[j]:
					return i > 0 && at(j-1, i-1)
				default:
					for k := i - 1; k >= 0; k-- {
						if at(j-1, k) {
							return true
						}
					}
					return false
				}
			}
			return at(len(steps)-1, len(path)-1)
		}
		fires := map[*html.Node]bool{}
		for _, c := range preorder(doc) { // preorder: ancestors are decided first
			if !css(c) {
				continue
			}
			outermost := !slices.ContainsFunc(elementPath(c.Parent), func(a *html.Node) bool { return fires[a] })
			fires[c] = recursive || outermost
		}

		want := map[firing]int{}
		for _, c := range preorder(doc) {
			if fires[c] {
				want[firing{chainID, c}] = 1
			}
			if withSub == nil || !withSub.oracle(c) {
				continue
			}
			// A leaf sub-matcher fires when it is the first match below the
			// nearest firing ancestor.
			path := elementPath(c)
			for i := len(path) - 2; i >= 0; i-- {
				if fires[path[i]] {
					between := path[i+1 : len(path)-1]
					if !slices.ContainsFunc(between, withSub.oracle) {
						want[firing{subID, c}] = 1
					}
					break
				}
			}
		}

		assertFirings(t, got, want)
	})
}

// ---------------------------------------------------------------------------
// Text extraction

func stripSpace(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// textOf concatenates the text below n, skipping subtrees rejected by filter.
// With recurse false only direct text children count.
func textOf(n *html.Node, recurse bool, filter NodeFilter) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch {
		case c.Type == html.TextNode:
			b.WriteString(c.Data)
		case c.Type == html.ElementNode && recurse && filter(c):
			b.WriteString(textOf(c, recurse, filter))
		}
	}
	return b.String()
}

func TestPropInnerText(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		doc := genDoc(t)
		recurse := rapid.Bool().Draw(t, "recurse")

		for _, n := range preorder(doc) {
			got := InnerText(n, recurse)
			if got != strings.TrimSpace(got) {
				t.Fatalf("InnerText has surrounding whitespace: %q", got)
			}
			if want := textOf(n, recurse, DefaultNodeFilter); stripSpace(got) != stripSpace(want) {
				t.Fatalf("InnerText(recurse=%v) = %q, want same non-space text as %q", recurse, got, want)
			}

			raw := RawInnerText(n, recurse)
			if want := textOf(n, recurse, DefaultNodeFilter); raw != want {
				t.Fatalf("RawInnerText(recurse=%v) = %q, want %q", recurse, raw, want)
			}
		}
	})
}

func TestPropGetAttr(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		doc := genDoc(t)
		key := rapid.SampledFrom([]string{"href", "title", "data-x", "id", "class", "missing"}).Draw(t, "key")
		for _, n := range preorder(doc) {
			v, _ := attrOf(n, key)
			if got := GetAttr(n, key); got != strings.TrimSpace(v) {
				t.Fatalf("GetAttr(%q) = %q, want %q", key, got, strings.TrimSpace(v))
			}
		}
	})
}

// ---------------------------------------------------------------------------

func renderNode(n *html.Node) string {
	var b strings.Builder
	_ = html.Render(&b, n)
	return b.String()
}
