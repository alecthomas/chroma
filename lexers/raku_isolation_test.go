package lexers_test

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	assert "github.com/alecthomas/assert/v2"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
)

func collectRaku(lexer chroma.Lexer, src string) ([]chroma.Token, error) {
	it, err := lexer.Tokenise(src)
	if err != nil {
		return nil, err
	}
	return slices.Collect(it), nil
}

func TestRakuRuleIsolation(t *testing.T) {
	lexer := lexers.Get("raku")
	assert.NotZero(t, lexer)

	cleanInputs := []string{"say 1; say 2;\n", "my $r = /a!b/;\n", "m{a/b};\n", "=para\nB<bold> I<italic>\n\n"}
	want := make([][]chroma.Token, len(cleanInputs))
	for i, src := range cleanInputs {
		var err error
		want[i], err = collectRaku(lexer, src)
		assert.NoError(t, err)
	}
	assertClean := func(t *testing.T, label string) {
		t.Helper()
		for i, src := range cleanInputs {
			got, err := collectRaku(lexer, src)
			assert.NoError(t, err)
			assert.Equal(t, want[i], got, "%s corrupted %q", label, src)
		}
	}

	t.Run("Unterminated", func(t *testing.T) {
		for _, src := range []string{"m/:my $x = 1", "m!unterminated", "=para\nB<<bold"} {
			_, err := collectRaku(lexer, src)
			assert.NoError(t, err)
		}
		assertClean(t, "unterminated construct")
	})

	t.Run("EarlyIteratorStop", func(t *testing.T) {
		for _, src := range []string{"m/:my $x = 1;/\n", "m!abc!\n", "=para\nB<<bold>>\n\n"} {
			full, err := collectRaku(lexer, src)
			assert.NoError(t, err)
			for stopAt := 1; stopAt < len(full); stopAt++ {
				it, err := lexer.Tokenise(src)
				assert.NoError(t, err)
				n := 0
				for range it {
					if n++; n == stopAt {
						break
					}
				}
			}
		}
		assertClean(t, "early iterator stop")
	})

	t.Run("NestedUsingSelf", func(t *testing.T) {
		nestedSrc := "m/:my $x = :a(say 1; say 2);/\n"
		tokens, err := collectRaku(lexer, nestedSrc)
		assert.NoError(t, err)
		assert.Equal(t, nestedSrc, chroma.Stringify(tokens...))
		for _, tok := range tokens {
			assert.NotEqual(t, chroma.Error, tok.Type, "unexpected error token %v", tok)
		}
	})
}

func TestRakuConcurrentRuleIsolation(t *testing.T) {
	lexer := lexers.Get("raku")
	assert.NotZero(t, lexer)

	inputs := []string{
		"m{a/b};\n", "s/a/b/;\n",
		"m/:my $x = 1;/\n", "\"hi {$x}\";\n", "token t($x) { \\d+ }\n",
		"=para\nB<bold> I<italic>\n\n",
	}
	want := make([][]chroma.Token, len(inputs))
	for i, src := range inputs {
		var err error
		want[i], err = collectRaku(lexer, src)
		assert.NoError(t, err)
	}

	const workers, iters = 8, 25
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for g := range workers {
		wg.Go(func() {
			for iter := range iters {
				i := (g + iter) % len(inputs)
				got, err := collectRaku(lexer, inputs[i])
				if err != nil {
					errs <- fmt.Errorf("Tokenise(%q): %w", inputs[i], err)
					return
				}
				if !slices.Equal(want[i], got) {
					errs <- fmt.Errorf("Tokenise(%q) corrupted under concurrency", inputs[i])
					return
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}
