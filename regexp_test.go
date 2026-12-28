package chroma

import (
	"fmt"
	"iter"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	assert "github.com/alecthomas/assert/v2"
	"github.com/dlclark/regexp2/v2"
)

func mustNewLexer(t *testing.T, config *Config, rules Rules) *RegexLexer { // nolint: forbidigo
	t.Helper()
	lexer, err := NewLexer(config, func() Rules {
		return rules
	})
	assert.NoError(t, err)
	return lexer
}

func TestWords(t *testing.T) {
	tests := []struct {
		name           string
		prefix, suffix string
		words          []string
		input          string
		match, word    string
	}{
		{"PrefersLongest", ``, ``, []string{"fo", "foobar", "foo"}, "foobarx", "foobar", "foobar"},
		{"BacktracksToShorterWord", ``, `b`, []string{"a", "ab"}, "ab", "ab", "a"},
		{"EscapesMetacharacters", ``, ``, []string{"1+", "*", "<="}, "1+2", "1+", "1+"},
		{"Multibyte", ``, ``, []string{"über", "übel"}, "übel", "übel", "übel"},
		{"PrefixAndSuffix", `\(`, `\b`, []string{"if", "iff"}, "(iff)", "(iff", "iff"},
		{"NoMatch", ``, `\b`, []string{"car", "cdr"}, "cart", "", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			re := regexp2.MustCompile(`\G`+Words(test.prefix, test.suffix, test.words...), regexp2.None)
			match, err := re.FindStringMatch(test.input)
			assert.NoError(t, err)
			if test.match == "" {
				assert.Zero(t, match)
				return
			}
			assert.NotZero(t, match)
			assert.Equal(t, test.match, match.String())
			assert.Equal(t, test.word, match.GroupByNumber(1).String())
		})
	}
}

func TestNewlineAtEndOfFile(t *testing.T) {
	l := Coalesce(mustNewLexer(t, &Config{EnsureNL: true}, Rules{ // nolint: forbidigo
		"root": {
			{`(\w+)(\n)`, ByGroups(Keyword, Whitespace), nil},
		},
	}))
	it, err := l.Tokenise(`hello`)
	assert.NoError(t, err)
	assert.Equal(t, []Token{{Keyword, "hello"}, {Whitespace, "\n"}}, slices.Collect(it))

	l = Coalesce(mustNewLexer(t, nil, Rules{ // nolint: forbidigo
		"root": {
			{`(\w+)(\n)`, ByGroups(Keyword, Whitespace), nil},
		},
	}))
	it, err = l.Tokenise(`hello`)
	assert.NoError(t, err)
	assert.Equal(t, []Token{{Error, "hello"}}, slices.Collect(it))
}

func TestMatchingAtStart(t *testing.T) {
	l := Coalesce(mustNewLexer(t, &Config{}, Rules{ // nolint: forbidigo
		"root": {
			{`\s+`, Whitespace, nil},
			{`^-`, Punctuation, Push("directive")},
			{`->`, Operator, nil},
		},
		"directive": {
			{"module", NameEntity, Pop(1)},
		},
	}))
	it, err := l.Tokenise(`-module ->`)
	assert.NoError(t, err)
	assert.Equal(t,
		[]Token{{Punctuation, "-"}, {NameEntity, "module"}, {Whitespace, " "}, {Operator, "->"}},
		slices.Collect(it))
}

func TestZeroWidthMatchTerminates(t *testing.T) {
	l := Coalesce(mustNewLexer(t, &Config{}, Rules{ // nolint: forbidigo
		"root": {
			{`a*`, Text, nil},
		},
	}))
	it, err := l.Tokenise("b")
	assert.NoError(t, err)
	assert.Equal(t, []Token{{Error, "b"}}, slices.Collect(it))
}

