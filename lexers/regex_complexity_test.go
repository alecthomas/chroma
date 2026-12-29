package lexers

import (
	"math"
	"strings"
	"testing"

	"github.com/alecthomas/assert/v2"
	"github.com/dlclark/regexp2/v2/syntax"

	"github.com/alecthomas/chroma/v3"
)

func TestRegexComplexityPatterns(t *testing.T) {
	tests := []struct {
		name   string
		before string
		after  string
	}{
		{"Desktop", "[-A-Za-z0-9]+=", "(?<![-A-Za-z0-9])[-A-Za-z0-9]+="},
		{"Makefile", `([^\n:]+)(:+)`, `(?<!\w)([^\n:]+)(:+)`},
		{"Systemd", `(.*?)(=)(.*)`, `(?<!\S)(.*?)(=)(.*)`},
		{"Reg", `(.*?)([ \t]*)(=)`, `(?!(?<=[0-9a-fA-F,])[0-9a-fA-F,])(.*?)([ \t]*)(=)`},
		{"SPARQL", `([\p{L}][-_.\p{L}\p{N}]*)?:`, `(?:(?<![\p{L}])([\p{L}][-_.\p{L}\p{N}]*))?:`},
		{"LLVM", `([a-z][\w.$]*|\d+)\s*:`, `((?!(?<=[a-f])[0-9a-f])[a-z][\w.$]*|\d+)\s*:`},
		{"Turtle", `((?:[a-z][\w-]*)?:)`, `((?:(?<![a-z])[a-z][\w-]*)?:)`},
	}
	rescan := map[int]string{0: "repeated failed scan"}
	overlap := map[int]string{0: "overlapping loops"}
	safe := map[int]string{}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, rescan, patternRisks(t, "a", test.before))
			assert.Equal(t, safe, patternRisks(t, "a", test.after))
		})
	}
	t.Run("Devicetree", func(t *testing.T) {
		assert.Equal(t, overlap, patternRisks(t, "a", `([^/*@\s&]+|/)(@?)((?:0x)?[0-9a-fA-F,]*)\s*\{`, `\w+`))
		assert.Equal(t, safe, patternRisks(t, "a", `([^/*@\s&]+|/)(@?)((?<=[@/])(?:0x)?[0-9a-fA-F,]*|)\s*\{`, `\w+`))
	})
	t.Run("LilyPond", func(t *testing.T) {
		const variable = `(?:[^\W\d]|-)+`
		const assignment = `(?=(?:[^\W\d]|[-.])*\s*=)`
		const atomic = "(?>" + variable + ")" + assignment
		assert.Equal(t, overlap, patternRisks(t, "a", variable+assignment, `\w+`))
		assert.Equal(t, rescan, patternRisks(t, "a", atomic, "."))
		assert.Equal(t, safe, patternRisks(t, "a", atomic, `([^\W\d]|-)+?(?=\W|$)`, "."))
	})
	t.Run("Mixed", func(t *testing.T) {
		assert.Equal(t, rescan, patternRisks(t, "a.", `(?<!\w)[^\n:]+:`))
		assert.Equal(t, safe, patternRisks(t, "a.", `.*\.`))
	})
	t.Run("Backtracking", func(t *testing.T) {
		assert.Equal(t, overlap, patternRisks(t, "a", "(a+)+b", "a+"))
		assert.Equal(t, overlap, patternRisks(t, "a", "(a|aa)+b", "a+"))
		assert.Equal(t, safe, patternRisks(t, "a", "(?>a+)a*b", "a+"))
	})
	t.Run("WholeToken", func(t *testing.T) {
		assert.Equal(t, safe, patternRisks(t, "a", "a+=", "a+"))
		assert.Equal(t, safe, patternRisks(t, "a", "a+", "a+a*b"))
		assert.Equal(t, safe, patternRisks(t, " ", `([ \t]*\n|\s+)`))
		assert.Equal(t, safe, patternRisks(t, "a", "a+=", `^\w+$`, "."))
	})
	t.Run("EnsureNL", func(t *testing.T) {
		list := []*chroma.CompiledRule{{Rule: chroma.Rule{Pattern: `.*\n`}}}
		trees := parseRules(t, &chroma.Config{}, list)
		assert.Equal(t, rescan, repetition{period: "a"}.scanRisks(list, trees))
		assert.Equal(t, safe, repetition{period: "a", ensureNL: true}.scanRisks(list, trees))
	})
}

