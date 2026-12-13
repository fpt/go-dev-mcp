package dq_test

import (
	"strings"
	"testing"

	"github.com/fpt/go-dev-mcp/pkg/dq"
	"github.com/stretchr/testify/assert"
	"golang.org/x/net/html"
)

// Regressions for bugs found while introducing property-based tests.

func parseHTML(t testing.TB, src string) *html.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return doc
}

func TestRegressionMalformedSelectorsDoNotPanic(t *testing.T) {
	doc := parseHTML(t, `<div id="a" class="b"></div>`)
	for _, sel := range []string{"[", "div[", "#", ".", "div.", "a[=x]", ",", "[]"} {
		assert.NotPanics(t, func() { dq.FindAll(doc, sel) }, sel)
		assert.Empty(t, dq.FindAll(doc, sel), sel)
	}
}

func TestRegressionAttrValueWithComma(t *testing.T) {
	doc := parseHTML(t, `<a title="a,b">x</a>`)
	assert.Len(t, dq.FindAll(doc, "a[title=a,b]"), 1)
	assert.Len(t, dq.FindAll(doc, "span,a[title=a,b]"), 1)
}

func TestRegressionAttrValueWithOperatorChars(t *testing.T) {
	doc := parseHTML(t, `<a data-x="a*=b">x</a><a data-x="^y">y</a>`)
	assert.Len(t, dq.FindAll(doc, "a[data-x=a*=b]"), 1)
	assert.Len(t, dq.FindAll(doc, "a[data-x^=^]"), 1)
}

func TestRegressionQuotedAttrValue(t *testing.T) {
	doc := parseHTML(t, `<a title="x],y">x</a>`)
	assert.Len(t, dq.FindAll(doc, `a[title="x],y"]`), 1)
}

func TestRegressionRecursiveMatcherFiresOncePerNode(t *testing.T) {
	doc := parseHTML(t, `<div><div><span>x</span></div></div>`)
	for _, recursive := range []bool{false, true} {
		calls := 0
		dq.Traverse(doc, []dq.Matcher{
			dq.NewRecursiveNodeMatcher("div > span", func(*html.Node) { calls++ }, recursive),
		})
		assert.Equal(t, 1, calls, "recursive=%v", recursive)
	}
}

func TestRegressionRecursiveMatcherNesting(t *testing.T) {
	// "div span" must find a span nested inside another matching span when
	// recursive, and only the outer one when not.
	doc := parseHTML(t, `<div><span id="outer"><span id="inner"></span></span></div>`)
	collect := func(recursive bool) []string {
		var ids []string
		dq.Traverse(doc, []dq.Matcher{
			dq.NewRecursiveNodeMatcher("div span", func(n *html.Node) {
				ids = append(ids, dq.GetAttr(n, "id"))
			}, recursive),
		})
		return ids
	}
	assert.Equal(t, []string{"outer", "inner"}, collect(true))
	assert.Equal(t, []string{"outer"}, collect(false))
}

func TestRecursiveMatcherCSSCombinators(t *testing.T) {
	doc := parseHTML(t, `<body><ul id="u">
		<li id="direct"><ol><li id="nested"></li></ol></li>
	</ul></body>`)
	collect := func(pattern string) []string {
		ids := []string{}
		dq.Traverse(doc, []dq.Matcher{
			dq.NewRecursiveNodeMatcher(pattern, func(n *html.Node) {
				ids = append(ids, dq.GetAttr(n, "id"))
			}, true),
		})
		return ids
	}

	assert.Equal(t, []string{"direct"}, collect("ul > li"), "child combinator")
	assert.Equal(t, []string{"direct"}, collect("ul>li"), "child combinator without spaces")
	assert.Equal(t, []string{"direct", "nested"}, collect("ul li"), "descendant combinator")
	assert.Equal(t, []string{"nested"}, collect("ul > li ol > li"), "mixed combinators")
	assert.Equal(t, []string{"u"}, collect("body > ul"))

	htmlEl := dq.FindOne(doc, "html")
	ids := []string{}
	dq.Traverse(htmlEl, []dq.Matcher{
		dq.NewRecursiveNodeMatcher("> body > ul", func(n *html.Node) {
			ids = append(ids, dq.GetAttr(n, "id"))
		}, true),
	})
	assert.Equal(t, []string{"u"}, ids, "leading > anchors to the Traverse root's children")
	assert.Empty(t, collect("> ul"), "ul is not a direct child of the document")

	for _, malformed := range []string{"", ">", "ul >", "ul > > li"} {
		assert.Empty(t, collect(malformed), "malformed %q", malformed)
	}
}

func TestRegressionRawInnerTextHonoursRecurse(t *testing.T) {
	doc := parseHTML(t, `<p>a<b>b</b>c</p>`)
	p := dq.FindOne(doc, "p")
	assert.Equal(t, "abc", dq.RawInnerText(p, true))
	assert.Equal(t, "ac", dq.RawInnerText(p, false))
}

// FuzzSelector feeds arbitrary selectors and HTML to the query API. It must
// never panic, and FindOne must agree with FindAll.
// Run with: go test ./pkg/dq -run '^$' -fuzz FuzzSelector -fuzztime 30s
func FuzzSelector(f *testing.F) {
	for _, sel := range []string{
		"div", "div,span", "div#test", "section#module-*", "div.a.b", "[id]",
		"a[href^=/3/library/]", "a[href*=#module-]", `a[title="x],y"]`, "div[", "#",
	} {
		f.Add(sel, `<div id="test" class="a b"><a href="/3/library/x.html#module-y">t</a></div>`)
	}
	f.Fuzz(func(t *testing.T, sel, src string) {
		doc, err := html.Parse(strings.NewReader(src))
		if err != nil {
			return
		}
		all := dq.FindAll(doc, sel)
		one := dq.FindOne(doc, sel)
		if (len(all) == 0) != (one == nil) || (one != nil && one != all[0]) {
			t.Fatalf("FindOne disagrees with FindAll for %q", sel)
		}
		dq.HasChild(doc, sel)
		dq.Traverse(doc, []dq.Matcher{
			dq.NewRecursiveNodeMatcher(sel, func(*html.Node) {}, true),
			dq.NewNodeMatcher(dq.NewMatchFunc(sel), func(*html.Node) {}),
		})
	})
}
