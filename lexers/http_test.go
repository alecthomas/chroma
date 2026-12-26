package lexers

import (
	"slices"
	"testing"

	assert "github.com/alecthomas/assert/v2"
	"github.com/alecthomas/chroma/v3"
)

// Regression test for https://github.com/alecthomas/chroma/issues/1273:
// the HTTP lexer used to drop body tokens when not wrapped in chroma.Coalesce.
func TestHTTPBodyTokensWithoutCoalesce(t *testing.T) {
	source := `GET /foo HTTP/1.1
Content-Type: application/json
User-Agent: foo

{"hello": "world"}
`
	it, err := Get("http").Tokenise(source)
	assert.NoError(t, err)
	tokens := slices.Collect(it)
	assert.Equal(t, source, chroma.Stringify(tokens...))

	found := false
	for _, token := range tokens {
		if token.Type == chroma.LiteralStringDouble && token.Value == `"world"` {
			found = true
		}
	}
	assert.True(t, found, "expected body to be tokenised by sub-lexer")
}

func TestHTTPBodyContentTypeIsCaseInsensitive(t *testing.T) {
	source := `HTTP/1.1 200 OK
Content-Type: Application/JSON; charset=UTF-8

{"hello": "world"}
`
	it, err := Get("http").Tokenise(source)
	assert.NoError(t, err)
	tokens := slices.Collect(it)
	assert.Equal(t, source, chroma.Stringify(tokens...))
	assert.True(t, slices.Contains(tokens, chroma.Token{Type: chroma.LiteralStringDouble, Value: `"world"`}),
		"expected body to be tokenised by sub-lexer")
}
