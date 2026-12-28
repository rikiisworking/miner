package app

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rikiisworking/miner/internal/ports"
)

// Box is a rectangle normalized to 0–1 of the page image, so it is independent
// of the size the image is displayed at.
type Box struct {
	X, Y, W, H float64
}

// SentenceRegion is where one sentence sits on the page: one box per printed
// line it touches, in reading order. A sentence that starts halfway down one
// column and ends partway into the next has two boxes, not one rectangle that
// also covers its neighbours.
type SentenceRegion struct {
	Text  string
	Boxes []Box
}

// MapLinesToSentenceRegions locates each sentence on the page.
//
// OCR reports one box per printed line, but sentences start and end mid-line. So
// the lines are concatenated into one stream, each sentence is found in it, and
// every line it overlaps is cut to the matching share of its characters. Japanese
// type is set on a fixed grid, which makes that proportional cut accurate.
//
// Matching ignores whitespace and only moves forward. A sentence that cannot be
// found is skipped; nil means nothing could be placed.
func MapLinesToSentenceRegions(lines []ports.OcrLine, sentences []string, imgW, imgH int) []SentenceRegion {
	if imgW <= 0 || imgH <= 0 {
		return nil
	}

	type span struct {
		start, end int // byte offsets in stream
		line       ports.OcrLine
	}
	var stream strings.Builder
	var spans []span
	for _, ln := range lines {
		start := stream.Len()
		stream.WriteString(stripSpace(ln.Text))
		if stream.Len() > start {
			spans = append(spans, span{start, stream.Len(), ln})
		}
	}
	page := stream.String()

	var out []SentenceRegion
	pos := 0
	for _, sentence := range sentences {
		needle := stripSpace(sentence)
		at := strings.Index(page[pos:], needle)
		if needle == "" || at < 0 {
			continue
		}
		start := pos + at
		end := start + len(needle)
		pos = end

		var boxes []Box
		for _, sp := range spans {
			from, to := max(start, sp.start), min(end, sp.end)
			if from >= to || sp.line.W <= 0 || sp.line.H <= 0 {
				continue
			}
			total := float64(utf8.RuneCountInString(page[sp.start:sp.end]))
			a := float64(utf8.RuneCountInString(page[sp.start:from])) / total
			b := float64(utf8.RuneCountInString(page[sp.start:to])) / total
			boxes = append(boxes, sliceLine(sp.line, a, b, float64(imgW), float64(imgH)))
		}
		if len(boxes) > 0 {
			out = append(out, SentenceRegion{Text: sentence, Boxes: boxes})
		}
	}
	return out
}

// sliceLine returns the part of a line between fractions a and b along its
// writing direction: downward for vertical text (縦書き), rightward otherwise.
func sliceLine(ln ports.OcrLine, a, b, imgW, imgH float64) Box {
	x, y, w, h := float64(ln.X), float64(ln.Y), float64(ln.W), float64(ln.H)
	if h > w {
		y, h = y+a*h, (b-a)*h
	} else {
		x, w = x+a*w, (b-a)*w
	}
	return Box{X: x / imgW, Y: y / imgH, W: w / imgW, H: h / imgH}
}

func stripSpace(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}