func TestZeroWidthPushPopCycleTerminates(t *testing.T) {
	lexer := mustNewLexer(t, &Config{Name: "loopy"}, Rules{ // nolint: forbidigo
		"root": {
			{`(?=\S)`, None, Push("a")},
		},
		"a": {
			{`(?=\S)`, None, Push("b")},
		},
		"b": {
			{``, None, Pop(1)},
		},
	})
	it, err := lexer.Tokenise("x")
	assert.NoError(t, err)
	tokens := collectTokensTimeout(t, it, 2*time.Second)
	var got []Token
	for _, tok := range tokens {
		if tok.Value != "" {
			got = append(got, tok)
		}
	}
	assert.Equal(t, []Token{{Error, "x"}}, got)
}

func collectTokensTimeout(t *testing.T, seq iter.Seq[Token], timeout time.Duration) []Token {
	t.Helper()
	done := make(chan []Token, 1)
	go func() {
		done <- slices.Collect(seq)
	}()
	select {
	case tokens := <-done:
		return tokens
	case <-time.After(timeout):
		t.Fatal("Iterator never returned: zero-width push/pop cycle")
		return nil
	}
}

func TestTraceReachesNestedLexers(t *testing.T) {
	inner := mustNewLexer(t, &Config{Name: "inner"}, Rules{"root": {{`\w+`, Name, nil}}})
	outer := mustNewLexer(t, &Config{Name: "outer"}, Rules{
		"root": {{`\[(\w+)\]`, ByGroups(UsingLexer(inner)), nil}},
	})
	var traced []string
	it, err := outer.Tokenise("[a]", WithTrace(func(trace Trace) {
		traced = append(traced, fmt.Sprintf("%s:%s:%d", trace.Lexer, trace.State, trace.Length))
	}))
	assert.NoError(t, err)
	assert.Equal(t, []Token{{Name, "a"}}, slices.Collect(it))
	assert.Equal(t, []string{"outer:root:3", "inner:root:1"}, traced)
}

func TestTokeniseOptions(t *testing.T) {
	l := Coalesce(mustNewLexer(t, &Config{}, Rules{ // nolint: forbidigo
		"root":  {{`(\w+)(\r?\n|\r)`, ByGroups(Keyword, Whitespace), nil}},
		"other": {{`(\w+)(\r?\n|\r)`, ByGroups(Name, Whitespace), nil}},
	}))
	tests := []struct {
		name    string
		options []TokeniseOption
		want    []Token
	}{
		{"Defaults", nil, []Token{{Keyword, "hello"}, {Whitespace, "\n"}, {Keyword, "world"}, {Whitespace, "\n"}}},
		{"PreserveLineEndings", []TokeniseOption{WithEnsureLF(false)}, []Token{{Keyword, "hello"}, {Whitespace, "\r\n"}, {Keyword, "world"}, {Whitespace, "\r"}}},
		{"State", []TokeniseOption{WithState("other")}, []Token{{Name, "hello"}, {Whitespace, "\n"}, {Name, "world"}, {Whitespace, "\n"}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			it, err := l.Tokenise("hello\r\nworld\r", test.options...)
			assert.NoError(t, err)
			assert.Equal(t, test.want, slices.Collect(it))
		})
	}
}

func TestMatchTimeout(t *testing.T) {
	original := MatchTimeout
	t.Cleanup(func() { MatchTimeout = original })
	MatchTimeout = time.Millisecond
	lexer := mustNewLexer(t, &Config{Name: "slow"}, Rules{"root": {{`(a+)+b`, Text, nil}}})
	it, err := lexer.Tokenise(strings.Repeat("a", 64))
	assert.NoError(t, err)
	assert.Equal(t, time.Millisecond, lexer.rules["root"][0].Regexp.MatchTimeout)
	assert.Panics(t, func() {
		for range it {
		}
	})
}

