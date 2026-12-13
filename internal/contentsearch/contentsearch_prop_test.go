package contentsearch

import (
	"strings"
	"testing"

	"github.com/fpt/go-dev-mcp/internal/model"
	"pgregory.net/rapid"
)

// searchOracle restates SearchInContent's contract without bufio: split on
// "\n", drop the empty piece after a trailing newline, strip one trailing
// "\r" per line (CRLF input), and number lines from 1.
func searchOracle(content, query string, maxMatches int) ([]model.SearchMatch, bool) {
	lines := strings.Split(content, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	var all []model.SearchMatch
	for i, line := range lines {
		line = strings.TrimSuffix(line, "\r")
		if strings.Contains(line, query) {
			all = append(all, model.SearchMatch{LineNo: i + 1, Text: line})
		}
	}

	limit := max(maxMatches, 0)
	if len(all) > limit {
		return all[:limit:limit], true
	}
	return all, false
}

var (
	// Small alphabet so queries hit often; includes line-ending characters.
	genContent = rapid.StringOf(rapid.SampledFrom([]rune("ab \t\n\r")))
	genQuery   = rapid.StringOfN(rapid.SampledFrom([]rune("ab \r\n")), 0, 3, -1)
)

func TestPropSearchInContentAgreesWithOracle(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		content := genContent.Draw(t, "content")
		query := genQuery.Draw(t, "query")
		maxMatches := rapid.IntRange(-1, 6).Draw(t, "maxMatches")

		got, truncated, err := SearchInContent(strings.NewReader(content), query, maxMatches)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want, wantTruncated := searchOracle(content, query, maxMatches)

		if len(got) != len(want) || truncated != wantTruncated {
			t.Fatalf("got %d matches (truncated=%v), want %d (truncated=%v)",
				len(got), truncated, len(want), wantTruncated)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("match %d: got %+v, want %+v", i, got[i], want[i])
			}
		}
	})
}

// Metamorphic: raising the limit never removes matches; the result for a
// smaller limit is a prefix of the result for a larger one.
func TestPropSearchInContentLimitIsPrefix(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		content := genContent.Draw(t, "content")
		query := genQuery.Draw(t, "query")
		lo := rapid.IntRange(0, 5).Draw(t, "lo")
		hi := rapid.IntRange(lo, 10).Draw(t, "hi")

		small, smallTrunc, _ := SearchInContent(strings.NewReader(content), query, lo)
		large, _, _ := SearchInContent(strings.NewReader(content), query, hi)

		if len(small) > len(large) {
			t.Fatalf("limit %d returned more matches than limit %d", lo, hi)
		}
		for i := range small {
			if small[i] != large[i] {
				t.Fatalf("limit %d result is not a prefix of limit %d result", lo, hi)
			}
		}
		if !smallTrunc && len(large) != len(small) {
			t.Fatalf("limit %d reported not truncated but limit %d found more", lo, hi)
		}
	})
}

// Long lines (beyond bufio.Scanner's default 64 KiB token size) must be
// searched like any other line rather than failing the whole search.
func TestPropSearchInContentLongLines(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		size := rapid.IntRange(60*1024, 300*1024).Draw(t, "size")
		at := rapid.IntRange(0, size-1).Draw(t, "at")
		long := strings.Repeat("a", at) + "needle" + strings.Repeat("a", size-at)
		content := "first\n" + long + "\nlast needle\n"

		got, truncated, err := SearchInContent(strings.NewReader(content), "needle", 10)
		if err != nil {
			t.Fatalf("line of %d bytes: unexpected error: %v", len(long), err)
		}
		if truncated || len(got) != 2 || got[0].LineNo != 2 || got[1].LineNo != 3 {
			t.Fatalf("got %d matches (truncated=%v), want lines 2 and 3", len(got), truncated)
		}
	})
}
