package app

import (
	"strings"
	"unicode"
)

// RubySpan is a piece of a word with the reading printed above it. Ruby is empty
// for kana, which needs none.
type RubySpan struct {
	Base string
	Ruby string
}

// Furigana splits a word so that readings sit over kanji only, the way books set
// them: 打ち明け + うちあけ → 打(う) ち 明(あ) け.
//
// Kana in the surface must appear literally in the reading, which pins down what
// the kanji between them read as. When the reading does not fit, or fits in more
// than one way, the whole word keeps one reading rather than a guessed split.
func Furigana(surface, reading string) []RubySpan {
	if reading == "" || surface == "" {
		return []RubySpan{{Base: surface}}
	}
	fits := alignRuby(splitKanaRuns(surface), []rune(toHiragana(reading)), 2)
	if len(fits) != 1 {
		return []RubySpan{{Base: surface, Ruby: reading}}
	}
	return fits[0]
}

// alignRuby returns up to limit ways to lay reading over runs.
func alignRuby(runs []string, reading []rune, limit int) [][]RubySpan {
	if len(runs) == 0 {
		if len(reading) == 0 {
			return [][]RubySpan{{}}
		}
		return nil
	}
	head, rest := runs[0], runs[1:]

	var out [][]RubySpan
	tryLen := func(n int, ruby string) {
		for _, tail := range alignRuby(rest, reading[n:], limit-len(out)) {
			out = append(out, append([]RubySpan{{Base: head, Ruby: ruby}}, tail...))
		}
	}

	if isKana([]rune(head)[0]) {
		kana := []rune(toHiragana(head))
		if len(kana) <= len(reading) && string(reading[:len(kana)]) == string(kana) {
			tryLen(len(kana), "")
		}
		return out
	}
	for n := 1; n <= len(reading) && len(out) < limit; n++ {
		tryLen(n, string(reading[:n]))
	}
	return out
}

// splitKanaRuns cuts s wherever it switches between kana and anything else.
func splitKanaRuns(s string) []string {
	var runs []string
	start, prev := 0, false
	for i, r := range s {
		k := isKana(r)
		if i > 0 && k != prev {
			runs = append(runs, s[start:i])
			start = i
		}
		prev = k
	}
	return append(runs, s[start:])
}

func isKana(r rune) bool {
	return r == 'ー' || unicode.In(r, unicode.Hiragana, unicode.Katakana)
}

func toHiragana(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'ァ' && r <= 'ヶ' {
			return r - 0x60
		}
		return r
	}, s)
}
