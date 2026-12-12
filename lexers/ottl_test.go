package lexers_test

import (
	"os"
	"strings"
	"testing"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
)

func TestOTTL(t *testing.T) {
	data, err := os.ReadFile("testdata/ottl.actual")
	if err != nil {
		t.Fatal(err)
	}
	input := string(data)
	lexer := lexers.Get("ottl")
	if lexer == nil {
		t.Fatal("ottl lexer is not registered")
	}
	it, err := lexer.Tokenise(input)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]chroma.TokenType{}
	var reconstructed strings.Builder
	for tok := range it {
		if tok.Type == chroma.Error {
			t.Errorf("unexpected error token %q", tok.Value)
		}
		reconstructed.WriteString(tok.Value)
		got[tok.Value] = tok.Type
	}
	if reconstructed.String() != input {
		t.Errorf("tokens did not reconstruct the input")
	}
	for value, want := range map[string]chroma.TokenType{
		"set": chroma.NameFunction, "String": chroma.NameFunction,
		"attributes": chroma.Name, "where": chroma.Keyword,
		"not": chroma.OperatorWord, "and": chroma.OperatorWord,
		"nil": chroma.KeywordConstant, "false": chroma.KeywordConstant,
		"METRIC_DATA_TYPE_GAUGE": chroma.NameConstant,
		`"env"`:                  chroma.LiteralStringDouble, `"a\"b"`: chroma.LiteralStringDouble,
		"!=": chroma.Operator, "=>": chroma.Operator,
		".5e+1": chroma.LiteralNumberFloat, "2": chroma.LiteralNumberInteger,
		"0xA1": chroma.LiteralNumberHex, "[": chroma.Punctuation,
	} {
		if actual, ok := got[value]; !ok || actual != want {
			t.Errorf("token %q: got %v (present %t), want %v", value, actual, ok, want)
		}
	}
}
