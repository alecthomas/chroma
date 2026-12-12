// Package svg contains an SVG formatter.
package svg

import (
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"iter"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/alecthomas/chroma/v3"
)

// Option sets an option of the SVG formatter.
type Option func(f *Formatter)

// FontFamily sets the font-family.
func FontFamily(fontFamily string) Option { return func(f *Formatter) { f.fontFamily = fontFamily } }

// EmbedFontFile embeds given font file
func EmbedFontFile(fontFamily string, fileName string) (option Option, err error) {
	var format FontFormat
	switch path.Ext(fileName) {
	case ".woff":
		format = WOFF
	case ".woff2":
		format = WOFF2
	case ".ttf":
		format = TrueType
	default:
		return nil, errors.New("unexpected font file suffix")
	}

	var content []byte
	if content, err = os.ReadFile(fileName); err == nil {
		option = EmbedFont(fontFamily, content, format)
	}
	return
}

// EmbedFont embeds the given font file contents in the SVG.
func EmbedFont(fontFamily string, font []byte, format FontFormat) Option {
	return func(f *Formatter) { f.fontFamily = fontFamily; f.embeddedFont = font; f.fontFormat = format }
}

// New SVG formatter.
func New(options ...Option) *Formatter {
	f := &Formatter{fontFamily: "Consolas, Monaco, Lucida Console, Liberation Mono, DejaVu Sans Mono, Bitstream Vera Sans Mono, Courier New, monospace"}
	for _, option := range options {
		option(f)
	}
	return f
}

// Formatter that generates SVG.
type Formatter struct {
	fontFamily   string
	embeddedFont []byte
	fontFormat   FontFormat
}

func (f *Formatter) Format(w io.Writer, style *chroma.Style, iterator iter.Seq[chroma.Token]) (err error) {
	defer func() {
		if perr := recover(); perr != nil {
			if e, ok := perr.(error); ok {
				err = e
			} else {
				err = fmt.Errorf("%v", perr)
			}
		}
	}()
	lines := slices.Collect(chroma.SplitTokensIntoLines(iterator))
	for index, line := range lines {
		lines[index] = stripLineEnding(line)
	}
	return f.writeSVG(w, style, lines)
}

func stripLineEnding(line []chroma.Token) []chroma.Token {
	last := len(line) - 1
	if last < 0 || !strings.HasSuffix(line[last].Value, "\n") {
		return line
	}
	line[last].Value = strings.TrimSuffix(line[last].Value, "\n")
	for last >= 0 && line[last].Value == "" {
		last--
	}
	if last >= 0 {
		line[last].Value = strings.TrimSuffix(line[last].Value, "\r")
		if line[last].Value == "" {
			last--
		}
	}
	return line[:last+1]
}

var svgEscaper = strings.NewReplacer(
	`&`, "&amp;",
	`<`, "&lt;",
	`>`, "&gt;",
	`"`, "&quot;",
	` `, "&#160;",
	`	`, "&#160;&#160;&#160;&#160;",
)

// EscapeString escapes special characters.
func escapeString(s string) string {
	return svgEscaper.Replace(s)
}

