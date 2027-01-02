package main

import (
	"iter"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alecthomas/kong"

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

func TestPrepareSpecificReadsPastUnderstatedSize(t *testing.T) {
	selector := cli.Lexer
	t.Cleanup(func() { cli.Lexer = selector })
	cli.Lexer = "autodetect"
	ctx, err := kong.Must(&struct{}{}).Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	input := "package main\n\n" + strings.Repeat("var x = 1\n", 200)
	for _, size := range []int{-1, 0} {
		contents, lexer := prepareSpecific(ctx, strings.NewReader(input), "main.go", 1024, size)
		if lexer == nil || lexer.Config().Name != "Go" {
			t.Fatalf("fullSize %d: expected Go lexer, got %v", size, lexer)
		}
		if contents != input {
			t.Fatalf("fullSize %d: expected %d bytes, got %d", size, len(input), len(contents))
		}
	}
}
