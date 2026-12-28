package drafts

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Note is the owner's comment on one passage, on a part of a picture, or on the whole.
type Note struct {
	Quote   string `json:"quote,omitempty"`
	Image   string `json:"image,omitempty"` // SHA-256
	Area    *Area  `json:"area,omitempty"`
	Comment string `json:"comment"`
	Earlier bool   `json:"earlier,omitempty"` // about a version that has been replaced
}

// Area is a part of a picture, in its own pixels.
type Area struct {
	X, Y, W, H int
}

const maxNotes = 30

// annotated is the owner's words with each of his notes after what it is about,
// as the session reads them.
func (d *Draft) annotated(text string, notes []Note) (string, error) {
	if len(notes) > maxNotes {
		return "", problem(400, "Send at most %d comments at a time.", maxNotes)
	}
	var out []string
	for _, n := range notes {
		comment, quote := strings.TrimSpace(n.Comment), strings.Join(strings.Fields(n.Quote), " ")
		if comment == "" || utf8.RuneCountInString(quote) > maxText {
			return "", problem(400, "A comment is empty, or is about too long a passage.")
		}
		about := ""
		switch {
		case n.Image != "":
			for i, image := range d.Images {
				if image.SHA == n.Image {
					about = fmt.Sprintf("picture %d, %s", i+1, image.Name)
				}
			}
			if about == "" && n.Earlier {
				about = "a picture of the earlier version"
			}
			if about == "" {
				return "", problem(400, "That picture is not in this message any more.")
			}
			if a := n.Area; a != nil && a.W > 0 && a.H > 0 && a.X >= 0 && a.Y >= 0 {
				about += fmt.Sprintf(" (the area %d×%d pixels, from x %d, y %d)", a.W, a.H, a.X, a.Y)
			}
		case quote != "":
			about = "“" + quote + "”"
			if n.Earlier {
				about += " (in the earlier version)"
			}
		default:
			out = append(out, comment)
			continue
		}
		out = append(out, "On "+about+":\n"+comment)
	}
	if text = strings.TrimSpace(text); text != "" {
		out = append(out, text)
	}
	return strings.Join(out, "\n\n"), nil
}

// Annotated is annotated for the item as it stands.
func (s *Store) Annotated(id, text string, notes []Note) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.data.Drafts[id]
	if d == nil {
		return "", errGone
	}
	return d.annotated(text, notes)
}
