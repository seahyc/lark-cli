package drafts

import (
	"html"
	"regexp"
	"slices"
	"strings"
)

// Some senders put HTML in the text of a message. It is shown as the words it
// marks up, never as HTML: the page puts this text into it as text.
const htmlNames = `(?:p|div|br|span|b|strong|i|em|u|s|a|at|ul|ol|li|h[1-6]|font|code|pre|blockquote|table|thead|tbody|tr|td|th)`

var (
	htmlStart = regexp.MustCompile(`(?i)^<(?:p|div|br)(?:\s[^<>]*)?/?>`)
	htmlLink  = regexp.MustCompile(`(?is)<a\s[^<>]*href="([^"<>]*)"[^<>]*>(.*?)</a>`)
	htmlItem  = regexp.MustCompile(`(?i)<li(?:\s[^<>]*)?>`)
	htmlBreak = regexp.MustCompile(`(?i)<br\s*/?>|</(?:p|div|li|h[1-6]|tr|blockquote|pre)\s*>`)
	htmlTag   = regexp.MustCompile(`(?i)</?` + htmlNames + `(?:\s[^<>]*)?/?>`)
	htmlCut   = regexp.MustCompile(`</?[a-zA-Z0-9]*…$`) // a tag cut off by shortening
	blank     = regexp.MustCompile(`\n\s*\n\s*`)
)

// unmarked is a message as words. Only a message that begins as HTML is touched, so
// one that talks about a tag keeps it.
func unmarked(text string) string {
	text = atNames(text)
	s := strings.TrimSpace(text)
	if !htmlStart.MatchString(s) {
		return text
	}
	s = htmlLink.ReplaceAllStringFunc(s, func(m string) string {
		part := htmlLink.FindStringSubmatch(m)
		if label := htmlTag.ReplaceAllString(part[2], ""); label != part[1] {
			return label + " (" + part[1] + ")"
		}
		return part[1]
	})
	s = htmlItem.ReplaceAllString(s, "• ")
	s = htmlBreak.ReplaceAllString(s, "\n")
	s = htmlCut.ReplaceAllString(htmlTag.ReplaceAllString(s, ""), "…")
	return strings.TrimSpace(blank.ReplaceAllString(html.UnescapeString(s), "\n\n"))
}

// unmarkedSaid leaves what is kept as it was.
func unmarkedSaid(said []Said) []Said {
	out := slices.Clone(said)
	for i := range out {
		out[i].Text = unmarked(out[i].Text)
	}
	return out
}
