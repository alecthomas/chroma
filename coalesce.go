package chroma

import "iter"

// Coalesce is a Lexer interceptor that collapses runs of common types into a single token.
func Coalesce(lexer Lexer) Lexer { return &coalescer{lexer: lexer} }

type coalescer struct{ lexer Lexer }

func (d *coalescer) Config() *Config {
	return d.lexer.Config()
}

func (d *coalescer) AnalyseText(text string) float32 {
	return d.lexer.AnalyseText(text)
}

func (d *coalescer) SetAnalyser(analyser func(text string) float32) Lexer {
	d.lexer.SetAnalyser(analyser)
	return d
}

func (d *coalescer) SetRegistry(registry *LexerRegistry) Lexer {
	d.lexer.SetRegistry(registry)
	return d
}

func (d *coalescer) Tokenise(text string, options ...TokeniseOption) (iter.Seq[Token], error) {
	it, err := d.lexer.Tokenise(text, options...)
	if err != nil {
		return nil, err
	}
	return func(yield func(Token) bool) {
		var prev Token
		// merged holds the value of prev once it spans several tokens.
		var merged []byte
		for token := range it {
			if len(token.Value) == 0 {
				continue
			}
			if prev.Value != "" && prev.Type == token.Type && max(len(prev.Value), len(merged)) < 8192 {
				if len(merged) == 0 {
					merged = append(merged, prev.Value...)
				}
				merged = append(merged, token.Value...)
				continue
			}
			if len(merged) > 0 {
				prev.Value = string(merged)
				merged = merged[:0]
			}
			if prev.Value != "" && !yield(prev) {
				return
			}
			prev = token
		}
		if len(merged) > 0 {
			prev.Value = string(merged)
		}
		if prev.Value != "" {
			yield(prev)
		}
	}, nil
}
