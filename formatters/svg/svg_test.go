package svg

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"

	assert "github.com/alecthomas/assert/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/styles"
)

func TestWriteFontStyle(t *testing.T) {
	tests := []struct {
		name     string
		format   FontFormat
		expected string
	}{
		{"WOFF", WOFF, "src: url(data:font/woff;charset=utf-8;base64,AAAA) format('woff');\n"},
		{"WOFF2", WOFF2, "src: url(data:font/woff2;charset=utf-8;base64,AAAA) format('woff2');\n"},
		{"TrueType", TrueType, "src: url(data:font/ttf;charset=utf-8;base64,AAAA) format('truetype');\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			f := New(EmbedFont("Test", []byte{0, 0, 0}, test.format))
			w := &strings.Builder{}
			assert.NoError(t, f.writeFontStyle(w))
			assert.Contains(t, w.String(), test.expected)
		})
	}
}

func TestFontFamilyIsEscaped(t *testing.T) {
	for _, test := range []struct{ fontFamily, css string }{
		{`"Fira Code", monospace`, `"Fira Code", monospace`},
		{`Foo & Bar Mono`, `Foo & Bar Mono`},
		{`Foo's Mono`, `Foo\'s Mono`},
		{`Foo\Bar Mono`, `Foo\\Bar Mono`},
	} {
		t.Run(test.fontFamily, func(t *testing.T) {
			w := &strings.Builder{}
			f := New(EmbedFont(test.fontFamily, []byte{0, 0, 0}, WOFF))
			assert.NoError(t, f.Format(w, styles.Get("monokai"),
				chroma.Literator(chroma.Token{Type: chroma.Text, Value: "hi\n"})))
			attr, style := decodeSVG(t, w.String())
			assert.Equal(t, test.fontFamily, attr)
			assert.Contains(t, style, "font-family: '"+test.css+"';")
		})
	}
}

func TestUnsetColoursAreOmitted(t *testing.T) {
	style, err := chroma.NewStyle("bare", chroma.StyleEntries{chroma.Keyword: "bold"})
	assert.NoError(t, err)
	w := &strings.Builder{}
	assert.NoError(t, New().Format(w, style, chroma.Literator(chroma.Token{Type: chroma.Text, Value: "hi\n"})))
	assert.NotContains(t, w.String(), "fill=\"")
	assert.NotContains(t, w.String(), "<rect")
}

func TestLineEndingsDoNotTakeUpColumns(t *testing.T) {
	style, err := chroma.NewStyle("line-ending-background", chroma.StyleEntries{
		chroma.Keyword: "bg:#ff0000",
	})
	assert.NoError(t, err)
	for _, tt := range []struct{ name, ending string }{
		{"LF", "\n"},
		{"CRLF", "\r\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var w strings.Builder
			assert.NoError(t, New().Format(&w, style, chroma.Literator(
				chroma.Token{Type: chroma.Keyword, Value: "x" + tt.ending},
				chroma.Token{Type: chroma.Keyword, Value: tt.ending},
				chroma.Token{Type: chroma.Text, Value: "y"},
			)))
			out := w.String()
			assert.Contains(t, out, `<svg width="8px"`)
			assert.Contains(t, out, `id="x" x="0ch" y="0.250000em" width="1ch"`)
			assert.Equal(t, 1, strings.Count(out, "<rect"))
			assert.Equal(t, 3, strings.Count(out, "<text "))
			assert.Contains(t, out, `xml:space="preserve">x</text>`)
			assert.Contains(t, out, `xml:space="preserve">y</text>`)
		})
	}
}

func decodeSVG(t *testing.T, doc string) (fontFamily, style string) {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(doc))
	dec.Strict = true
	inStyle := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return fontFamily, style
		}
		assert.NoError(t, err, "SVG output is not well-formed XML")
		switch tok := tok.(type) {
		case xml.StartElement:
			inStyle = tok.Name.Local == "style"
			if tok.Name.Local == "g" {
				for _, a := range tok.Attr {
					if a.Name.Local == "font-family" {
						fontFamily = a.Value
					}
				}
			}
		case xml.CharData:
			if inStyle {
				style += string(tok)
			}
		case xml.EndElement:
			inStyle = false
		}
	}
}