// cssStringEscaper escapes a value for a single-quoted CSS string.
var cssStringEscaper = strings.NewReplacer(`\`, `\\`, `'`, `\'`)

func (f *Formatter) writeSVG(w io.Writer, style *chroma.Style, lines [][]chroma.Token) error { // nolint: gocyclo
	svgStyles := f.styleToSVG(style)

	if _, err := fmt.Fprint(w, "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n"+
		"<!DOCTYPE svg PUBLIC \"-//W3C//DTD SVG 1.0//EN\" \"http://www.w3.org/TR/2001/REC-SVG-20010904/DTD/svg10.dtd\">\n"); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "<svg width=\"%dpx\" height=\"%dpx\" xmlns=\"http://www.w3.org/2000/svg\">\n", 8*maxLineWidth(lines), 10+int(16.8*float64(len(lines)+1))); err != nil {
		return err
	}

	if f.embeddedFont != nil {
		if err := f.writeFontStyle(w); err != nil {
			return err
		}
	}

	if bg := style.Get(chroma.Background).Background; bg.IsSet() {
		if _, err := fmt.Fprintf(w, "<rect width=\"100%%\" height=\"100%%\" fill=\"%s\"/>\n", bg); err != nil {
			return err
		}
	}
	fill := ""
	if fg := style.Get(chroma.Text).Colour; fg.IsSet() {
		fill = fmt.Sprintf(" fill=\"%s\"", fg)
	}
	if _, err := fmt.Fprintf(w, "<g font-family=\"%s\" font-size=\"14px\"%s>\n", html.EscapeString(f.fontFamily), fill); err != nil {
		return err
	}

	if err := f.writeTokenBackgrounds(w, lines, style); err != nil {
		return err
	}

	for index, tokens := range lines {
		if _, err := fmt.Fprintf(w, "<text x=\"0\" y=\"%fem\" xml:space=\"preserve\">", 1.2*float64(index+1)); err != nil {
			return err
		}

		for _, token := range tokens {
			text := escapeString(token.String())
			attr, _ := chroma.Lookup(svgStyles, token.Type)
			if attr != "" {
				text = fmt.Sprintf("<tspan %s>%s</tspan>", attr, text)
			}
			if _, err := fmt.Fprint(w, text); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprint(w, "</text>"); err != nil {
			return err
		}
	}

	_, err := fmt.Fprint(w, "\n</g>\n</svg>\n")
	return err
}

func maxLineWidth(lines [][]chroma.Token) int {
	maxWidth := 0
	for _, tokens := range lines {
		length := 0
		for _, token := range tokens {
			length += len(strings.ReplaceAll(token.String(), `	`, "    "))
		}
		if length > maxWidth {
			maxWidth = length
		}
	}
	return maxWidth
}

// There is no background attribute for text in SVG so simply calculate the position and text
// of tokens with a background color that differs from the default and add a rectangle for each before
// adding the token.
func (f *Formatter) writeTokenBackgrounds(w io.Writer, lines [][]chroma.Token, style *chroma.Style) error {
	for index, tokens := range lines {
		lineLength := 0
		for _, token := range tokens {
			length := len(strings.ReplaceAll(token.String(), `	`, "    "))
			tokenBackground := style.Get(token.Type).Background
			if tokenBackground.IsSet() && tokenBackground != style.Get(chroma.Background).Background {
				if _, err := fmt.Fprintf(w, "<rect id=\"%s\" x=\"%dch\" y=\"%fem\" width=\"%dch\" height=\"1.2em\" fill=\"%s\" />\n", escapeString(token.String()), lineLength, 1.2*float64(index)+0.25, length, style.Get(token.Type).Background.String()); err != nil {
					return err
				}
			}
			lineLength += length
		}
	}
	return nil
}

type FontFormat int

// https://transfonter.org/formats
const (
	WOFF FontFormat = iota
	WOFF2
	TrueType
)

// The CSS format() hint differs from the MIME type for TrueType.
var fontFormats = [...]struct{ mime, format string }{
	{"font/woff", "woff"},
	{"font/woff2", "woff2"},
	{"font/ttf", "truetype"},
}

func (f *Formatter) writeFontStyle(w io.Writer) error {
	if _, err := fmt.Fprintf(w, `<style>
@font-face {
	font-family: '%s';
	src: url(data:%s;charset=utf-8;base64,`, html.EscapeString(cssStringEscaper.Replace(f.fontFamily)), fontFormats[f.fontFormat].mime); err != nil {
		return err
	}
	enc := base64.NewEncoder(base64.StdEncoding, w)
	if _, err := enc.Write(f.embeddedFont); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, `) format('%s');
	font-weight: normal;
	font-style: normal;
}
</style>`, fontFormats[f.fontFormat].format)
	return err
}

func (f *Formatter) styleToSVG(style *chroma.Style) map[chroma.TokenType]string {
	converted := map[chroma.TokenType]string{}
	bg := style.Get(chroma.Background)
	// Convert the style.
	for t := range chroma.StandardTypes {
		entry := style.Get(t)
		if t != chroma.Background {
			entry = entry.Sub(bg)
		}
		if entry.IsZero() {
			continue
		}
		converted[t] = StyleEntryToSVG(entry)
	}
	return converted
}

// StyleEntryToSVG converts a chroma.StyleEntry to SVG attributes.
func StyleEntryToSVG(e chroma.StyleEntry) string {
	var styles []string

	if e.Colour.IsSet() {
		styles = append(styles, "fill=\""+e.Colour.String()+"\"")
	}
	if e.Bold == chroma.Yes {
		styles = append(styles, "font-weight=\"bold\"")
	}
	if e.Italic == chroma.Yes {
		styles = append(styles, "font-style=\"italic\"")
	}
	if e.Underline == chroma.Yes {
		styles = append(styles, "text-decoration=\"underline\"")
	}
	return strings.Join(styles, " ")
}
