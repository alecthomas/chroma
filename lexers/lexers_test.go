package lexers_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alecthomas/assert/v2"
	"github.com/alecthomas/repr"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/formatters"
	"github.com/alecthomas/chroma/v3/lexers"
	"github.com/alecthomas/chroma/v3/styles"
)

func TestCompileAllRegexes(t *testing.T) {
	for _, lexer := range lexers.All() {
		it, err := lexer.Tokenise("")
		assert.NoError(t, err, "%s failed", lexer.Config().Name)
		err = formatters.NoOp.Format(io.Discard, styles.Get("swapoff"), it)
		assert.NoError(t, err, "%s failed", lexer.Config().Name)
	}
}

func TestPlan9RCStopsEarly(t *testing.T) {
	it, err := lexers.Get("plan9rc").Tokenise("x=`{cat <<EOF}\n$a\nEOF\n")
	assert.NoError(t, err)
	all := slices.Collect(it)
	for n := 1; n < len(all); n++ {
		var actual []chroma.Token
		for token := range it {
			actual = append(actual, token)
			if len(actual) == n {
				break
			}
		}
		assert.Equal(t, all[:n], actual)
	}
}

func TestPlan9RCLoneBacktick(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []chroma.Token
	}{
		{
			name:  "Standalone",
			input: "`\n",
			want: []chroma.Token{
				{Type: chroma.Text, Value: "`"},
				{Type: chroma.Text, Value: "\n"},
			},
		},
		{
			name:  "BeforeWord",
			input: "echo `foo\n",
			want: []chroma.Token{
				{Type: chroma.Text, Value: "echo"},
				{Type: chroma.Text, Value: " "},
				{Type: chroma.Text, Value: "`"},
				{Type: chroma.Text, Value: "foo"},
				{Type: chroma.Text, Value: "\n"},
			},
		},
		{
			name:  "InsideSubstitution",
			input: "`{echo `bar}\n",
			want: []chroma.Token{
				{Type: chroma.LiteralStringBacktick, Value: "`{"},
				{Type: chroma.Text, Value: "echo"},
				{Type: chroma.Text, Value: " "},
				{Type: chroma.Text, Value: "`"},
				{Type: chroma.Text, Value: "bar"},
				{Type: chroma.LiteralStringBacktick, Value: "}"},
				{Type: chroma.Text, Value: "\n"},
			},
		},
		{
			name:  "AfterVariableOperator",
			input: "$`foo\n",
			want: []chroma.Token{
				{Type: chroma.Operator, Value: "$"},
				{Type: chroma.Text, Value: "`"},
				{Type: chroma.Text, Value: "foo"},
				{Type: chroma.Text, Value: "\n"},
			},
		},
	}

	lexer := lexers.Get("plan9rc")
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			it, err := lexer.Tokenise(test.input)
			assert.NoError(t, err)
			done := make(chan []chroma.Token, 1)
			go func() {
				done <- slices.Collect(it)
			}()
			select {
			case got := <-done:
				assert.Equal(t, test.want, got)
			case <-time.After(500 * time.Millisecond):
				t.Fatalf("plan9rc lexer did not terminate on %q", test.input)
			}
		})
	}
}

func TestPlan9RCDeepNesting(t *testing.T) {
	original := debug.SetMaxStack(16 << 20)
	t.Cleanup(func() { debug.SetMaxStack(original) })
	const depth = 1 << 20
	lexer := lexers.Get("plan9rc")
	for _, opener := range []string{"`{", "<{", ">{", "$`{", "$<{", "$>{"} {
		t.Run(opener, func(t *testing.T) {
			it, err := lexer.Tokenise(strings.Repeat(opener, depth) + strings.Repeat("}", depth) + "}\n")
			assert.NoError(t, err)
			closed := 0
			var last chroma.Token
			for token := range it {
				if token.Value != "}" {
					continue
				}
				if token.Type == chroma.LiteralStringBacktick {
					closed++
				}
				last = token
			}
			assert.Equal(t, depth, closed)
			assert.Equal(t, chroma.Token{Type: chroma.Operator, Value: "}"}, last)
		})
	}
}

