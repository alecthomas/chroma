package main

import (
	"iter"
	"os"
	"path/filepath"
	"testing"

	"github.com/alecthomas/chroma/v3"
)

func TestSelexerExplicitXMLFile(t *testing.T) {
	t.Chdir(t.TempDir())
	selector := cli.Lexer
	t.Cleanup(func() { cli.Lexer = selector })

	const definition = `<lexer>
  <config><name>Local C++</name></config>
  <rules>
    <state name="root">
      <rule pattern="int\b"><token type="KeywordType"/></rule>
      <rule pattern=".+"><token type="Text"/></rule>
    </state>
  </rules>
</lexer>`
	const input = "int main() { return 0; }"
	outside := filepath.Join(t.TempDir(), "outside.xml")
	for _, path := range []string{"local.xml", outside} {
		if err := os.WriteFile(path, []byte(definition), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	for _, name := range []string{"local.xml", "./local.xml", outside} {
		t.Run(name, func(t *testing.T) {
			cli.Lexer = name
			lexer, err := selexer("source.cpp", input)
			if err != nil {
				t.Fatal(err)
			}
			if lexer == nil || lexer.Config().Name != "Local C++" {
				t.Fatalf("expected local lexer for %q, got %v", name, lexer)
			}
			iterator, err := lexer.Tokenise(input)
			if err != nil {
				t.Fatal(err)
			}
			first, stop := iter.Pull(iterator)
			defer stop()
			token, ok := first()
			if !ok || token.Type != chroma.KeywordType || token.Value != "int" {
				t.Fatalf("expected int keyword token, got %v", token)
			}
		})
	}
}

func TestSelexerKeepsBuiltinXMLSelection(t *testing.T) {
	t.Chdir(t.TempDir())
	selector := cli.Lexer
	t.Cleanup(func() { cli.Lexer = selector })

	for _, name := range []string{"xml", "missing.xml"} {
		t.Run(name, func(t *testing.T) {
			cli.Lexer = name
			lexer, err := selexer("", "<tag />")
			if err != nil {
				t.Fatal(err)
			}
			if lexer == nil || lexer.Config().Name != "XML" {
				t.Fatalf("expected built-in XML lexer for %q, got %v", name, lexer)
			}
		})
	}
}

func TestHTMLLinesStyleAppliesToLineNumbersTable(t *testing.T) {
	savedStyle := cli.Style
	savedLinesStyle := cli.HTMLLinesStyle
	t.Cleanup(func() {
		cli.Style = savedStyle
		cli.HTMLLinesStyle = savedLinesStyle
	})

	cli.Style = "swapoff"
	cli.HTMLLinesStyle = "#ff0000"
	style, err := formatterStyle()
	if err != nil {
		t.Fatal(err)
	}

	lnColour := style.Get(chroma.LineNumbers).Colour.String()
	lntColour := style.Get(chroma.LineNumbersTable).Colour.String()
	if lnColour != "#ff0000" {
		t.Fatalf("LineNumbers colour: got %q, want #ff0000", lnColour)
	}
	if lntColour != "#ff0000" {
		t.Fatalf("LineNumbersTable colour: got %q, want #ff0000", lntColour)
	}
}
