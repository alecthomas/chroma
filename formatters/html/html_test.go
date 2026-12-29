package html

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"testing"

	assert "github.com/alecthomas/assert/v2"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
	"github.com/alecthomas/chroma/v3/styles"
)

func TestLineRangeOptionsDoNotSortCallerSlice(t *testing.T) {
	ranges := [][2]int{{5, 6}, {1, 2}}
	New(HighlightLines(ranges), WithLinePrompts("$", ranges))
	assert.Equal(t, [][2]int{{5, 6}, {1, 2}}, ranges)
}

func TestFormatStyle(t *testing.T) {
	style := "color: #888888;;background-color:  #faffff; ;"
	assert.Equal(t, "color: #888888; background-color: #faffff", formatStyle(style, false))
	assert.Equal(t, "color:#888;background-color:#faffff", formatStyle(style, true))
}

func BenchmarkHTMLFormatter(b *testing.B) {
	formatter := New()
	b.ResetTimer()
	for range b.N {
		it, err := lexers.Get("go").Tokenise("package main\nfunc main()\n{\nprintln(`hello world`)\n}\n")
		assert.NoError(b, err)
		err = formatter.Format(io.Discard, styles.Fallback, it)
		assert.NoError(b, err)
	}
}

func TestSplitTokensIntoLines(t *testing.T) {
	in := []chroma.Token{
		{Value: "hello", Type: chroma.NameKeyword},
		{Value: " world\nwhat?\n", Type: chroma.NameKeyword},
	}
	expected := [][]chroma.Token{
		{
			{Type: chroma.NameKeyword, Value: "hello"},
			{Type: chroma.NameKeyword, Value: " world\n"},
		},
		{
			{Type: chroma.NameKeyword, Value: "what?\n"},
		},
	}
	actual := slices.Collect(chroma.SplitTokensIntoLines(slices.Values(in)))
	assert.Equal(t, expected, actual)

	in = []chroma.Token{
		{Value: "func", Type: chroma.KeywordDeclaration},
		{Value: " ", Type: chroma.TextWhitespace},
		{Value: "main", Type: chroma.NameFunction},
		{Value: "()", Type: chroma.Punctuation},
		{Value: " ", Type: chroma.TextWhitespace},
		{Value: "{", Type: chroma.Punctuation},
		{Value: "\n\t", Type: chroma.TextWhitespace},
		{Value: "println", Type: chroma.NameBuiltin},
		{Value: "(", Type: chroma.Punctuation},
		{Value: `"mark this"`, Type: chroma.LiteralString},
		{Value: ")", Type: chroma.Punctuation},
		{Value: "\n", Type: chroma.TextWhitespace},
		{Value: "}", Type: chroma.Punctuation},
		{Value: "\n", Type: chroma.TextWhitespace},
	}
	expected = [][]chroma.Token{
		{
			{Type: chroma.KeywordDeclaration, Value: "func"},
			{Type: chroma.TextWhitespace, Value: " "},
			{Type: chroma.NameFunction, Value: "main"},
			{Type: chroma.Punctuation, Value: "()"},
			{Type: chroma.TextWhitespace, Value: " "},
			{Type: chroma.Punctuation, Value: "{"},
			{Type: chroma.TextWhitespace, Value: "\n"},
		},
		{
			{Type: chroma.TextWhitespace, Value: "\t"},
			{Type: chroma.NameBuiltin, Value: "println"},
			{Type: chroma.Punctuation, Value: "("},
			{Type: chroma.LiteralString, Value: `"mark this"`},
			{Type: chroma.Punctuation, Value: ")"},
			{Type: chroma.TextWhitespace, Value: "\n"},
		},
		{
			{Type: chroma.Punctuation, Value: "}"},
			{Type: chroma.TextWhitespace, Value: "\n"},
		},
	}
	actual = slices.Collect(chroma.SplitTokensIntoLines(slices.Values(in)))
	assert.Equal(t, expected, actual)
}

func TestSplitTokensIntoLinesStopsEarly(t *testing.T) {
	in := chroma.Literator(
		chroma.Token{Type: chroma.NameKeyword, Value: "a\nb\nc\n"},
	)
	var actual [][]chroma.Token
	for line := range chroma.SplitTokensIntoLines(in) {
		actual = append(actual, line)
		if len(actual) == 2 {
			break
		}
	}
	expected := [][]chroma.Token{
		{{Type: chroma.NameKeyword, Value: "a\n"}},
		{{Type: chroma.NameKeyword, Value: "b\n"}},
	}
	assert.Equal(t, expected, actual)
}

