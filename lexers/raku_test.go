package lexers_test

import (
	"slices"
	"testing"

	"github.com/alecthomas/assert/v2"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
)

func tokeniseRaku(t *testing.T, input string) []chroma.Token {
	t.Helper()
	lexer := chroma.Coalesce(lexers.Get("raku"))
	it, err := lexer.Tokenise(input)
	assert.NoError(t, err)
	return slices.Collect(it)
}

func TestRakuDelimiterEscapesAndUTF8(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []chroma.Token
	}{
		{
			name:  "UTF8BeforeEscapedDelimiter",
			input: `q/café\/bar/`,
			want: []chroma.Token{
				{Type: chroma.Keyword, Value: "q"},
				{Type: chroma.Punctuation, Value: "/"},
				{Type: chroma.LiteralString, Value: `café\/bar`},
				{Type: chroma.Punctuation, Value: "/"},
			},
		},
		{
			name:  "UTF8MultiCharMirroredBracketsWithEscapedClose",
			input: `q((ééé\)\)))`,
			want: []chroma.Token{
				{Type: chroma.Keyword, Value: "q"},
				{Type: chroma.Punctuation, Value: "(("},
				{Type: chroma.LiteralString, Value: `ééé\)\)`},
				{Type: chroma.Punctuation, Value: "))"},
			},
		},
		{
			name:  "UTF8NestedMirroredBracketsWithEscapedClose",
			input: `q(a(ééé\))b)`,
			want: []chroma.Token{
				{Type: chroma.Keyword, Value: "q"},
				{Type: chroma.Punctuation, Value: "("},
				{Type: chroma.LiteralString, Value: `a(ééé\))b`},
				{Type: chroma.Punctuation, Value: ")"},
			},
		},
		{
			name:  "UTF8CommentWithEscapedClose",
			input: "#`(café\\)bar)",
			want: []chroma.Token{
				{Type: chroma.CommentMultiline, Value: "#`(café\\)bar)"},
			},
		},
		{
			name:  "OddBackslashesEscapeDelimiter",
			input: `q/foo\\\/bar/`,
			want: []chroma.Token{
				{Type: chroma.Keyword, Value: "q"},
				{Type: chroma.Punctuation, Value: "/"},
				{Type: chroma.LiteralString, Value: `foo\\\/bar`},
				{Type: chroma.Punctuation, Value: "/"},
			},
		},
		{
			name:  "EvenBackslashesDoNotEscapeDelimiter",
			input: `q/foo\\/bar/`,
			want: []chroma.Token{
				{Type: chroma.Keyword, Value: "q"},
				{Type: chroma.Punctuation, Value: "/"},
				{Type: chroma.LiteralString, Value: `foo\\`},
				{Type: chroma.Punctuation, Value: "/"},
				{Type: chroma.Name, Value: "bar"},
				{Type: chroma.Operator, Value: "/"},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tokeniseRaku(t, tc.input)
			assert.Equal(t, tc.input, chroma.Stringify(got...))
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestRakuUnterminatedDelimitersDoNotPanic(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{name: "QuoteEndingInEscapedDelimiter", input: `q/foo\/`},
		{name: "MirroredQuoteEndingInEscapedClose", input: `q(foo\))`},
		{name: "CommentEndingInEscapedClose", input: "#`(foo\\))"},
		{name: "ColonPairEndingInEscapedClose", input: `:key(foo\))`},
		{name: "UnterminatedQuote", input: `q/foo`},
		{name: "UnterminatedPodBlock", input: "=begin pod\nhello"},
		{name: "UnterminatedPodBlockAtEOF", input: "=begin pod"},
		{name: "UnterminatedHeredocOpeningAtEOF", input: `q:to/`},
		{name: "UnterminatedHeredocMultiCharOpeningAtEOF", input: `qq:to///`},
		{name: "UnterminatedHeredocNoSemicolonAtEOF", input: `q:to/EOF/`},
		{name: "HeredocImmediateTerminatorNoSemicolon", input: `q:to/EOF/EOF`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tokeniseRaku(t, tc.input)
			assert.Equal(t, tc.input, chroma.Stringify(got...))
		})
	}
}
