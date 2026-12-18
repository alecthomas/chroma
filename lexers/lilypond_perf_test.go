package lexers_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
)

func TestLilyPondLongTokenIsNotSuperlinear(t *testing.T) {
	lx := lexers.Get("lilypond")
	if lx == nil {
		t.Fatal("no LilyPond lexer registered")
	}
	for _, input := range []string{
		strings.Repeat("a", 2000),
		strings.Repeat("a", 2000) + " ",
	} {
		it, err := lx.Tokenise(input)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan []chroma.Token, 1)
		go func() {
			done <- slices.Collect(it)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("tokenising %d characters of one LilyPond token took longer than 5s", len(input))
		}
	}
}