func TestFormatterStyleToCSS(t *testing.T) {
	builder := styles.Get("github").Builder()
	builder.Add(chroma.LineHighlight, "bg:#ffffcc")
	builder.Add(chroma.LineNumbers, "bold")
	style, err := builder.Build()
	if err != nil {
		t.Error(err)
	}
	formatter := New(WithClasses(true))
	css := formatter.styleToCSS(style)
	for _, s := range css {
		if strings.HasPrefix(strings.TrimSpace(s), ";") {
			t.Errorf("rule starts with semicolon - expected valid css rule without semicolon: %v", s)
		}
	}
}

func TestClassPrefix(t *testing.T) {
	wantPrefix := "some-prefix-"
	withPrefix := New(WithClasses(true), ClassPrefix(wantPrefix))
	noPrefix := New(WithClasses(true))
	for st := range chroma.StandardTypes {
		if noPrefix.class(st) == "" {
			if got := withPrefix.class(st); got != "" {
				t.Errorf("Formatter.class(%v): prefix shouldn't be added to empty classes", st)
			}
		} else if got := withPrefix.class(st); !strings.HasPrefix(got, wantPrefix) {
			t.Errorf("Formatter.class(%v): %q should have a class prefix", st, got)
		}
	}

	var styleBuf bytes.Buffer
	err := withPrefix.WriteCSS(&styleBuf, styles.Fallback)
	assert.NoError(t, err)
	if !strings.Contains(styleBuf.String(), ".some-prefix-chroma ") {
		t.Error("Stylesheets should have a class prefix")
	}
}

func TestTableLineNumberNewlines(t *testing.T) {
	f := New(WithClasses(true), WithLineNumbers(true), LineNumbersInTable(true))
	it, err := lexers.Get("go").Tokenise("package main\nfunc main()\n{\nprintln(`hello world`)\n}\n")
	assert.NoError(t, err)

	var buf bytes.Buffer
	err = f.Format(&buf, styles.Fallback, it)
	assert.NoError(t, err)

	// Don't bother testing the whole output, just verify it's got line numbers
	// in a <pre>-friendly format.
	// Note: placing the newlines inside the <span> lets browser selections look
	// better, instead of "skipping" over the span margin.
	assert.Contains(t, buf.String(), `<span class="lnt">2
</span><span class="lnt">3
</span><span class="lnt">4
</span>`)
}

func TestTabWidthStyle(t *testing.T) {
	f := New(TabWidth(4), WithClasses(false))
	it, err := lexers.Get("bash").Tokenise("echo FOO")
	assert.NoError(t, err)

	var buf bytes.Buffer
	err = f.Format(&buf, styles.Fallback, it)
	assert.NoError(t, err)

	assert.True(t, regexp.MustCompile(`<pre.*style=".*background-color:[^;]+;tab-size:4;[^"]*".+`).MatchString(buf.String()))
}

func TestWithCustomCSS(t *testing.T) {
	f := New(WithClasses(false), WithCustomCSS(map[chroma.TokenType]string{chroma.Line: `display: inline;`}))
	it, err := lexers.Get("bash").Tokenise("echo FOO")
	assert.NoError(t, err)

	var buf bytes.Buffer
	err = f.Format(&buf, styles.Fallback, it)
	assert.NoError(t, err)

	assert.True(t, regexp.MustCompile(`<span style="display:flex;display:inline"><span><span style=".*">echo</span> FOO</span></span>`).MatchString(buf.String()))
}

func TestWithCustomCSSStyleInheritance(t *testing.T) {
	f := New(WithClasses(false), WithCustomCSS(map[chroma.TokenType]string{
		chroma.String:              `background: blue;`,
		chroma.LiteralStringDouble: `color: tomato;`,
	}))
	it, err := lexers.Get("bash").Tokenise(`echo "FOO"`)
	assert.NoError(t, err)

	var buf bytes.Buffer
	err = f.Format(&buf, styles.Fallback, it)
	assert.NoError(t, err)

	assert.True(t, regexp.MustCompile(` <span style=".*;background:blue;color:tomato">&#34;FOO&#34;</span>`).MatchString(buf.String()))
}

