package app

import "strings"

// Sentence segmentation for page text. The terminator set is a baseline for
// Japanese prose plus the halfwidth marks that show up in mixed text.
const (
	sentenceTerminators = "。！？．!?"
	// closers belong to the sentence they end: 「行くの。」 must not leave 」 behind.
	closers = "」』）】〉》〕］”’)"
	// speakerChange is the only line break joinWrappedLines leaves in.
	speakerChange = '\n'
)

// SplitSentences segments page text into candidate sentences.
//
//   - Text splits after a run of terminators, together with any closing brackets
//     that follow it, so 「え！？」 stays whole.
//   - Line breaks are layout, not grammar. They never split a sentence, and they
//     disappear between Japanese glyphs so a word that wraps from one column to
//     the next is rejoined (布⏎団 → 布団) before it reaches the analyzer.
//   - One exception: a line ending in 」 followed by a line opening with 「 is two
//     speakers. Novels leave out the 。 there.
//   - Trailing text without a terminator becomes its own candidate.
//   - Empty or whitespace-only text yields nil.
func SplitSentences(text string) []string {
	runes := []rune(joinWrappedLines(text))

	var out []string
	emit := func(from, to int) {
		if s := strings.TrimSpace(string(runes[from:to])); s != "" {
			out = append(out, s)
		}
	}

	start := 0
	for i := 0; i < len(runes); i++ {
		if runes[i] == speakerChange {
			emit(start, i)
			start = i + 1
			continue
		}
		if !strings.ContainsRune(sentenceTerminators, runes[i]) {
			continue
		}
		end := i + 1
		for end < len(runes) && strings.ContainsRune(sentenceTerminators+closers, runes[end]) {
			end++
		}
		emit(start, end)
		start, i = end, end-1
	}
	emit(start, len(runes))
	return out
}

// joinWrappedLines undoes line wrapping. Japanese has no inter-word space, so a
// break touching a Japanese glyph is dropped; between other text it is a space.
func joinWrappedLines(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	var prev rune
	for _, line := range strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' }) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		runes := []rune(line)
		if strings.ContainsRune("」』", prev) && strings.ContainsRune("「『", runes[0]) {
			b.WriteRune(speakerChange)
		} else if prev != 0 && !isJPGlyph(prev) && !isJPGlyph(runes[0]) {
			b.WriteByte(' ')
		}
		b.WriteString(line)
		prev = runes[len(runes)-1]
	}
	return b.String()
}
