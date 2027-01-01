package drafts

import (
	"encoding/json"
	"regexp"
	"strings"
)

// A card is one block of markdown. Unlike a plain message, which Lark lets the
// bot edit for less than a day, a card can be changed for two weeks.

var (
	cardMention = regexp.MustCompile(`<at id=(ou_\w+|all)></at>`)
	cardMarkup  = regexp.MustCompile(cardMention.String() + `|\*\*([^*\n]+)\*\*|\[([^\]\n]+)\]\(((?:https?|t3-thread)://[^)\s]+)\)`)
)

// cardContent refuses text whose markup the page could not show for what it is.
func cardContent(text string) (string, error) {
	if strings.ContainsAny(text, "<>") {
		return "", problem(400, "A card cannot contain < or >.")
	}
	body := mention.ReplaceAllString(text, `<at id=$1></at>`)
	raw, err := json.Marshal(map[string]any{
		"schema": "2.0", "config": map[string]any{"update_multi": true},
		"body": map[string]any{"elements": []any{map[string]any{"tag": "markdown", "content": body}}},
	})
	return string(raw), err
}

// cardLines reads a card back for the page.
func cardLines(content string, names map[string]string) [][]Segment {
	var c struct {
		Body struct{ Elements []struct{ Content string } }
	}
	json.Unmarshal([]byte(content), &c)
	out := [][]Segment{}
	for _, e := range c.Body.Elements {
		for _, line := range strings.Split(e.Content, "\n") {
			segments, from := []Segment{}, 0
			plain := func(to int) {
				if to > from {
					segments = append(segments, Segment{Text: line[from:to]})
				}
			}
			for _, m := range cardMarkup.FindAllStringSubmatchIndex(line, -1) {
				plain(m[0])
				from = m[1]
				switch {
				case m[2] >= 0:
					id := line[m[2]:m[3]]
					name := names[id]
					if name == "" {
						name = id
					}
					segments = append(segments, Segment{At: name, Who: id})
				case m[4] >= 0:
					segments = append(segments, Segment{Text: line[m[4]:m[5]], Bold: true})
				default:
					segments = append(segments, Segment{Text: line[m[6]:m[7]], Href: line[m[8]:m[9]]})
				}
			}
			plain(len(line))
			out = append(out, segments)
		}
	}
	return out
}