func TestWrapLongLines(t *testing.T) {
	f := New(WithClasses(false), WrapLongLines(true))
	it, err := lexers.Get("go").Tokenise("package main\nfunc main()\n{\nprintln(\"hello world\")\n}\n")
	assert.NoError(t, err)

	var buf bytes.Buffer
	err = f.Format(&buf, styles.Fallback, it)
	assert.NoError(t, err)

	assert.True(t, regexp.MustCompile(`<pre.*style=".*white-space:pre-wrap;word-break:break-word"`).MatchString(buf.String()))
}

func TestHighlightLines(t *testing.T) {
	f := New(WithClasses(true), HighlightLines([][2]int{{4, 5}}))
	it, err := lexers.Get("go").Tokenise("package main\nfunc main()\n{\nprintln(\"hello world\")\n}\n")
	assert.NoError(t, err)

	var buf bytes.Buffer
	err = f.Format(&buf, styles.Fallback, it)
	assert.NoError(t, err)

	assert.Contains(t, buf.String(), `<span class="line hl"><span class="cl">`)
}

func TestLinePrompts(t *testing.T) {
	tests := []struct {
		name          string
		options       []Option
		expected      string
		expectedCount int
	}{{
		name: "Classes",
		options: []Option{
			WithClasses(true),
			WithLinePrompts(`user<host>$`, [][2]int{{1, 1}, {3, 3}}),
		},
		expected:      `<span class="line"><span class="cl"><span class="gp">user&lt;host&gt;$</span>`,
		expectedCount: 2,
	}, {
		name: "InlineStyles",
		options: []Option{
			WithLinePrompts(`user<host>$`, [][2]int{{1, 1}, {3, 3}}),
		},
		expected:      `<span style="white-space:pre;-webkit-user-select:none;user-select:none;margin-right:0.4em`,
		expectedCount: 2,
	}, {
		name: "LineNumbers",
		options: []Option{
			WithClasses(true),
			WithLineNumbers(true),
			WithLinePrompts(`>>>`, [][2]int{{2, 2}}),
		},
		expected:      `<span class="line"><span class="ln">2</span><span class="cl"><span class="gp">&gt;&gt;&gt;</span>`,
		expectedCount: 1,
	}}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := New(tt.options...)
			it, err := lexers.Get("bash").Tokenise("echo FOO\necho BAR\necho BAZ")
			assert.NoError(t, err)

			var buf bytes.Buffer
			err = f.Format(&buf, styles.Fallback, it)
			assert.NoError(t, err)

			assert.Equal(t, tt.expectedCount, strings.Count(buf.String(), tt.expected))
		})
	}
}

func TestLineNumbers(t *testing.T) {
	f := New(WithClasses(true), WithLineNumbers(true))
	it, err := lexers.Get("bash").Tokenise("echo FOO")
	assert.NoError(t, err)

	var buf bytes.Buffer
	err = f.Format(&buf, styles.Fallback, it)
	assert.NoError(t, err)

	assert.Contains(t, buf.String(), `<span class="line"><span class="ln">1</span><span class="cl"><span class="nb">echo</span> FOO</span></span>`)
}

func TestPreWrapper(t *testing.T) {
	f := New(Standalone(true), WithClasses(true))
	it, err := lexers.Get("bash").Tokenise("echo FOO")
	assert.NoError(t, err)

	var buf bytes.Buffer
	err = f.Format(&buf, styles.Fallback, it)
	assert.NoError(t, err)

	assert.True(t, regexp.MustCompile("<body class=\"bg\">\n<pre.*class=\"chroma\"><code><span class=\"line\"><span class=\"cl\"><span class=\"nb\">echo</span> FOO</span></span></code></pre>\n</body>\n</html>").MatchString(buf.String()))
	assert.True(t, regexp.MustCompile(`\.bg { .+ }`).MatchString(buf.String()))
	assert.True(t, regexp.MustCompile(`\.chroma { .+ }`).MatchString(buf.String()))
}

func TestLinkeableLineNumbers(t *testing.T) {
	f := New(WithClasses(true), WithLineNumbers(true), WithLinkableLineNumbers(true, "line"), WithClasses(false))
	it, err := lexers.Get("go").Tokenise("package main\nfunc main()\n{\nprintln(\"hello world\")\n}\n")
	assert.NoError(t, err)

	var buf bytes.Buffer
	err = f.Format(&buf, styles.Fallback, it)
	assert.NoError(t, err)

	assert.Contains(t, buf.String(), `id="line1"><a style="outline:none;text-decoration:none;color:inherit" href="#line1">1</a>`)
	assert.Contains(t, buf.String(), `id="line5"><a style="outline:none;text-decoration:none;color:inherit" href="#line5">5</a>`)
}

