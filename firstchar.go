package chroma

import (
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"github.com/dlclark/regexp2/v2"
	"github.com/dlclark/regexp2/v2/syntax"
)

// firstCharMisses is how often a rule must fail to match before its first
// characters are analysed, as that costs about as much as this many attempts.
const firstCharMisses = 128

// asciiSet is a bitmap of ASCII characters.
type asciiSet [2]uint64

func (s *asciiSet) contains(r rune) bool {
	return s[r>>6]&(1<<(r&63)) != 0
}

// firstCharFilter cheaply rejects positions where a regex anchored with \G cannot match.
type firstCharFilter struct {
	// re is the regex the filter describes, as mutators may replace a rule's Regexp.
	re     *regexp2.Regexp
	misses atomic.Uint32
	// first is nil until the regex has missed often enough.
	first atomic.Pointer[asciiSet]
}

// rejects reports whether re cannot match text starting with r.
func (f *firstCharFilter) rejects(re *regexp2.Regexp, r rune) bool {
	if f == nil || f.re != re || uint32(r) >= utf8.RuneSelf { //nolint:gosec
		return false
	}
	first := f.first.Load()
	return first != nil && !first.contains(r)
}

// missed records that the regex was run without matching.
func (f *firstCharFilter) missed() {
	if f != nil && f.first.Load() == nil && f.misses.Add(1) == firstCharMisses {
		f.first.Store(firstASCII(f.re.String()))
	}
}

// firstASCII returns the ASCII characters that a match of pattern can start
// with, which is all of them if the match can be empty.
func firstASCII(pattern string) *asciiSet {
	all := &asciiSet{^uint64(0), ^uint64(0)}
	tree, err := syntax.Parse(pattern, syntax.ParseOptions{})
	if err != nil {
		return all
	}
	code, err := syntax.Write(tree)
	if err != nil || code.FcPrefix == nil {
		return all
	}
	set := &code.FcPrefix.PrefixSet
	first := &asciiSet{}
	for r := range rune(utf8.RuneSelf) {
		if set.Contains(r) || code.FcPrefix.CaseInsensitive && (set.Contains(unicode.ToLower(r)) || set.Contains(unicode.ToUpper(r))) {
			first[r>>6] |= 1 << (r & 63)
		}
	}
	return first
}
