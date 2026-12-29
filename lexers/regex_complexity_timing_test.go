//go:build regex_complexity

package lexers

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"iter"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alecthomas/assert/v2"

	"github.com/alecthomas/chroma/v3"
)

const (
	complexityInputLength = 5000
	tokenisationLimit     = time.Second
)

type complexityInput struct {
	Lexer  string `json:"lexer"`
	State  string `json:"state"`
	Repeat string `json:"repeat"`
}

func TestRegexComplexity(t *testing.T) {
	data, err := os.ReadFile("testdata/regex_complexity.json")
	assert.NoError(t, err)
	var cases []complexityInput
	assert.NoError(t, json.Unmarshal(data, &cases))
	inputs := map[complexityInput]bool{}
	for _, c := range cases {
		if c.Repeat == "" || inputs[c] {
			t.Fatalf("invalid or duplicate complexity input %+v", c)
		}
		inputs[c] = true
	}

	// Delegating lexers hide the regex lexer that processes the outer language.
	for _, entry := range embeddedLexers {
		if entry.config.Delegate == "" {
			continue
		}
		entry.config.Delegate = ""
		lexer, err := chroma.NewXMLLexerFromConfig(&entry.config, embedded, entry.path)
		assert.NoError(t, err)
		lexer.SetRegistry(GlobalLexerRegistry)
		checkComplexity(t, lexer.(*chroma.RegexLexer), inputs)
	}
	for _, lexer := range All() {
		if h, ok := lexer.(*httpBodyContentTyper); ok {
			lexer = h.Lexer
		}
		if rx, ok := lexer.(*chroma.RegexLexer); ok {
			checkComplexity(t, rx, inputs)
		}
	}
	for key := range inputs {
		t.Errorf("unknown complexity input %+v", key)
	}
}

func checkComplexity(t *testing.T, lexer *chroma.RegexLexer, inputs map[complexityInput]bool) {
	t.Helper()
	// Load rules before timing so first-use compilation doesn't affect the result.
	rules, err := lexer.Rules()
	assert.NoError(t, err)
	config := lexer.Config()
	states := expandRules(t, rules)
	for _, state := range slices.Sorted(maps.Keys(states)) {
		list := states[state]
		trees := parseRules(t, config, list)
		for _, period := range []string{"a", "0", " ", "a."} {
			risks := repetition{period: period, ensureNL: config.EnsureNL}.scanRisks(list, trees)
			key := complexityInput{config.Name, state, period}
			if !inputs[key] && len(risks) == 0 {
				continue
			}
			delete(inputs, key)
			name := fmt.Sprintf("%s/%s/%q", config.Name, state, period)
			t.Run(name, func(t *testing.T) {
				count := complexityInputLength / len(period)
				input := strings.Repeat(period, count)
				elapsed, err := timeTokenisation(lexer, state, input)
				if elapsed > tokenisationLimit {
					t.Error(key.timeoutMessage(count, elapsed, err, list, risks))
					return
				}
				assert.NoError(t, err)
			})
		}
	}
}

func (c complexityInput) timeoutMessage(count int, elapsed time.Duration, err error, rules []*chroma.CompiledRule, risks map[int]string) string {
	var msg strings.Builder
	fmt.Fprintf(&msg, "%s state %q exceeded the %s tokenisation limit after %s\n  input (%d characters): strings.Repeat(%q, %d)",
		c.Lexer, c.State, tokenisationLimit, elapsed.Round(time.Microsecond), complexityInputLength, c.Repeat, count)
	if err != nil {
		// regexp2 includes the entire input in timeout errors.
		fmt.Fprintf(&msg, "\n  lexer error: %.240s", err)
	}
	if len(risks) == 0 {
		return msg.String()
	}
	locations := ruleLocations(c.Lexer, c.State)
	msg.WriteString("\n  Static warnings for this input:")
	for _, i := range slices.Sorted(maps.Keys(risks)) {
		pattern := rules[i].Pattern
		fmt.Fprintf(&msg, "\n    %srule %d (%s)  %s", locations[pattern], i, risks[i], pattern)
	}
	return msg.String()
}

// Expanded rule indices don't correspond to source lines. Only link patterns
// declared in this state so an include can't point at an unrelated rule.
func ruleLocations(lexer, state string) map[string]string {
	for _, entry := range embeddedLexers {
		if entry.config.Name != lexer {
			continue
		}
		data, err := embedded.ReadFile(entry.path)
		if err != nil {
			return nil
		}
		locations := map[string]string{}
		decoder := xml.NewDecoder(bytes.NewReader(data))
		var current string
		for {
			token, err := decoder.Token()
			if err != nil {
				return locations
			}
			start, ok := token.(xml.StartElement)
			if !ok {
				continue
			}
			for _, attr := range start.Attr {
				switch {
				case start.Name.Local == "state" && attr.Name.Local == "name":
					current = attr.Value
				case current == state && start.Name.Local == "rule" && attr.Name.Local == "pattern":
					line, _ := decoder.InputPos()
					locations[attr.Value] = fmt.Sprintf("lexers/%s:%d  ", entry.path, line)
				}
			}
		}
	}
	return nil
}

func timeTokenisation(lexer chroma.Lexer, state, input string) (time.Duration, error) {
	start := time.Now()
	tokens, err := lexer.Tokenise(input, chroma.WithState(state))
	if err != nil {
		return time.Since(start), err
	}
	// Stop at the next token boundary so timed-out work can't skew later cases.
	drain := chroma.FormatterFunc(func(_ io.Writer, _ *chroma.Style, tokens iter.Seq[chroma.Token]) error {
		for range tokens {
			if time.Since(start) > tokenisationLimit {
				break
			}
		}
		return nil
	})
	err = drain.Format(io.Discard, nil, tokens)
	return time.Since(start), err
}

// Include order determines which rule advances the lexer after a failed scan.
func expandRules(t *testing.T, rules chroma.Rules) chroma.CompiledRules {
	t.Helper()
	states := chroma.CompiledRules{}
	origin := map[*chroma.CompiledRule]string{}
	for state, list := range rules {
		states[state] = nil
		for _, rule := range list {
			r := &chroma.CompiledRule{Rule: rule}
			origin[r] = state
			states[state] = append(states[state], r)
		}
	}
	for _, state := range slices.Sorted(maps.Keys(states)) {
		for i := 0; i < len(states[state]); {
			if m, ok := states[state][i].Mutator.(chroma.LexerMutator); ok {
				assert.NoError(t, m.MutateLexer(states, state, i))
				continue
			}
			i++
		}
	}

	// Include splices the same rule pointers into callers. Checking fragments in
	// isolation would invent an error fallback where the caller has more rules.
	included := map[string]bool{}
	for state, list := range states {
		for _, rule := range list {
			if source := origin[rule]; source != state && source != "root" {
				included[source] = true
			}
		}
	}
	for state := range included {
		delete(states, state)
	}
	return states
}