func TestEnsureLFFunc(t *testing.T) {
	tests := []struct{ in, out string }{
		{in: "", out: ""},
		{in: "abc", out: "abc"},
		{in: "\r", out: "\n"},
		{in: "a\r", out: "a\n"},
		{in: "\rb", out: "\nb"},
		{in: "a\rb", out: "a\nb"},
		{in: "\r\n", out: "\n"},
		{in: "a\r\n", out: "a\n"},
		{in: "\r\nb", out: "\nb"},
		{in: "a\r\nb", out: "a\nb"},
		{in: "\r\r\r\n\r", out: "\n\n\n\n"},
	}
	for _, test := range tests {
		out := ensureLF(test.in)
		assert.Equal(t, out, test.out)
	}
}

func TestByGroupNames(t *testing.T) {
	l := Coalesce(mustNewLexer(t, nil, Rules{ // nolint: forbidigo
		"root": {
			{
				`(?<key>\w+)(?<operator>=)(?<value>\w+)`,
				ByGroupNames(map[string]Emitter{
					`key`:      String,
					`operator`: Operator,
					`value`:    String,
				}),
				nil,
			},
		},
	}))
	it, err := l.Tokenise(`abc=123`)
	assert.NoError(t, err)
	assert.Equal(t, []Token{{String, `abc`}, {Operator, `=`}, {String, `123`}}, slices.Collect(it))

	l = Coalesce(mustNewLexer(t, nil, Rules{ // nolint: forbidigo
		"root": {
			{
				`(?<key>\w+)(?<operator>=)(?<value>\w+)`,
				ByGroupNames(map[string]Emitter{
					`key`:   String,
					`value`: String,
				}),
				nil,
			},
		},
	}))
	it, err = l.Tokenise(`abc=123`)
	assert.NoError(t, err)
	assert.Equal(t, []Token{{String, `abc`}, {Error, `=`}, {String, `123`}}, slices.Collect(it))

	l = Coalesce(mustNewLexer(t, nil, Rules{ // nolint: forbidigo
		"root": {
			{
				`(?<key>\w+)=(?<value>\w+)`,
				ByGroupNames(map[string]Emitter{
					`key`:   String,
					`value`: String,
				}),
				nil,
			},
		},
	}))
	it, err = l.Tokenise(`abc=123`)
	assert.NoError(t, err)
	assert.Equal(t, []Token{{String, `abc123`}}, slices.Collect(it))

	l = Coalesce(mustNewLexer(t, nil, Rules{ // nolint: forbidigo
		"root": {
			{
				`(?<key>\w+)(?<op>=)(?<value>\w+)`,
				ByGroupNames(map[string]Emitter{
					`key`:      String,
					`operator`: Operator,
					`value`:    String,
				}),
				nil,
			},
		},
	}))
	it, err = l.Tokenise(`abc=123`)
	assert.NoError(t, err)
	assert.Equal(t, []Token{{String, `abc`}, {Error, `=`}, {String, `123`}}, slices.Collect(it))

	l = Coalesce(mustNewLexer(t, nil, Rules{ // nolint: forbidigo
		"root": {
			{
				`\w+=\w+`,
				ByGroupNames(map[string]Emitter{
					`key`:      String,
					`operator`: Operator,
					`value`:    String,
				}),
				nil,
			},
		},
	}))
	it, err = l.Tokenise(`abc=123`)
	assert.NoError(t, err)
	assert.Equal(t, []Token{{Error, `abc=123`}}, slices.Collect(it))
}

func TestIgnoreToken(t *testing.T) {
	l := Coalesce(mustNewLexer(t, &Config{EnsureNL: true}, Rules{ // nolint: forbidigo
		"root": {
			{`(\s*)(\w+)(?:\1)(\n)`, ByGroups(Ignore, Keyword, Whitespace), nil},
		},
	}))
	it, err := l.Tokenise(`  hello  `)
	assert.NoError(t, err)
	assert.Equal(t, []Token{{Keyword, "hello"}, {TextWhitespace, "\n"}}, slices.Collect(it))
}

