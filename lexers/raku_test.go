package lexers

import (
	"slices"
	"sync"
	"testing"

	assert "github.com/alecthomas/assert/v2"

	"github.com/alecthomas/chroma/v3"
)

func TestRakuIsolatedRules(t *testing.T) {
	lexer := Get("raku")
	inputs := []string{
		"say 1; say 2;\n",
		"my $r = /a!b/;\n",
		"m{a/b};\n",
	}

	want := make([][]chroma.Token, len(inputs))
	for i, src := range inputs {
		it, err := lexer.Tokenise(src)
		assert.NoError(t, err)
		want[i] = slices.Collect(it)
	}

	assertUnchanged := func(t *testing.T) {
		t.Helper()
		for i, src := range inputs {
			it, err := lexer.Tokenise(src)
			assert.NoError(t, err)
			assert.Equal(t, want[i], slices.Collect(it), "input %q was corrupted", src)
		}
	}

	t.Run("Unterminated", func(t *testing.T) {
		for _, incomplete := range []string{
			"m/:my $x = 1",
			"m!unterminated",
			"=para\nB<<bold",
		} {
			it, err := lexer.Tokenise(incomplete)
			assert.NoError(t, err)
			_ = slices.Collect(it)
		}
		assertUnchanged(t)
	})

	t.Run("EarlyStop", func(t *testing.T) {
		for _, src := range []string{
			"m/:my $x = 1;/\n",
			"m!abc!\n",
			"=para\nB<<bold>>\n\n",
		} {
			it, err := lexer.Tokenise(src)
			assert.NoError(t, err)
			seen := 0
			for range it {
				seen++
				if seen == 5 {
					break
				}
			}
		}
		assertUnchanged(t)
	})

	t.Run("NestedTokenise", func(t *testing.T) {
		// Inner colon-pair value re-enters root via Nested("root") while the
		// outer :my rule has overridden root[0] with ";".
		src := "m/:my $x = :a(say 1; say 2);/\n"
		it, err := lexer.Tokenise(src)
		assert.NoError(t, err)
		for _, tok := range slices.Collect(it) {
			assert.NotEqual(t, chroma.Error, tok.Type, "unexpected error token %v", tok)
		}
	})
}

func TestRakuConcurrentTokenise(t *testing.T) {
	lexer := Get("raku")
	inputs := []string{
		"m/foo/;\n",
		"m{a/b};\n",
		"s/a/b/;\n",
		"\"hi {$x}\";\n",
		"token t($x) { \\d+ }\n",
		"=para\nB<bold> I<italic>\n\n",
	}

	want := make([][]chroma.Token, len(inputs))
	for i, src := range inputs {
		it, err := lexer.Tokenise(src)
		assert.NoError(t, err)
		want[i] = slices.Collect(it)
	}

	const (
		goroutines = 8
		iterations = 20
	)
	var wg sync.WaitGroup
	errs := make(chan error, goroutines*iterations*len(inputs))
	mismatches := make(chan string, goroutines*iterations*len(inputs))
	for g := range goroutines {
		wg.Go(func() {
			for iter := range iterations {
				idx := (g + iter) % len(inputs)
				it, err := lexer.Tokenise(inputs[idx])
				if err != nil {
					errs <- err
					return
				}
				got := slices.Collect(it)
				if !slices.Equal(want[idx], got) {
					mismatches <- inputs[idx]
					return
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	close(mismatches)

	for err := range errs {
		t.Fatalf("concurrent Tokenise failed: %v", err)
	}
	for src := range mismatches {
		t.Fatalf("concurrent Tokenise returned corrupted tokens for %q", src)
	}
}
