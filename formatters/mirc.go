package formatters

import (
	"fmt"
	"io"
	"iter"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v3"
)

// mIRC extended color codes
var MIRC100 = Register("mirc100", chroma.FormatterFunc(mIRCExtendedColorFormatter))

// mIRC16m is a true-colour formatter.
var MIRC16m = Register("mirc16m", chroma.FormatterFunc(mIRCHexColorFormatter))

var (
	mircIndexedBackground = regexp.MustCompile(`^,[0-9]`)
	mircHexBackground     = regexp.MustCompile(`^,[0-9a-fA-F]{6}`)
)

// Print the text with the given formatting, resetting the formatting at the end
// of each line and resuming it on the next line.
//
// This way, a pager (like https://github.com/walles/moar for example) can show
// any line in the output by itself, and it will get the right formatting.
func mIRCwriteToken(w io.Writer, formatting string, text string, backgroundPattern *regexp.Regexp) error {
	if formatting == "" {
		_, err := io.WriteString(w, text)
		return err
	}

	writeLine := func(line, ending string) error {
		if _, err := io.WriteString(w, formatting); err != nil {
			return err
		}
		if backgroundPattern != nil && strings.HasPrefix(line, ",") && backgroundPattern.MatchString(line) {
			// Two bold toggles end the foreground code without changing the style.
			if _, err := io.WriteString(w, "\x02\x02"); err != nil {
				return err
			}
		}
		if _, err := io.WriteString(w, line); err != nil {
			return err
		}
		if _, err := io.WriteString(w, "\x0f"); err != nil {
			return err
		}
		if ending != "" {
			if _, err := io.WriteString(w, ending); err != nil {
				return err
			}
		}
		return nil
	}

	for start := 0; start < len(text); {
		nlOff := strings.IndexByte(text[start:], '\n')
		if nlOff < 0 {
			return writeLine(text[start:], "")
		}

		nlPos := start + nlOff
		lineEnd := nlPos
		if lineEnd > start && text[lineEnd-1] == '\r' {
			lineEnd--
		}

		if err := writeLine(text[start:lineEnd], text[lineEnd:nlPos+1]); err != nil {
			return err
		}
		start = nlPos + 1
	}
	return nil
}

// mIRCColor represents a pre-parsed IRC color for fast distance calculations.
type mIRCColor struct {
	Code    string
	R, G, B int
}

// Precalculate the palette on first access and cache the returned slice.
var getMIRCPalette = sync.OnceValue(func() []mIRCColor {
	// 00-98 raw hex codes
	rawColors := []string{
		// 00-15
		"FFFFFF", "000000", "00007F", "009300", "FF0000", "7F0000", "9C009C", "FC7F00",
		"FFFF00", "00FC00", "009393", "00FFFF", "0000FC", "FF00FF", "7F7F7F", "D2D2D2",
		// 16-31
		"470000", "472100", "474700", "324700", "004700", "00472C", "004747", "002747",
		"000047", "2E0047", "470047", "47002A", "740000", "743A00", "747400", "517400",
		// 32-47
		"007400", "007449", "007474", "004074", "000074", "4B0074", "740074", "740045",
		"B50000", "B56300", "B5B500", "7DB500", "00B500", "00B571", "00B5B5", "0063B5",
		// 48-63
		"0000B5", "7500B5", "B500B5", "B5006B", "FF0000", "FF8C00", "FFFF00", "B2FF00",
		"00FF00", "00FFA0", "00FFFF", "008CFF", "0000FF", "A500FF", "FF00FF", "FF0098",
		// 64-79
		"FF5959", "FFB459", "FFFF71", "CFFF60", "6FFF6F", "65FFC9", "6DFFFF", "59B4FF",
		"5959FF", "C459FF", "FF66FF", "FF59BC", "FF9C9C", "FFD39C", "FFFF9C", "E2FF9C",
		// 80-95
		"9CFF9C", "9CFFDB", "9CFFFF", "9CD3FF", "9C9CFF", "DC9CFF", "FF9CFF", "FF94D3",
		"000000", "131313", "282828", "363636", "4D4D4D", "656565", "818181", "9F9F9F",
		// 96-98
		"BCBCBC", "E2E2E2", "FFFFFF",
	}

	// Use a map to track and exclude duplicates.
	// Because we iterate from 0 to 98, standard codes (0-15) are saved first.
	seenHex := make(map[string]bool)
	var palette []mIRCColor

	for i, hex := range rawColors {
		if seenHex[hex] {
			continue
		}
		seenHex[hex] = true

		r, _ := strconv.ParseInt(hex[0:2], 16, 32)
		g, _ := strconv.ParseInt(hex[2:4], 16, 32)
		b, _ := strconv.ParseInt(hex[4:6], 16, 32)

		palette = append(palette, mIRCColor{
			Code: fmt.Sprintf("%02d", i),
			R:    int(r), G: int(g), B: int(b),
		})
	}

	return palette
})