func TestTableLinkeableLineNumbers(t *testing.T) {
	f := New(Standalone(true), WithClasses(true), WithLineNumbers(true), LineNumbersInTable(true), WithLinkableLineNumbers(true, "line"))
	it, err := lexers.Get("go").Tokenise("package main\nfunc main()\n{\nprintln(`hello world`)\n}\n")
	assert.NoError(t, err)

	var buf bytes.Buffer
	err = f.Format(&buf, styles.Fallback, it)
	assert.NoError(t, err)

	assert.Contains(t, buf.String(), `id="line1"><a class="lnlinks" href="#line1">1</a>`)
	assert.Contains(t, buf.String(), `id="line5"><a class="lnlinks" href="#line5">5</a>`)
	assert.Contains(t, buf.String(), `/* LineLink */ .chroma .lnlinks { outline: none; text-decoration: none; color: inherit }`, buf.String())
}

func TestTableLineNumberSpacing(t *testing.T) {
	testCases := []struct {
		baseLineNumber int
		expectedBuf    string
	}{{
		7,
		`<span class="lnt"> 7
</span><span class="lnt"> 8
</span><span class="lnt"> 9
</span><span class="lnt">10
</span><span class="lnt">11
</span>`,
	}, {
		6,
		`<span class="lnt"> 6
</span><span class="lnt"> 7
</span><span class="lnt"> 8
</span><span class="lnt"> 9
</span><span class="lnt">10
</span>`,
	}, {
		5,
		`<span class="lnt">5
</span><span class="lnt">6
</span><span class="lnt">7
</span><span class="lnt">8
</span><span class="lnt">9
</span>`,
	}}
	for i, testCase := range testCases {
		f := New(
			WithClasses(true),
			WithLineNumbers(true),
			LineNumbersInTable(true),
			BaseLineNumber(testCase.baseLineNumber),
		)
		it, err := lexers.Get("go").Tokenise("package main\nfunc main()\n{\nprintln(`hello world`)\n}\n")
		assert.NoError(t, err)
		var buf bytes.Buffer
		err = f.Format(&buf, styles.Fallback, it)
		assert.NoError(t, err, "Test Case %d", i)
		assert.Contains(t, buf.String(), testCase.expectedBuf, "Test Case %d", i)
	}
}

// https://github.com/alecthomas/chroma/issues/722
func TestTableLineNumberRowHeight(t *testing.T) {
	t.Run("Classes", func(t *testing.T) {
		f := New(WithClasses(true), WithLineNumbers(true), LineNumbersInTable(true), HighlightLines([][2]int{{2, 2}}))
		var buf bytes.Buffer
		err := f.WriteCSS(&buf, styles.Fallback)
		assert.NoError(t, err)
		// Unhighlighted row: .lnt is the row and needs its own flex box.
		assert.Contains(t, buf.String(), ".chroma .lnt { display: flex;")
		// Highlighted row: .hl (not .lnt) is the row.
		assert.Contains(t, buf.String(), ".chroma .hl { display: flex;")
	})

	t.Run("InlineStyles", func(t *testing.T) {
		f := New(WithLineNumbers(true), LineNumbersInTable(true), HighlightLines([][2]int{{2, 2}}))
		it, err := lexers.Get("go").Tokenise("package main\nfunc main()\n{\nprintln(`hello world`)\n}\n")
		assert.NoError(t, err)
		var buf bytes.Buffer
		err = f.Format(&buf, styles.Fallback, it)
		assert.NoError(t, err)
		// Unhighlighted row.
		assert.Contains(t, buf.String(), `<span style="display:flex;white-space:pre;`)
		// Highlighted row: the .hl-equivalent wrapping span gets the flex box.
		assert.Contains(t, buf.String(), `<span style="display:flex;background-color:`)
	})
}

