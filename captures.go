package chroma

import "github.com/dlclark/regexp2/v2"

// captures is how much of a match a rule's Emitter and Mutator can observe.
type captures uint8

const (
	// captureNamed is the zero value so that rules created by mutators get everything.
	captureNamed captures = iota
	captureGroups
	captureWhole
)

// ruleCaptures returns the captures needed by rule, assuming that emitters and
// mutators defined elsewhere use LexerState.NamedGroups.
func ruleCaptures(rule *CompiledRule) captures {
	needs := min(emitterCaptures(rule.Type), mutatorCaptures(rule.Mutator))
	if needs == captureGroups && !denseGroups(rule.Regexp) {
		return captureNamed
	}
	return needs
}

func emitterCaptures(emitter Emitter) captures {
	switch emitter := emitter.(type) {
	case nil, TokenType, *usingEmitter, *usingSelfEmitter:
		return captureWhole
	case *byGroupsEmitter:
		return groupEmitterCaptures(emitter.emitterList)
	case *usingByGroup:
		return groupEmitterCaptures(emitter.Emitters)
	default:
		return captureNamed
	}
}

func groupEmitterCaptures(emitters emitterList) captures {
	needs := captureGroups
	for _, emitter := range emitters {
		needs = min(needs, emitterCaptures(emitter))
	}
	return needs
}

func mutatorCaptures(mutator Mutator) captures {
	switch mutator := mutator.(type) {
	case nil, *pushMutator, *popMutator:
		return captureWhole
	case *multiMutator:
		needs := captureWhole
		for _, m := range mutator.Mutators {
			needs = min(needs, mutatorCaptures(m))
		}
		return needs
	default:
		return captureNamed
	}
}

// denseGroups reports whether groups are numbered without gaps.
func denseGroups(re *regexp2.Regexp) bool {
	for i, number := range re.GetGroupNumbers() {
		if i != number {
			return false
		}
	}
	return true
}
