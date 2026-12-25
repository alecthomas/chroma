package chroma

import (
	"testing"
	"unicode/utf8"

	assert "github.com/alecthomas/assert/v2"
	"github.com/dlclark/regexp2/v2"
)

func TestFirstASCIIAdmitsEveryMatch(t *testing.T) {
	patterns := []string{
		`\w+`, `[^a-c]`, `[^\W\d]x*`, `a?b`, `a*`, `(?:a|b*)c`, `(?=a)\w`, `(?!a)\w`, `(?<=^)a`, `^\s*#`, `$`, `\bif\b`,
		`(a)?(?(1)b|c)`, `(?(a)a|b)`, `(?(?=a)a)`, `(a)?(?(1)b)`, `(?:x{0}|y)z?`, `(a|())\2b`, `[a-z-[aeiou]]`, `.`, `\n`, `\p{Lu}`,
		`(?i:k)`, `(?i:[a-f])`, `(?i:straße)`, "(?i:\u212a)", "(?i:\u017f)", `(?>a|ab)`, `a{2,}`, `.*?a`,
	}
	for _, pattern := range patterns {
		for _, flags := range []string{"m", "mi", "mis"} {
			anchored := `\G(?` + flags + `)(?:` + pattern + `)`
			re := regexp2.MustCompile(anchored)
			first := firstASCII(anchored)
			for r := range rune(utf8.RuneSelf) {
				for _, suffix := range []string{"", "a", "bc", "z", "f ", "TRASSE"} {
					match, err := re.FindRunesMatchStartingAt([]rune(string(r)+suffix), 0)
					assert.NoError(t, err)
					assert.True(t, match == nil || first.contains(r), "%s rejects %q", anchored, r)
				}
			}
		}
	}
	assert.False(t, firstASCII(`\G(?m)(?:\bif\b)`).contains('x'))
}