func TestWithPreWrapper(t *testing.T) {
	wrapper := preWrapper{
		start: func(code bool, styleAttr string) string {
			return fmt.Sprintf("<foo%s id=\"code-%t\">", styleAttr, code)
		},
		end: func(code bool) string {
			return "</foo>"
		},
	}

	format := func(f *Formatter) string {
		it, err := lexers.Get("bash").Tokenise("echo FOO")
		assert.NoError(t, err)

		var buf bytes.Buffer
		err = f.Format(&buf, styles.Fallback, it)
		assert.NoError(t, err)

		return buf.String()
	}

	t.Run("Regular", func(t *testing.T) {
		s := format(New(WithClasses(true)))
		assert.Equal(t, s, `<pre class="chroma"><code><span class="line"><span class="cl"><span class="nb">echo</span> FOO</span></span></code></pre>`)
	})

	t.Run("PreventSurroundingPre", func(t *testing.T) {
		s := format(New(PreventSurroundingPre(true), WithClasses(true)))
		assert.Equal(t, s, `<span class="nb">echo</span> FOO`)
	})

	t.Run("InlineCode", func(t *testing.T) {
		s := format(New(InlineCode(true), WithClasses(true)))
		assert.Equal(t, s, `<code class="chroma"><span class="nb">echo</span> FOO</code>`)
	})

	t.Run("InlineCode(false)", func(t *testing.T) {
		s := format(New(InlineCode(false), WithClasses(true)))
		assert.Equal(t, s, `<pre class="chroma"><code><span class="line"><span class="cl"><span class="nb">echo</span> FOO</span></span></code></pre>`)
	})

	t.Run("InlineCode(false) toggled off", func(t *testing.T) {
		s := format(New(InlineCode(true), InlineCode(false), WithClasses(true)))
		assert.Equal(t, s, `<pre class="chroma"><code><span class="line"><span class="cl"><span class="nb">echo</span> FOO</span></span></code></pre>`)
	})

	t.Run("InlineCode(false) with PreventSurroundingPre", func(t *testing.T) {
		s := format(New(PreventSurroundingPre(true), InlineCode(false), WithClasses(true)))
		assert.Equal(t, s, `<span class="nb">echo</span> FOO`)
	})

	t.Run("PreventSurroundingPre and InlineCode in either order", func(t *testing.T) {
		assert.Equal(t, `<span class="nb">echo</span> FOO`, format(New(PreventSurroundingPre(true), InlineCode(true), WithClasses(true))))
		assert.Equal(t, `<span class="nb">echo</span> FOO`, format(New(InlineCode(true), PreventSurroundingPre(true), WithClasses(true))))
	})

	t.Run("Wrapper survives later InlineCode(false)", func(t *testing.T) {
		s := format(New(WithPreWrapper(wrapper), InlineCode(false), PreventSurroundingPre(false), WithClasses(true)))
		assert.Equal(t, `<foo class="chroma" id="code-true"><span class="line"><span class="cl"><span class="nb">echo</span> FOO</span></span></foo>`, s)
	})

	t.Run("InlineCode, inline styles", func(t *testing.T) {
		s := format(New(InlineCode(true)))
		assert.True(t, regexp.MustCompile(`<code style=".+?"><span style=".+?">echo</span> FOO</code>`).MatchString(s))
	})

	t.Run("Wrapper", func(t *testing.T) {
		s := format(New(WithPreWrapper(wrapper), WithClasses(true)))
		assert.Equal(t, s, `<foo class="chroma" id="code-true"><span class="line"><span class="cl"><span class="nb">echo</span> FOO</span></span></foo>`)
	})

	t.Run("Wrapper, LineNumbersInTable", func(t *testing.T) {
		s := format(New(WithPreWrapper(wrapper), WithClasses(true), WithLineNumbers(true), LineNumbersInTable(true)))

		assert.Equal(t, s, `<div class="chroma">
<table class="lntable"><tr><td class="lntd">
<foo class="chroma" id="code-false"><span class="lnt">1
</span></foo></td>
<td class="lntd">
<foo class="chroma" id="code-true"><span class="line"><span class="cl"><span class="nb">echo</span> FOO</span></span></foo></td></tr></table>
</div>
`)
	})
}

func TestReconfigureOptions(t *testing.T) {
	options := []Option{
		WithClasses(true),
		WithLineNumbers(true),
	}

	options = append(options, WithLineNumbers(false))

	f := New(options...)

	it, err := lexers.Get("bash").Tokenise("echo FOO")
	assert.NoError(t, err)

	var buf bytes.Buffer
	err = f.Format(&buf, styles.Fallback, it)

	assert.NoError(t, err)
	assert.Equal(t, `<pre class="chroma"><code><span class="line"><span class="cl"><span class="nb">echo</span> FOO</span></span></code></pre>`, buf.String())
}