func TestGet(t *testing.T) {
	t.Run("ByName", func(t *testing.T) {
		assert.True(t, lexers.Get("xml") == lexers.GlobalLexerRegistry.Get("XML"))
	})
	t.Run("ByAlias", func(t *testing.T) {
		assert.True(t, lexers.Get("as") == lexers.GlobalLexerRegistry.Get("Actionscript"))
	})
	t.Run("ViaFilename", func(t *testing.T) {
		expected := lexers.Get("XML")
		actual := lexers.GlobalLexerRegistry.Get("test.svg")
		assert.Equal(t,
			repr.String(expected.Config(), repr.Indent("  ")),
			repr.String(actual.Config(), repr.Indent("  ")))
	})
	t.Run("ViaGoooFilename", func(t *testing.T) {
		assert.Equal(t, lexers.Get("gooo"), lexers.Match("example.gooo"))
	})
	t.Run("ViaCPPModuleFilename", func(t *testing.T) {
		expected := lexers.Get("cpp")
		actual := lexers.GlobalLexerRegistry.Get("example.cppm")
		assert.Equal(t,
			repr.String(expected.Config(), repr.Indent("  ")),
			repr.String(actual.Config(), repr.Indent("  ")))
	})
	// GDScript and GDScript3 both claim *.gd, so the more recent dialect has to win.
	t.Run("ViaFilenameWithCompetingLexers", func(t *testing.T) {
		expected := lexers.Get("GDScript")
		actual := lexers.GlobalLexerRegistry.Get("test.gd")
		assert.Equal(t,
			repr.String(expected.Config(), repr.Indent("  ")),
			repr.String(actual.Config(), repr.Indent("  ")))
	})
}

func TestNDJSON(t *testing.T) {
	for name, lexer := range map[string]chroma.Lexer{
		"Alias":    lexers.Get("ndjson"),
		"Filename": lexers.Match("records.ndjson"),
		"MIME":     lexers.MatchMimeType("application/x-ndjson"),
	} {
		t.Run(name, func(t *testing.T) {
			assert.True(t, lexer == lexers.Get("json"))
		})
	}
}

func TestGoModuleMatch(t *testing.T) {
	for filename, name := range map[string]string{
		"go.mod":    "Go Module",
		"go.work":   "Go Module",
		"model.mod": "AMPL",
	} {
		assert.Equal(t, name, lexers.Match(filename).Config().Name, "%s", filename)
	}
}

func TestJustfileMatch(t *testing.T) {
	justfile := lexers.Get("just")
	assert.Equal(t, "Justfile", justfile.Config().Name)
	assert.True(t, justfile == lexers.Get("justfile"))
	for _, filename := range []string{"Justfile", "justfile", ".justfile", "recipes/build.just"} {
		assert.True(t, justfile == lexers.Match(filename), "%s", filename)
	}

	makefile := lexers.Get("make")
	assert.True(t, makefile == lexers.Match("Makefile"))
}

func TestAliases(t *testing.T) {
	t.Run("UseNameIfNoAliases", func(t *testing.T) {
		expected := lexers.GlobalLexerRegistry.Aliases(false)
		actual := lexers.Aliases(false)
		assert.Equal(t, expected, actual)
	})
	t.Run("SkipIfNoAliases", func(t *testing.T) {
		expected := lexers.GlobalLexerRegistry.Aliases(true)
		actual := lexers.Aliases(true)
		assert.Equal(t, expected, actual)
	})
}

func TestGlobs(t *testing.T) {
	filename := "main.go"
	for _, lexer := range lexers.All() {
		config := lexer.Config()
		for _, glob := range config.Filenames {
			_, err := filepath.Match(glob, filename)
			assert.NoError(t, err)
		}
		for _, glob := range config.AliasFilenames {
			_, err := filepath.Match(glob, filename)
			assert.NoError(t, err)
		}
	}
}

func BenchmarkGet(b *testing.B) {
	for _, name := range []string{"go", "rs", "Makefile", "nosuchlexer"} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				lexers.Get(name)
			}
		})
	}
}

func TestRecordMissingFixture(t *testing.T) {
	t.Setenv("RECORD", "true")
	dir := t.TempDir()
	source := filepath.Join(dir, "new.actual")
	expected := filepath.Join(dir, "new.expected")
	assert.NoError(t, os.WriteFile(source, []byte("value = true\n"), 0600))

	FileTest(t, lexers.Get("toml"), source, expected)

	actual, err := os.ReadFile(expected)
	assert.NoError(t, err)
	var tokens []chroma.Token
	assert.NoError(t, json.Unmarshal(actual, &tokens))
	assert.Equal(t, []chroma.Token{
		{Type: chroma.NameOther, Value: "value"},
		{Type: chroma.Text, Value: " "},
		{Type: chroma.Punctuation, Value: "="},
		{Type: chroma.Text, Value: " "},
		{Type: chroma.KeywordConstant, Value: "true"},
		{Type: chroma.Text, Value: "\n"},
	}, tokens)
}

