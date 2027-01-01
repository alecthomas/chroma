package lexers

import (
	"slices"
	"strings"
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

func TestHTTPBodyEnsureLF(t *testing.T) {
	source := "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n\r\n{\r\n  \"a\": 1\r\n}\r\n"

	it, err := Get("http").Tokenise(source, chroma.WithEnsureLF(false))
	assert.NoError(t, err)
	assert.Equal(t, source, chroma.Stringify(slices.Collect(it)...))

	it, err = Get("http").Tokenise(source)
	assert.NoError(t, err)
	assert.Equal(t, strings.ReplaceAll(source, "\r\n", "\n"), chroma.Stringify(slices.Collect(it)...))
}

func TestHTTPBodyTrace(t *testing.T) {
	traced := map[string]bool{}
	it, err := Get("http").Tokenise("HTTP/1.1 200 OK\nContent-Type: application/json\n\n{\"a\": 1}\n", chroma.WithTrace(func(trace chroma.Trace) {
		traced[trace.Lexer] = true
	}))
	assert.NoError(t, err)
	_ = slices.Collect(it)
	assert.Equal(t, map[string]bool{"HTTP": true, "JSON": true}, traced)
}
