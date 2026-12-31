package drafts

import "regexp"

// atTag is a mention as Lark writes it in a plain message. A thread may write it
// that way; the message is kept as @{ou_…}, and nobody is shown the tag.
var atTag = regexp.MustCompile(`(?s)<at\s+(?:user_id|open_id|id)\s*=\s*["']?(ou_\w+|all)["']?\s*(?:/>|>(.*?)</at>)`)

// asMentions turns the tags into the page's own mentions. It also gives the name
// each tag carried, for one that Lark does not name.
func asMentions(text string) (string, map[string]string) {
	carried := map[string]string{}
	return atTag.ReplaceAllStringFunc(text, func(tag string) string {
		m := atTag.FindStringSubmatch(tag)
		if name := shorten(m[2], 60); name != "" {
			carried[m[1]] = name
		}
		return "@{" + m[1] + "}"
	}), carried
}

// atNames is the text with each tag as @Name.
func atNames(text string) string {
	return atTag.ReplaceAllStringFunc(text, func(tag string) string {
		m := atTag.FindStringSubmatch(tag)
		switch name := shorten(m[2], 60); {
		case name != "":
			return "@" + name
		case m[1] == "all":
			return "@everyone"
		}
		return "@" + m[1]
	})
}