func TestWriteCssWithAllClasses(t *testing.T) {
	formatter := New(WithAllClasses(true))

	var buf bytes.Buffer
	err := formatter.WriteCSS(&buf, styles.Fallback)

	assert.NoError(t, err)
	assert.NotContains(t, buf.String(), ".chroma . {", "Generated css doesn't contain invalid css")
}

func TestWriteCssWithAllClassesGithubDark(t *testing.T) {
	formatter := New(WithAllClasses(true))

	var buf bytes.Buffer
	err := formatter.WriteCSS(&buf, styles.Get("github-dark"))

	assert.NoError(t, err)
	assert.Contains(t, buf.String(), ".chroma .nx")
}

func TestModeClassOnWrapper(t *testing.T) {
	tests := []struct {
		name      string
		styleName string
		wantClass string
	}{
		{"LightStyle", "github", `class="chroma light"`},
		{"DarkStyle", "github-dark", `class="chroma dark"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := New(WithClasses(true), WithModeClasses(true))
			it, err := lexers.Get("bash").Tokenise("echo FOO")
			assert.NoError(t, err)
			var buf bytes.Buffer
			err = f.Format(&buf, styles.Get(tt.styleName), it)
			assert.NoError(t, err)
			assert.Contains(t, buf.String(), tt.wantClass)
		})
	}
}

func TestModeClassWithPrefix(t *testing.T) {
	f := New(WithClasses(true), WithModeClasses(true), ClassPrefix("c-"))
	it, err := lexers.Get("bash").Tokenise("echo FOO")
	assert.NoError(t, err)
	var buf bytes.Buffer
	err = f.Format(&buf, styles.Get("github"), it)
	assert.NoError(t, err)
	assert.Contains(t, buf.String(), `class="c-chroma c-light"`)
}

func TestTableModeFollowsOuterWrapper(t *testing.T) {
	f := New(WithClasses(true), WithModeClasses(true), ClassPrefix("c-"),
		WithLineNumbers(true), LineNumbersInTable(true), WrapLongLines(true))
	style := styles.Get("github-dark")
	it, err := lexers.Get("go").Tokenise("package main")
	assert.NoError(t, err)
	var buf bytes.Buffer
	assert.NoError(t, f.Format(&buf, style, it))
	assert.Contains(t, buf.String(), `<div class="c-chroma c-dark">`)
	assert.Equal(t, 1, strings.Count(buf.String(), "c-dark"))
	assert.Equal(t, 2, strings.Count(buf.String(), `<pre class="c-chroma">`))

	// Neither column should need its own mode to pick up the other
	// theme's wrapper rules when the outer class changes.
	buf.Reset()
	assert.NoError(t, f.WriteCSS(&buf, styles.Get("github")))
	wrapper := regexp.MustCompile(`\.c-chroma\.c-light \.c-lntd > \.c-chroma[^{]*\{[^}]*white-space: pre-wrap`)
	assert.True(t, wrapper.Match(buf.Bytes()))
}

func TestModeClassAbsentInInlineMode(t *testing.T) {
	f := New()
	it, err := lexers.Get("bash").Tokenise("echo FOO")
	assert.NoError(t, err)
	var buf bytes.Buffer
	err = f.Format(&buf, styles.Get("github"), it)
	assert.NoError(t, err)
	assert.NotContains(t, buf.String(), `light`)
	assert.NotContains(t, buf.String(), `dark`)
}

func TestWriteCSSModeScoping(t *testing.T) {
	tests := []struct {
		name      string
		styleName string
		selector  string
	}{
		{"Light", "github", ".chroma.light"},
		{"Dark", "github-dark", ".chroma.dark"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := New(WithClasses(true), WithModeClasses(true))
			var buf bytes.Buffer
			err := f.WriteCSS(&buf, styles.Get(tt.styleName))
			assert.NoError(t, err)
			out := buf.String()
			assert.Contains(t, out, tt.selector)
			assert.Contains(t, out, tt.selector+" .k ")
		})
	}
}

func TestStyleCache(t *testing.T) {
	f := New()

	assert.True(t, len(styles.Names()) > styleCacheLimit)

	for _, name := range styles.Names() {
		style := styles.Get(name)
		var buf bytes.Buffer
		err := f.WriteCSS(&buf, style)
		assert.NoError(t, err)
	}

	assert.Equal(t, styleCacheLimit, len(f.styleCache.cache))
}
