package lexers_test

import (
	"slices"
	"testing"

	"github.com/alecthomas/assert/v2"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
)

func TestPostgreSQLNumberTokens(t *testing.T) {
	for _, name := range []string{"postgresql", "plpgsql"} {
		t.Run(name, func(t *testing.T) {
			for _, test := range []struct {
				input string
				want  []chroma.Token
			}{
				{"42", []chroma.Token{{Type: chroma.LiteralNumberInteger, Value: "42"}}},
				{"1.5", []chroma.Token{{Type: chroma.LiteralNumberFloat, Value: "1.5"}}},
				{".5", []chroma.Token{{Type: chroma.LiteralNumberFloat, Value: ".5"}}},
				{"1.", []chroma.Token{{Type: chroma.LiteralNumberFloat, Value: "1."}}},
				{"1e-5", []chroma.Token{{Type: chroma.LiteralNumberFloat, Value: "1e-5"}}},
				{"1.E+2", []chroma.Token{{Type: chroma.LiteralNumberFloat, Value: "1.E+2"}}},
				{"schema_name.table_name", []chroma.Token{
					{Type: chroma.Name, Value: "schema_name"},
					{Type: chroma.Punctuation, Value: "."},
					{Type: chroma.Name, Value: "table_name"},
				}},
			} {
				t.Run(test.input, func(t *testing.T) {
					it, err := lexers.Get(name).Tokenise(test.input)
					assert.NoError(t, err)
					assert.Equal(t, test.want, slices.Collect(it))
				})
			}
		})
	}
}

func TestPLpgSQLLoopRangeTokens(t *testing.T) {
	it, err := lexers.Get("plpgsql").Tokenise("FOR n IN 1..10 LOOP")
	assert.NoError(t, err)
	assert.Equal(t, []chroma.Token{
		{Type: chroma.Keyword, Value: "FOR"},
		{Type: chroma.TextWhitespace, Value: " "},
		{Type: chroma.Name, Value: "n"},
		{Type: chroma.TextWhitespace, Value: " "},
		{Type: chroma.Keyword, Value: "IN"},
		{Type: chroma.TextWhitespace, Value: " "},
		{Type: chroma.LiteralNumberInteger, Value: "1"},
		{Type: chroma.Punctuation, Value: ".."},
		{Type: chroma.LiteralNumberInteger, Value: "10"},
		{Type: chroma.TextWhitespace, Value: " "},
		{Type: chroma.Keyword, Value: "LOOP"},
	}, slices.Collect(it))
}
