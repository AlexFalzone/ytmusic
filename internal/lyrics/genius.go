package lyrics

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Some taggers copy the whole Genius page into the lyrics tag: a header with the contributors, the translations and
// "<Title> Lyrics", the song's description, ads between the lines and "Embed" at the end.
var (
	geniusHeader = regexp.MustCompile(`^(?:1\s*Contributors\s|1\s*Contributor|\d+\s*Contributors)`)
	// Genius puts every section on a line of its own: one glued to the text before it ends the description.
	gluedSection = regexp.MustCompile(`\S(\[[^\]\n]+\]\n)`)
	// The description is cut short, even after paragraphs of its own.
	readMore      = regexp.MustCompile(`…\s*Read More[\s\x{a0}]*`)
	italianTitle  = regexp.MustCompile(`^\[Testo di [^\]\n]*\]\s*`)
	ticketsAd     = regexp.MustCompile(`See [^\n]{1,80}? LiveGet tickets as low as \$\d+`)
	trailingEmbed = regexp.MustCompile(`\d*Embed\s*$`)
	blankLines    = regexp.MustCompile(`\n{3,}`)
)

const (
	instrumentalNote = "This song is an instrumental"
	alsoLikeAd       = "You might also like"
)

// RepairEmbedded returns what a lyrics tag should hold; changed is false when text is left as it is. An empty result
// means removing the tag: the text was blank, an instrumental's note or a page about another song. An empty title
// skips that last check.
func RepairEmbedded(text, title string, sameSong func(a, b string) bool) (repaired string, changed bool) {
	if strings.TrimSpace(text) == "" {
		return "", true
	}
	loc := geniusHeader.FindStringIndex(text)
	if loc == nil {
		return text, false
	}
	body, named, ok := splitHeader(text[loc[1]:], title, sameSong)
	if !ok {
		return text, false
	}
	if !named {
		return "", true
	}

	// Ads first: one glued to a section would pass for the end of the description.
	body = strings.ReplaceAll(body, alsoLikeAd, "")
	body = ticketsAd.ReplaceAllString(body, "")
	body = strings.TrimSpace(dropDescription(body))
	if strings.HasPrefix(body, instrumentalNote) {
		return "", true
	}
	body = italianTitle.ReplaceAllString(body, "")
	body = trailingEmbed.ReplaceAllString(body, "")
	return blankLines.ReplaceAllString(strings.TrimSpace(body), "\n\n"), true
}

const titleEnd = " Lyrics"

// The header ends at the first " Lyrics" after which the song's title can end: a title may hold the word itself.
// An empty title skips the check and takes the first.
func splitHeader(rest, title string, sameSong func(a, b string) bool) (body string, named, ok bool) {
	first := strings.Index(rest, titleEnd)
	if first < 0 {
		return "", false, false
	}
	if title == "" {
		return rest[first+len(titleEnd):], true, true
	}
	for end := first; end >= 0; {
		if namesSong(rest[:end], title, sameSong) {
			return rest[end+len(titleEnd):], true, true
		}
		next := strings.Index(rest[end+len(titleEnd):], titleEnd)
		if next < 0 {
			break
		}
		end += len(titleEnd) + next
	}
	return "", false, true
}

// The song's title comes after the names of the translations, glued to them: "TranslationsРусскийSurvival".
func namesSong(pageTitle, title string, sameSong func(a, b string) bool) bool {
	pageTitle = strings.TrimPrefix(pageTitle, "Translations")
	prev := ' '
	for i, r := range pageTitle {
		if (i == 0 || gluedAfter(prev) && startsWord(r)) && sameSong(pageTitle[i:], title) {
			return true
		}
		prev = r
	}
	// A title written in lowercase has no capital to show where it starts.
	page, want := strings.ToLower(pageTitle), strings.ToLower(title)
	before, found := strings.CutSuffix(page, want)
	if !found {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(before)
	return before == "" || gluedAfter(last)
}

// Not after a space or an opening bracket: "Intro" inside "Premonition (Intro)" is not a title of its own.
func gluedAfter(prev rune) bool {
	return !unicode.IsSpace(prev) && !unicode.In(prev, unicode.Ps, unicode.Pi) && !strings.ContainsRune(`'"¿¡`, prev)
}

func startsWord(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsDigit(r) || strings.ContainsRune(`'’"“(¿¡`, r)
}

func dropDescription(body string) string {
	if loc := readMore.FindStringIndex(body); loc != nil {
		return body[loc[1]:]
	}
	if strings.HasPrefix(strings.TrimSpace(body), "[") {
		return body
	}
	if m := gluedSection.FindStringSubmatchIndex(body); m != nil && !strings.Contains(body[:m[2]], "\n[") {
		return body[m[2]:]
	}
	return body
}