func FileTest(t *testing.T, lexer chroma.Lexer, sourceFile, expectedFilename string) {
	t.Helper()
	t.Run(lexer.Config().Name+"/"+sourceFile, func(t *testing.T) {
		// Read and tokenise source text.
		sourceBytes, err := os.ReadFile(sourceFile)
		assert.NoError(t, err)
		it, err := lexer.Tokenise(string(sourceBytes))
		assert.NoError(t, err)
		actualTokens := slices.Collect(it)

		// Check for error tokens early
		for _, token := range actualTokens {
			if token.Type == chroma.Error {
				t.Logf("Found Error token in lexer %s output: %s", lexer.Config().Name, repr.String(token))
			}
		}

		// Use a bytes.Buffer to "render" the actual bytes
		var actualBytes bytes.Buffer
		err = formatters.JSON.Format(&actualBytes, nil, chroma.Literator(actualTokens...))
		assert.NoError(t, err)

		expectedBytes, err := os.ReadFile(expectedFilename)
		if !os.IsNotExist(err) || os.Getenv("RECORD") != "true" {
			assert.NoError(t, err)
		}

		// Check that the expected bytes are identical
		if !bytes.Equal(actualBytes.Bytes(), expectedBytes) {
			if os.Getenv("RECORD") == "true" {
				f, err := os.Create(expectedFilename)
				assert.NoError(t, err)
				_, err = f.Write(actualBytes.Bytes())
				assert.NoError(t, err)
				assert.NoError(t, f.Close())
			} else {
				// fail via an assertion of string values for diff output
				assert.Equal(t, string(expectedBytes), actualBytes.String())
			}
		}
	})
}

// Test source files are in the form <key>.<key> and validation data is in the form <key>.<key>.expected.
func TestLexers(t *testing.T) {
	files, err := os.ReadDir("testdata")
	assert.NoError(t, err)

	for _, file := range files {
		// skip text analysis test files
		if file.Name() == "analysis" {
			continue
		}

		if file.IsDir() {
			dirname := filepath.Join("testdata", file.Name())
			lexer := lexers.Get(file.Name())
			assert.NotZero(t, lexer)

			subFiles, err := os.ReadDir(dirname)
			assert.NoError(t, err)

			for _, subFile := range subFiles {
				ext := filepath.Ext(subFile.Name())[1:]
				if ext != "actual" {
					continue
				}

				filename := filepath.Join(dirname, subFile.Name())
				expectedFilename := strings.TrimSuffix(filename, filepath.Ext(filename)) + ".expected"

				lexer = chroma.Coalesce(lexer)
				FileTest(t, lexer, filename, expectedFilename)
			}
		} else {
			ext := filepath.Ext(file.Name())[1:]
			if ext != "actual" {
				continue
			}

			base, _, _ := strings.Cut(strings.TrimSuffix(file.Name(), filepath.Ext(file.Name())), ".")
			lexer := lexers.Get(base)
			assert.NotZero(t, lexer, base)

			filename := filepath.Join("testdata", file.Name())
			expectedFilename := strings.TrimSuffix(filename, filepath.Ext(filename)) + ".expected"

			lexer = chroma.Coalesce(lexer)
			FileTest(t, lexer, filename, expectedFilename)
		}
	}
}

func TestRecordMissingAnalysisFixture(t *testing.T) {
	t.Setenv("RECORD", "true")
	dir := t.TempDir()
	source := filepath.Join(dir, "bash.actual")
	expected := filepath.Join(dir, "bash.expected")
	assert.NoError(t, os.WriteFile(source, []byte("#!/bin/bash\n"), 0600))

	FileTestAnalysis(t, lexers.Get("bash"), source, expected)

	actual, err := os.ReadFile(expected)
	assert.NoError(t, err)
	assert.Equal(t, "1\n", string(actual))
}

func FileTestAnalysis(t *testing.T, lexer chroma.Lexer, actualFilepath, expectedFilepath string) {
	t.Helper()
	t.Run(lexer.Config().Name+"/"+actualFilepath, func(t *testing.T) {
		expectedData, err := os.ReadFile(expectedFilepath)
		if !os.IsNotExist(err) || os.Getenv("RECORD") != "true" {
			assert.NoError(t, err)
		}

		data, err := os.ReadFile(actualFilepath)
		assert.NoError(t, err)

		actual := lexer.AnalyseText(string(data))
		var actualData bytes.Buffer
		fmt.Fprintf(&actualData, "%s\n", strconv.FormatFloat(float64(actual), 'f', -1, 32))

		if !bytes.Equal(expectedData, actualData.Bytes()) {
			if os.Getenv("RECORD") == "true" {
				f, err := os.Create(expectedFilepath)
				assert.NoError(t, err)
				_, err = f.Write(actualData.Bytes())
				assert.NoError(t, err)
				assert.NoError(t, f.Close())
			} else {
				assert.Equal(t, string(expectedData), actualData.String())
			}
		}
	})
}

func TestLexersTextAnalyser(t *testing.T) {
	files, err := filepath.Glob("testdata/analysis/*.actual")
	assert.NoError(t, err)

	for _, actualFilepath := range files {
		filename := filepath.Base(actualFilepath)
		baseFilename := strings.TrimSuffix(filename, filepath.Ext(filename))
		lexerName, _, _ := strings.Cut(baseFilename, ".")

		lexer := lexers.Get(lexerName)
		assert.NotZero(t, lexer, "no lexer found for name %q", lexerName)

		expectedFilepath := "testdata/analysis/" + baseFilename + ".expected"

		FileTestAnalysis(t, lexer, actualFilepath, expectedFilepath)
	}
}