// FindClosestIRCColor uses the precalculated palette to quickly find the nearest match.
func findClosestIRCColor(hexColor string) string {
	hexColor = strings.ToUpper(strings.TrimPrefix(hexColor, "#"))
	if len(hexColor) != 6 {
		return "01"
	}

	r64, _ := strconv.ParseInt(hexColor[0:2], 16, 32)
	g64, _ := strconv.ParseInt(hexColor[2:4], 16, 32)
	b64, _ := strconv.ParseInt(hexColor[4:6], 16, 32)

	return findClosestIRCColorRGB(int(r64), int(g64), int(b64))
}

func findClosestIRCColorRGB(r1, g1, b1 int) string {
	palette := getMIRCPalette()

	minDist := math.MaxInt32
	bestCode := "01"

	for _, c := range palette {
		// Calculate the mean red level to adjust weights dynamically
		rMean := (r1 + c.R) / 2

		rDiff := r1 - c.R
		gDiff := g1 - c.G
		bDiff := b1 - c.B

		// "Redmean" perceptual distance approximation.
		// This heavily weights Green (which controls perceived luminosity) and
		// dynamically scales Red/Blue weighting based on how bright the red channel is.
		dist := (((512 + rMean) * rDiff * rDiff) >> 8) + (4 * gDiff * gDiff) + (((767 - rMean) * bDiff * bDiff) >> 8)

		if dist == 0 {
			return c.Code
		}

		if dist < minDist {
			minDist = dist
			bestCode = c.Code
		}
	}

	return bestCode
}

type mIRCThemeKey struct {
	style *chroma.Style
	hex   bool
}

type mIRCThemeEntry struct {
	formatting        string
	backgroundPattern *regexp.Regexp
}

const mIRCStyleCacheLimit = 32

var (
	mIRCThemeMu    sync.RWMutex
	mIRCThemeCache = make(map[mIRCThemeKey]map[chroma.TokenType]mIRCThemeEntry)
)

func mIRCEntryFormatting(entry chroma.StyleEntry, hex bool) mIRCThemeEntry {
	if entry.IsZero() {
		return mIRCThemeEntry{}
	}

	var (
		b                 strings.Builder
		backgroundPattern *regexp.Regexp
	)
	if entry.Bold == chroma.Yes {
		b.WriteByte('\x02')
	}
	if entry.Underline == chroma.Yes {
		b.WriteByte('\x1f')
	}
	if entry.Italic == chroma.Yes {
		b.WriteByte('\x1d')
	}
	if entry.Colour.IsSet() {
		if hex {
			fmt.Fprintf(&b, "\x04%02X%02X%02X", entry.Colour.Red(), entry.Colour.Green(), entry.Colour.Blue())
			if entry.Background.IsSet() {
				fmt.Fprintf(&b, ",%02X%02X%02X", entry.Background.Red(), entry.Background.Green(), entry.Background.Blue())
			} else {
				backgroundPattern = mircHexBackground
			}
		} else {
			b.WriteByte('\x03')
			b.WriteString(findClosestIRCColorRGB(int(entry.Colour.Red()), int(entry.Colour.Green()), int(entry.Colour.Blue())))
			if entry.Background.IsSet() {
				b.WriteByte(',')
				b.WriteString(findClosestIRCColorRGB(int(entry.Background.Red()), int(entry.Background.Green()), int(entry.Background.Blue())))
			} else {
				backgroundPattern = mircIndexedBackground
			}
		}
	}

	return mIRCThemeEntry{formatting: b.String(), backgroundPattern: backgroundPattern}
}

func mIRCStyleToEscapeSequence(style *chroma.Style, hex bool) map[chroma.TokenType]mIRCThemeEntry {
	key := mIRCThemeKey{style: style, hex: hex}

	mIRCThemeMu.RLock()
	cached := mIRCThemeCache[key]
	mIRCThemeMu.RUnlock()
	if cached != nil {
		return cached
	}

	cleared := clearBackground(style)
	types := cleared.Types()
	out := make(map[chroma.TokenType]mIRCThemeEntry, len(types))
	for _, ttype := range types {
		out[ttype] = mIRCEntryFormatting(cleared.Get(ttype), hex)
	}

	mIRCThemeMu.Lock()
	if len(mIRCThemeCache) < mIRCStyleCacheLimit {
		mIRCThemeCache[key] = out
	}
	mIRCThemeMu.Unlock()

	return out
}

func mIRCFormat(w io.Writer, style *chroma.Style, it iter.Seq[chroma.Token], hex bool) error {
	theme := mIRCStyleToEscapeSequence(style, hex)
	for token := range it {
		entry, ok := chroma.Lookup(theme, token.Type)
		if !ok {
			if entry, ok = theme[chroma.Text]; !ok {
				entry = theme[chroma.Background]
			}
		}
		if err := mIRCwriteToken(w, entry.formatting, token.Value, entry.backgroundPattern); err != nil {
			return err
		}
	}
	return nil
}

func mIRCExtendedColorFormatter(w io.Writer, style *chroma.Style, it iter.Seq[chroma.Token]) error {
	return mIRCFormat(w, style, it, false)
}

func mIRCHexColorFormatter(w io.Writer, style *chroma.Style, it iter.Seq[chroma.Token]) error {
	return mIRCFormat(w, style, it, true)
}
