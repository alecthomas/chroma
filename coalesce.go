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
		var run *tokenRun
		for token := range it {
			if token.Value == "" {
				continue
			}
			if run == nil {
				run = &tokenRun{Token: token}
			} else if run.Type == token.Type && run.size() < 8192 {
				run.append(token.Value)
			} else {
				if !yield(run.flush()) {
					return
				}
				run.Token = token
			}
		}
		if run != nil {
			yield(run.flush())
		}
	}, nil
}

// A run lives in Value until the second token moves it into buf.
type tokenRun struct {
	Token
	buf []byte
}

func (r *tokenRun) size() int {
	return len(r.Value) + len(r.buf)
}

func (r *tokenRun) append(value string) {
	if r.Value != "" {
		r.buf = append(r.buf, r.Value...)
		r.Value = ""
	}
	r.buf = append(r.buf, value...)
}

func (r *tokenRun) flush() Token {
	if len(r.buf) > 0 {
		r.Value = string(r.buf)
		r.buf = r.buf[:0]
	}
	return r.Token
}