func TestPushToUndefinedStateIsAnError(t *testing.T) {
	lexer, err := NewLexer(&Config{Name: "test"}, func() Rules {
		return Rules{
			"root": {
				{`a`, Text, Push("nonexistent")},
			},
		}
	})
	assert.NoError(t, err)
	_, err = lexer.Tokenise("a")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), `invalid push state "nonexistent"`)

	// #pop is a valid pseudo-state and must not be rejected.
	lexer = mustNewLexer(t, &Config{Name: "test"}, Rules{ // nolint: forbidigo
		"root": {
			{`a`, Text, Push("other")},
		},
		"other": {
			{`b`, Text, Push("#pop")},
		},
	})
	it, err := lexer.Tokenise("ab")
	assert.NoError(t, err)
	assert.Equal(t, []Token{{Text, "a"}, {Text, "b"}}, slices.Collect(it))
}

func TestLongTokensMatch(t *testing.T) {
	l := Coalesce(mustNewLexer(t, &Config{}, Rules{ // nolint: forbidigo
		"root": {
			{`"(\\\\|\\"|[^"])*"`, LiteralStringDouble, nil},
			{`/\*(.|\n)*?\*/`, CommentMultiline, nil},
		},
	}))
	for _, token := range []Token{
		{LiteralStringDouble, `"` + strings.Repeat("a", 100_000) + `"`},
		{CommentMultiline, "/*" + strings.Repeat("a\n", 50_000) + "*/"},
	} {
		it, err := l.Tokenise(token.Value)
		assert.NoError(t, err)
		assert.Equal(t, []Token{token}, slices.Collect(it))
	}
}

func TestEnsureNLEmptyStack(t *testing.T) {
	tests := []struct {
		name    string
		pattern string
		input   string
		want    []Token
	}{
		{
			name:    "PopAtEndWithoutTrailingNewline",
			pattern: `hello`,
			input:   "hello",
			want:    []Token{{Keyword, "hello"}},
		},
		{
			name:    "PopMidInputWithoutTrailingNewline",
			pattern: `hel`,
			input:   "hello",
			want:    []Token{{Keyword, "hel"}, {Error, "lo"}},
		},
		{
			name:    "PopConsumingSyntheticNewline",
			pattern: `hello\n`,
			input:   "hello",
			want:    []Token{{Keyword, "hello\n"}},
		},
		{
			name:    "PopMidInputWithRealTrailingNewline",
			pattern: `hel`,
			input:   "hello\n",
			want:    []Token{{Keyword, "hel"}, {Error, "lo\n"}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			l := mustNewLexer(t, &Config{Name: "ensure-nl-empty-stack", EnsureNL: true}, Rules{
				"root": {
					{test.pattern, Keyword, Pop(1)},
				},
			})
			it, err := l.Tokenise(test.input)
			assert.NoError(t, err)
			assert.Equal(t, test.want, slices.Collect(it))
		})
	}
}

func TestMutableRulesDetection(t *testing.T) {
	noopMutator := MutatorFunc(func(*LexerState) error { return nil })
	noopEmitter := EmitterFunc(func(groups []string, _ *LexerState) iter.Seq[Token] {
		return Literator(Token{Text, groups[0]})
	})
	tests := []struct {
		name string
		rule Rule
		want bool
	}{
		{"BuiltinOnly", Rule{`a`, Text, Mutators(Push("root"), Pop(1))}, false},
		{"BuiltinByGroups", Rule{`(a)(b)`, ByGroups(Keyword, UsingSelf("root")), nil}, false},
		{"BuiltinUsing", Rule{`a`, Using("go"), nil}, false},
		{"BuiltinUsingByGroup", Rule{`(a)(b)`, UsingByGroup(1, 2, Text, Text), nil}, false},
		{"CustomMutator", Rule{`a`, Text, noopMutator}, true},
		{"NestedCustomMutator", Rule{`a`, Text, Mutators(Pop(1), noopMutator)}, true},
		{"CustomEmitter", Rule{`a`, noopEmitter, nil}, true},
		{"NestedCustomEmitter", Rule{`(a)(b)`, ByGroups(Text, noopEmitter), nil}, true},
		{"UsingByGroupCustomEmitter", Rule{`(a)(b)`, UsingByGroup(1, 2, Text, noopEmitter), nil}, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			l := mustNewLexer(t, &Config{Name: test.name}, Rules{"root": {test.rule}})
			assert.NoError(t, l.needRules())
			assert.Equal(t, test.want, l.mutableRules)
		})
	}
}

