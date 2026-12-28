package chroma

import (
	"encoding/xml"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	assert "github.com/alecthomas/assert/v2"
)

func TestXMLEmitterUnmarshal(t *testing.T) {
	tests := []struct {
		name     string
		xml      string
		expected Emitter
	}{
		{"ByGroups", `<bygroups><token type="Name"/><using lexer="Go"/></bygroups>`, ByGroups(Name, Using("Go"))},
		{"UsingSelf", `<usingself state="root"/>`, UsingSelf("root")},
		{"Using", `<using lexer="Go"/>`, Using("Go")},
		{
			"UsingRemap",
			`<using lexer="Go"><remap from="Other" to="LiteralString"/></using>`,
			&usingEmitter{Lexer: "Go", Remaps: []tokenRemap{{From: Other, To: LiteralString}}},
		},
		{
			"UsingByGroup",
			`<usingbygroup><sublexer_name_group>1</sublexer_name_group><code_group>2</code_group><emitters><token type="Name"/></emitters></usingbygroup>`,
			UsingByGroup(1, 2, Name),
		},
		{"TokenType", `<token type="Name"/>`, Name},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			actual := Rule{}
			err := xml.Unmarshal([]byte(`<rule>`+test.xml+`</rule>`), &actual)
			assert.NoError(t, err)
			assert.Equal(t, test.expected, actual.Type)
		})
	}
}

func TestXMLMutatorUnmarshal(t *testing.T) {
	tests := []struct {
		name     string
		xml      string
		expected Mutator
	}{
		{"Include", `<include state="string"/>`, Include("string").Mutator},
		{"Combined", `<combined state="a" state="b" state="c"/>`, Combined("a", "b", "c")},
		{
			"Multi",
			`<mutators><include state="string"/><push state="quote"/></mutators>`,
			Mutators(Include("string").Mutator, Push("quote")),
		},
		{"Push", `<push state="include"/>`, Push("include")},
		{"Pop", `<pop depth="1"/>`, Pop(1)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			actual := Rule{}
			err := xml.Unmarshal([]byte(`<rule>`+test.xml+`</rule>`), &actual)
			assert.NoError(t, err)
			assert.Equal(t, test.expected, actual.Mutator)
		})
	}
}

func TestXMLRuleUnmarshal(t *testing.T) {
	tests := []struct {
		xml      string
		expected Rule
	}{
		{`<rule><include state="String"/></rule>`, Include("String")},
		{`<rule pattern="\d+"><token type="Text"/></rule>`, Rule{`\d+`, Text, nil}},
		{`<rule pattern="&#34;"><token type="LiteralString"/><push state="String"/></rule>`, Rule{`"`, String, Push("String")}},
		{`<rule words=" if  else&#10;for "><token type="Keyword"/></rule>`, Rule{Words(``, ``, "if", "else", "for"), Keyword, nil}},
		{
			`<rule words="int &lt;=" prefix="\(" suffix="\b"><bygroups><token type="KeywordType"/></bygroups></rule>`,
			Rule{Words(`\(`, `\b`, "int", "<="), ByGroups(KeywordType), nil},
		},
	}
	for _, test := range tests {
		actual := Rule{}
		err := xml.Unmarshal([]byte(test.xml), &actual)
		assert.NoError(t, err)
		assert.Equal(t, test.expected, actual)
	}
}

func TestXMLRuleUnmarshalErrors(t *testing.T) {
	tests := []struct {
		name string
		xml  string
	}{
		{"PatternAndWords", `<rule pattern="x" words="a b"><token type="Text"/></rule>`},
		{"PrefixWithoutWords", `<rule pattern="x" prefix="\b"><token type="Text"/></rule>`},
		{"SuffixWithoutWords", `<rule suffix="\b"><include state="root"/></rule>`},
		{"EmptyWords", `<rule words="  "><token type="Text"/></rule>`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := xml.Unmarshal([]byte(test.xml), &Rule{})
			assert.Error(t, err)
		})
	}
}

func TestXMLRulesUnmarshal(t *testing.T) {
	data := []byte(`<rules>
  <state name="root">
    <rule pattern="#.*$"><token type="CommentSingle"/></rule>
    <rule><include state="interp"/></rule>
  </state>
  <state name="interp">
    <rule pattern="\$\{"><token type="LiteralStringInterpol"/><push state="curly"/></rule>
  </state>
</rules>`)
	expected := Rules{
		"root": {
			{`#.*$`, CommentSingle, nil},
			Include("interp"),
		},
		"interp": {
			{`\$\{`, LiteralStringInterpol, Push("curly")},
		},
	}
	actual := Rules{}
	err := xml.Unmarshal(data, &actual)
	assert.NoError(t, err)
	assert.Equal(t, expected, actual)
}

func TestXMLImport(t *testing.T) {
	fs := fstest.MapFS{
		"base.xml": {Data: []byte(`<lexer><config><name>Base</name></config><rules>
  <state name="root"><rule pattern="."><token type="Error"/></rule></state>
  <state name="code">
    <rule pattern="\)"><token type="Punctuation"/><pop depth="1"/></rule>
    <rule words="if else" suffix="\b"><token type="Keyword"/></rule>
    <rule pattern="\s+"><token type="TextWhitespace"/></rule>
  </state>
</rules></lexer>`)},
		"importer.xml": {Data: []byte(`<lexer><config><name>Importer</name></config><rules>
  <import lexer="base"/>
  <state name="root">
    <rule pattern="\("><token type="Punctuation"/><push state="code"/></rule>
    <rule pattern="[^(]+"><token type="Text"/></rule>
  </state>
</rules></lexer>`)},
	}
	base, err := NewXMLLexer(fs, "base.xml")
	assert.NoError(t, err)
	importer, err := NewXMLLexer(fs, "importer.xml")
	assert.NoError(t, err)

	_, err = importer.Tokenise("a")
	assert.EqualError(t, err, `Importer: failed to compile rules: no LexerRegistry available to import "base"`)

	registry := NewLexerRegistry()
	registry.Register(base)
	importer, err = NewXMLLexer(fs, "importer.xml")
	assert.NoError(t, err)
	registry.Register(importer)
	it, err := importer.Tokenise("x (if else)")
	assert.NoError(t, err)
	assert.Equal(t, []Token{
		{Text, "x "},
		{Punctuation, "("},
		{Keyword, "if"},
		{TextWhitespace, " "},
		{Keyword, "else"},
		{Punctuation, ")"},
	}, slices.Collect(it))
	assert.NotZero(t, importer.(*RegexLexer).rules["code"][1].words, "imported words rule should be matched natively")
}

func TestXMLAnalyserMatchTimeout(t *testing.T) {
	original := MatchTimeout
	t.Cleanup(func() { MatchTimeout = original })
	MatchTimeout = 10 * time.Millisecond

	lexer, err := NewXMLLexerFromConfig(&Config{
		Name:    "Slow",
		Analyse: &AnalyseConfig{Regexes: []RegexConfig{{Pattern: `(a+)+b`, Score: 1}}},
	}, fstest.MapFS{}, "slow.xml")
	assert.NoError(t, err)

	scored := make(chan float32, 1)
	go func() { scored <- lexer.AnalyseText(strings.Repeat("a", 64)) }()
	select {
	case score := <-scored:
		assert.Equal(t, 0, score)
	case <-time.After(5 * time.Second):
		t.Fatal("AnalyseText was not bounded by MatchTimeout")
	}
}