func patternRisks(t *testing.T, period string, patterns ...string) map[int]string {
	t.Helper()
	var list []*chroma.CompiledRule
	for _, pattern := range patterns {
		list = append(list, &chroma.CompiledRule{Rule: chroma.Rule{Pattern: pattern}})
	}
	return repetition{period: period}.scanRisks(list, parseRules(t, &chroma.Config{}, list))
}

func regexFlags(config *chroma.Config) syntax.RegexOptions {
	var flags syntax.RegexOptions
	if config.CaseInsensitive {
		flags |= syntax.IgnoreCase
	}
	if config.DotAll {
		flags |= syntax.Singleline
	}
	if !config.NotMultiline {
		flags |= syntax.Multiline
	}
	return flags
}

func parseRules(t *testing.T, config *chroma.Config, list []*chroma.CompiledRule) []*syntax.RegexNode {
	t.Helper()
	flags := regexFlags(config)
	var trees []*syntax.RegexNode
	for _, rule := range list {
		tree, err := syntax.Parse(`\G(?:`+rule.Pattern+")", syntax.ParseOptions{RegexOptions: flags})
		assert.NoError(t, err, "%s %q", config.Name, rule.Pattern)
		trees = append(trees, tree.Root)
	}
	return trees
}

// A period represents an arbitrarily long run of an ASCII sequence. Unsupported
// constructs yield unknown so they can't be mistaken for failed matches.
type repetition struct {
	period    string
	ensureNL  bool
	afterLoop bool
}

func (r repetition) scanRisks(rules []*chroma.CompiledRule, trees []*syntax.RegexNode) map[int]string {
	risks := map[int]string{}
	var scans []int
	// Position zero can have different anchors and lookbehinds from the repeating cycle.
	for pos := 0; pos <= len(r.period); pos++ {
		for i, rule := range rules {
			s := r.analyse(trees[i], pos)
			if s.width == miss {
				if s.overlap {
					risks[i] = "overlapping loops"
				} else if s.long && pos > 0 {
					scans = append(scans, i)
				}
				continue
			}
			if s.long || s.width <= 0 || rule.Mutator != nil || s.width > 1 && len(r.period) > 1 {
				return risks
			}
			break
		}
		// With no matching rule, LexerState.Iterator still consumes one error rune.
	}
	for _, i := range scans {
		if risks[i] == "" {
			risks[i] = "repeated failed scan"
		}
	}
	return risks
}

const (
	miss    = -1
	unknown = -2
)

// A long match spans arbitrarily many cycles. Only a backtrackable loop
// can force a second scan for every possible split of that match.
type summary struct {
	width     int
	long      bool
	rewind    bool
	ambiguous bool
	overlap   bool
}

