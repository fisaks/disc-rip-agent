package subtitle

import (
	"regexp"
	"strings"
)

// Tesseract reads the capital I of the subtitle font as a small l, and the i of "is" as a t. These are the English words and contractions
// (and one word of the test disc, "Alliance") where that happens for sure: the wrong spelling is not a word.
var englishFixes = map[string]string{
	"lf": "If", "lt": "It", "ls": "Is", "ln": "In", "lts": "Its", "lt's": "It's",
	"ts": "is", "ft": "It", "Alfiance": "Alliance",
	"l": "I", "l'm": "I'm", "l'll": "I'll", "l'd": "I'd", "l've": "I've", "l'II": "I'll",
}

var (
	word       = regexp.MustCompile(`[\p{L}\p{N}']+`)
	blankLines = regexp.MustCompile(`\n{2,}`)
	// The capital I of the Blu-ray subtitle font, read as a bar: "| think", "| don't". Only a bar that stands as a word is meant.
	barAsI = regexp.MustCompile(`(^|[\s.-])\|($|[\s']|\.\.\.)`)
)

// Clean tidies the text of one cue: trailing space, and (English only) the l-for-I mistakes of whole words.
func Clean(text, language string) string {
	text = strings.ReplaceAll(text, "\r", "")
	text = strings.ReplaceAll(text, "’", "'")
	text = strings.TrimSpace(blankLines.ReplaceAllString(text, "\n"))
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if language == "eng" {
			line = barAsI.ReplaceAllString(line, "${1}I${2}")
			line = word.ReplaceAllStringFunc(line, func(w string) string {
				if fixed, ok := englishFixes[w]; ok {
					return fixed
				}
				// No English word starts with "lv": it is an I (Ivanova, Ivan).
				if strings.HasPrefix(w, "lv") {
					return "I" + w[1:]
				}
				return w
			})
		}
		lines[i] = line
	}
	return strings.Join(lines, "\n")
}