func TestCustomMutatorRulesIsolatedPerTokenise(t *testing.T) {
	bangAsKeyword := &CompiledRule{Rule: Rule{Pattern: `!`, Type: Keyword}, Regexp: regexp2.MustCompile(`\G!`, regexp2.None)}
	dynWord := &CompiledRule{Rule: Rule{Pattern: `\w+`, Type: String, Mutator: Pop(1)}, Regexp: regexp2.MustCompile(`\G\w+`, regexp2.None)}
	lexer := mustNewLexer(t, &Config{Name: "custom-mutator"}, Rules{
		"root": {
			{`\A\z`, nil, nil},
			{`<`, Punctuation, MutatorFunc(func(state *LexerState) error {
				state.Rules["root"][0] = bangAsKeyword
				return nil
			})},
			{`\[([^]]*)\]`, ByGroups(UsingSelf("root")), nil},
			{`@`, Punctuation, MutatorFunc(func(state *LexerState) error {
				state.Rules["dyn"] = []*CompiledRule{dynWord}
				return Push("dyn").Mutate(state)
			})},
			{`!`, Operator, nil},
			{`\w+`, Name, nil},
			{`\s+`, Whitespace, nil},
		},
	})
	collect := func(src string) ([]Token, error) {
		it, err := lexer.Tokenise(src)
		if err != nil {
			return nil, err
		}
		return slices.Collect(it), nil
	}
	cases := []struct {
		src  string
		want []Token
	}{
		{"!", []Token{{Operator, "!"}}},
		{"<!", []Token{{Punctuation, "<"}, {Keyword, "!"}}},
		{"@foo", []Token{{Punctuation, "@"}, {String, "foo"}}},
		{"<[!]!", []Token{{Punctuation, "<"}, {Operator, "!"}, {Keyword, "!"}}},
	}
	assertPristine := func(t *testing.T) {
		t.Helper()
		got, err := collect("!")
		assert.NoError(t, err)
		assert.Equal(t, cases[0].want, got)
		_, hasDyn := lexer.rules["dyn"]
		assert.False(t, hasDyn)
	}

	t.Run("SequentialAndNestedUsingSelf", func(t *testing.T) {
		for _, tc := range cases {
			got, err := collect(tc.src)
			assert.NoError(t, err)
			assert.Equal(t, tc.want, got, tc.src)
			assertPristine(t)
		}
	})
	t.Run("EarlyBreak", func(t *testing.T) {
		for _, src := range []string{"<!", "@foo"} {
			it, err := lexer.Tokenise(src)
			assert.NoError(t, err)
			for range it {
				break
			}
			assertPristine(t)
		}
	})
	t.Run("Concurrent", func(t *testing.T) {
		const workers, iters = 8, 40
		errs := make(chan error, workers)
		var wg sync.WaitGroup
		for g := range workers {
			wg.Go(func() {
				for i := range iters {
					tc := cases[(g+i)%len(cases)]
					got, err := collect(tc.src)
					if err != nil {
						errs <- fmt.Errorf("Tokenise(%q): %w", tc.src, err)
						return
					}
					if !slices.Equal(tc.want, got) {
						errs <- fmt.Errorf("Tokenise(%q) = %v, want %v", tc.src, got, tc.want)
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
	})
}