func (r repetition) analyse(n *syntax.RegexNode, pos int) summary {
	period := r.period
	ch := rune(period[pos%len(period)])
	var prev rune
	if pos > 0 {
		prev = rune(period[(pos-1)%len(period)])
	}
	fail := summary{width: miss}
	unsure := summary{width: unknown}
	switch n.T {
	case syntax.NtCapture, syntax.NtGroup, syntax.NtAtomic:
		s := r.analyse(n.Children[0], pos)
		if n.T == syntax.NtAtomic && s.width >= 0 {
			s.rewind = false
			s.ambiguous = false
			s.overlap = false
		}
		return s
	case syntax.NtConcatenate:
		return r.sequence(n.Children, pos)
	case syntax.NtAlternate:
		best := fail
		for _, child := range n.Children {
			s := r.analyse(child, pos)
			switch {
			case best.width >= 0:
				if s.width >= 0 && s.width != best.width {
					best.ambiguous = true
				}
			case s.width == miss:
				best.long = best.long || s.long
				best.overlap = best.overlap || s.overlap
			default:
				best = s
				if s.width == unknown {
					return unsure
				}
			}
		}
		return best
	case syntax.NtPosLook, syntax.NtNegLook:
		child := n.Children[0]
		if child.Options&syntax.RightToLeft != 0 {
			if !child.IsOneFamily() && !child.IsNotoneFamily() && !child.IsSetFamily() {
				return unsure
			}
			if pos == 0 {
				if n.T == syntax.NtNegLook {
					return summary{}
				}
				return fail
			}
			pos--
		}
		s := r.analyse(child, pos)
		if s.width == unknown {
			return unsure
		}
		if (s.width == miss) == (n.T == syntax.NtPosLook) {
			s.width = miss
			return s
		}
		return summary{}
	case syntax.NtEmpty, syntax.NtStart, syntax.NtUpdateBumpalong:
		return summary{}
	case syntax.NtBoundary, syntax.NtNonboundary:
		if (syntax.IsWordChar(ch) != syntax.IsWordChar(prev)) == (n.T == syntax.NtBoundary) {
			return summary{}
		}
		return fail
	case syntax.NtBol, syntax.NtBeginning:
		if pos == 0 {
			return summary{}
		}
		return fail
	case syntax.NtEnd, syntax.NtEndZ, syntax.NtEol:
		if r.afterLoop {
			return unsure
		}
		return fail
	case syntax.NtMulti:
		for i, r := range n.Str {
			if r != rune(period[(pos+i)%len(period)]) {
				return fail
			}
		}
		return summary{width: len(n.Str)}
	case syntax.NtLoop, syntax.NtLazyloop:
		s := r.analyse(n.Children[0], pos)
		if s.width == miss && n.M == 0 {
			return summary{}
		}
		if s.width <= 0 || n.N == 1 {
			return s
		}
		if n.N != math.MaxInt32 || s.width%len(period) != 0 {
			return unsure
		}
		return summary{width: len(period), long: true, rewind: true, overlap: s.rewind || s.ambiguous}
	}
	return r.character(n, pos)
}

func (r repetition) sequence(children []*syntax.RegexNode, pos int) summary {
	var s summary
	for _, child := range children {
		r.afterLoop = r.afterLoop || s.long
		part := r.analyse(child, pos+s.width)
		if s.long && (part.width > 0 && !part.long || child.T == syntax.NtBoundary || child.T == syntax.NtNegLook) {
			return summary{width: unknown}
		}
		s.overlap = s.overlap || part.overlap || s.rewind && part.long
		s.rewind = s.rewind || part.rewind
		s.ambiguous = s.ambiguous || part.ambiguous
		s.long = s.long || part.long
		if part.width < 0 {
			s.width = part.width
			return s
		}
		s.width += part.width
	}
	return s
}

func (r repetition) character(n *syntax.RegexNode, pos int) summary {
	period := r.period
	if !n.IsOneFamily() && !n.IsNotoneFamily() && !n.IsSetFamily() {
		return summary{width: unknown}
	}
	minimum, maximum := n.M, n.N
	if n.T == syntax.NtOne || n.T == syntax.NtNotone || n.T == syntax.NtSet {
		minimum, maximum = 1, 1
	}
	accepts := func(ch rune) bool {
		return n.IsOneFamily() && n.Ch == ch || n.IsNotoneFamily() && n.Ch != ch || n.IsSetFamily() && n.Set.CharIn(ch)
	}
	for i := range min(len(period), maximum) {
		if !accepts(rune(period[(pos+i)%len(period)])) {
			if i < minimum {
				// Backtracking can place the delimiter anywhere in the cycle or at an appended newline.
				if r.afterLoop && (r.ensureNL && accepts('\n') || strings.ContainsFunc(period, accepts)) {
					return summary{width: unknown}
				}
				return summary{width: miss}
			}
			return summary{width: i}
		}
	}
	if maximum == math.MaxInt32 {
		return summary{width: len(period), long: true, rewind: !n.IsAtomicloopFamily()}
	}
	return summary{width: maximum}
}
