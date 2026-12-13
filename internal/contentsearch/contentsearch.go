package contentsearch

import (
	"bufio"
	"errors"
	"io"
	"strings"

	"github.com/fpt/go-dev-mcp/internal/model"
)

// SearchInContent returns the lines of reader that contain query, numbered
// from 1, up to maxMatches. Lines end at "\n"; one trailing "\r" is removed.
// truncated reports that more matches exist beyond maxMatches. Lines of any
// length are supported.
func SearchInContent(
	reader io.Reader,
	query string,
	maxMatches int,
) ([]model.SearchMatch, bool, error) {
	var matches []model.SearchMatch
	br := bufio.NewReader(reader)

	for lineNo := 1; ; lineNo++ {
		line, err := br.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, false, err
		}
		if line == "" && err != nil { // EOF with no pending line
			return matches, false, nil
		}

		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if searchInLine(line, query) {
			if len(matches) >= maxMatches {
				return matches, true, nil
			}
			matches = append(matches, model.SearchMatch{LineNo: lineNo, Text: line})
		}

		if err != nil { // EOF after a final unterminated line
			return matches, false, nil
		}
	}
}

func searchInLine(line, query string) bool {
	return strings.Contains(line, query)
}
