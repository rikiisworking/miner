package httpapi

import (
	"html/template"
	"strings"

	"github.com/rikiisworking/miner/internal/app"
)

// templateFuncs are the presentation helpers available to every template.
var templateFuncs = template.FuncMap{
	"furigana":  app.Furigana,
	"highlight": highlight,
	"plural":    plural,
}

// textPart is a run of sentence text, marked when it is a saved word.
type textPart struct {
	Text   string
	Marked bool
}

// highlight cuts a sentence so that every occurrence of a word can be marked.
// Where words overlap at the same position the longest wins.
func highlight(sentence string, words []string) []textPart {
	var parts []textPart
	plain := 0
	for i := 0; i < len(sentence); {
		best := ""
		for _, w := range words {
			if len(w) > len(best) && strings.HasPrefix(sentence[i:], w) {
				best = w
			}
		}
		if best == "" {
			i++
			continue
		}
		if plain < i {
			parts = append(parts, textPart{Text: sentence[plain:i]})
		}
		parts = append(parts, textPart{Text: best, Marked: true})
		i += len(best)
		plain = i
	}
	if plain < len(sentence) {
		parts = append(parts, textPart{Text: sentence[plain:]})
	}
	return parts
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
