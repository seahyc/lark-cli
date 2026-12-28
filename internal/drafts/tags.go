package drafts

import (
	"regexp"
	"slices"
	"strings"
)

// Tags are the people a Lark message mentions. The owner sees each of them, and
// adds or takes out people himself. That changes the text, so it needs a new
// approval. A name that would reach nobody, or that could be several people,
// stops the approval until he says what is meant.

// around is a chat as Lark described it when a draft in it was last looked at.
type around struct {
	place  Place
	names  map[string]string // open_id to name
	detail map[string]string // tells people with the same name apart
}

// Tag is one person a message mentions, or everyone.
type Tag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	You  bool   `json:"you,omitempty"`
	More string `json:"more,omitempty"` // set when somebody else in the chat has this name
	Away bool   `json:"away,omitempty"` // not in the chat, so Lark tells them nothing
}

// Loose is a name in a message that notifies nobody as it stands.
type Loose struct {
	Name string `json:"name"`           // as it is written, without the @
	ID   string `json:"id,omitempty"`   // of a tag; empty for plain text
	Fits []Tag  `json:"fits,omitempty"` // who in the chat it may mean
}

// An @ that begins a word, and up to four words of a name after it. An address
// (a@b.c), a path (@types/node) and code are not names.
var (
	plainTag = regexp.MustCompile(`(^|[^A-Za-z0-9_@./{-])@(\p{L}[\p{L}\p{M}\p{N}_-]*)`)
	notText  = regexp.MustCompile("(?s)```.*?```|`[^`\n]*`|https?://\\S+|\\]\\([^)\\s]*\\)")
	nextWord = regexp.MustCompile(`^ (\p{L}[\p{L}\p{M}\p{N}_-]*)`)
)

type written struct {
	from, to int // the whole @Name in the text
	name     string
	fits     []string // open_ids
}

// plainTags finds what is written as @Name but is not a tag.
func plainTags(text string, names map[string]string) (out []written) {
	masked := notText.ReplaceAllStringFunc(text, func(s string) string { return strings.Repeat("`", len(s)) })
	for _, m := range plainTag.FindAllStringSubmatchIndex(masked, -1) {
		from, to := m[4]-1, m[5]
		if strings.HasPrefix(masked[to:], "/") {
			continue
		}
		w := written{from, to, text[from+1 : to], called(names, text[from+1:to])}
		// "@Mei Lin Tan" is longer than its first word, as far as somebody's name goes on.
		for end := to; ; {
			more := nextWord.FindStringIndex(masked[end:])
			if more == nil {
				break
			}
			end += more[1]
			fits := called(names, text[from+1:end])
			if len(fits) == 0 {
				break
			}
			w.to, w.name, w.fits = end, text[from+1:end], fits
		}
		out = append(out, w)
	}
	return out
}

// called are the people whose name is this, or else those whose name has these
// words next to each other.
func called(names map[string]string, who string) (exact []string) {
	var part []string
	who = strings.ToLower(who)
	for id, name := range names {
		name = strings.ToLower(name)
		if name == who {
			exact = append(exact, id)
		} else if strings.Contains(" "+name+" ", " "+who+" ") {
			part = append(part, id)
		}
	}
	if len(exact) == 0 {
		exact = part
	}
	slices.SortFunc(exact, func(a, b string) int { return strings.Compare(names[a]+a, names[b]+b) })
	return exact
}

// people is who is in the chat of a draft, by open_id; nil when that is not known.
func (s *Store) people(d *Draft) map[string]string {
	if to := d.recipients(); d.To.New && len(d.To.People) == len(to)+1 {
		names := map[string]string{s.cfg.OwnerID: s.cfg.OwnerName}
		for i, id := range to {
			names[id] = d.To.People[i]
		}
		return names
	}
	if t := s.talks[d.ID]; t != nil && t.where != nil {
		return t.where.names
	}
	return nil
}

func (s *Store) tag(id string, d *Draft, names map[string]string) Tag {
	t := Tag{ID: id, Name: names[id], You: id == s.cfg.OwnerID}
	if id == "all" {
		t.Name = "everyone"
		return t
	}
	if t.Name == "" {
		t.Name = d.Names[id]
	}
	if t.Name == "" {
		t.Name = id
	}
	if around := s.talks[d.ID]; around != nil && around.where != nil {
		t.More = around.where.detail[id]
	}
	t.Away = names != nil && names[id] == "" || names == nil && slices.Contains(d.Away, id)
	return t
}

// tags are the people a draft mentions, each once, in the order of the text.
func (s *Store) tags(d *Draft) (out []Tag) {
	if d.Payload.Outside != nil || d.Question != nil {
		return nil
	}
	names := s.people(d)
	for _, m := range mention.FindAllStringSubmatch(d.Text, -1) {
		if !slices.ContainsFunc(out, func(t Tag) bool { return t.ID == m[1] }) {
			out = append(out, s.tag(m[1], d, names))
		}
	}
	return out
}

// loose is what the owner must settle before the draft can go out.
func (s *Store) loose(d *Draft) (out []Loose) {
	if d.Payload.Outside != nil || d.Question != nil {
		return nil
	}
	for _, t := range s.tags(d) {
		if t.Away {
			out = append(out, Loose{Name: t.Name, ID: t.ID})
		}
	}
	names := s.people(d)
	for _, w := range plainTags(d.Text, names) {
		if slices.Contains(d.Plain, w.name) || slices.ContainsFunc(out, func(l Loose) bool { return l.ID == "" && l.Name == w.name }) {
			continue
		}
		l := Loose{Name: w.name}
		for _, id := range w.fits {
			l.Fits = append(l.Fits, s.tag(id, d, names))
		}
		out = append(out, l)
	}
	return out
}

// settled refuses a draft with a name that reaches nobody.
func (s *Store) settled(d *Draft) error {
	for _, l := range s.loose(d) {
		if l.ID != "" {
			return problem(409, "%s is tagged but is not in this chat, so Lark would not tell them. Settle that first.", l.Name)
		}
		return problem(409, "“@%s” is plain text and tags nobody. Settle that first.", l.Name)
	}
	return nil
}

// Tagging is what the owner changes about the tags of a message.
type Tagging struct {
	Add    []string          `json:"add,omitempty"`    // open_ids
	Remove []string          `json:"remove,omitempty"` // open_ids, or all
	Name   map[string]string `json:"name,omitempty"`   // a plain @Name to who it means; "" to leave it as text
}

var (
	wordEnd   = regexp.MustCompile(`[\p{L}\p{N}_@{]$`)
	wordStart = regexp.MustCompile(`^[\p{L}\p{N}_}]`)
)

var openers = regexp.MustCompile(`^(?:\s*@\{[^}]*\}[ ,:]*)+`)

// Tag changes who a waiting message mentions. Only people in the chat can be added.
func (s *Store) Tag(id string, rev int, t Tagging) (*Draft, error) {
	if len(t.Add)+len(t.Remove)+len(t.Name) == 0 {
		return nil, problem(400, "Choose somebody first.")
	}
	return s.change(id, rev, waitingOnly, func(d *Draft) error {
		if d.Question != nil {
			return errQuestion
		}
		if d.Payload.Outside != nil {
			return problem(400, "Only Lark messages have tags here.")
		}
		_, names, err := s.destination(d)
		if err != nil {
			return err
		}
		member := func(id string) error {
			if names[id] == "" {
				return problem(409, "That person is not in this chat any more. Nothing was changed.")
			}
			return nil
		}
		text := d.Text
		if len(t.Name) > 0 {
			all := plainTags(text, names)
			for i := len(all) - 1; i >= 0; i-- {
				who, asked := t.Name[all[i].name]
				if !asked || who == "" {
					continue
				}
				if err := member(who); err != nil {
					return err
				}
				text = text[:all[i].from] + "@{" + who + "}" + text[all[i].to:]
			}
			d.Plain = slices.Clone(d.Plain)
			for name, who := range t.Name {
				if who == "" && !slices.Contains(d.Plain, name) {
					d.Plain = append(d.Plain, name)
				}
			}
		}
		for _, id := range t.Remove {
			name := names[id]
			if name == "" {
				name = d.Names[id]
			}
			text = untag(text, id, name)
		}
		for _, id := range t.Add {
			if err := member(id); err != nil {
				return err
			}
			text = addTag(text, id, names[id])
		}
		if text != d.Text {
			d.Edited = true
		}
		return s.compose(d, text)
	})
}

// addTag puts somebody next to the first person the message opens with, so
// "Hi @Ann, …" becomes "Hi @Ann @Bo, …". Without one the message begins with the tag,
// unless it already greets them by name: then the name becomes the tag.
func addTag(text, id, name string) string {
	tag := "@{" + id + "}"
	if strings.Contains(text, tag) {
		return text
	}
	first, _, _ := strings.Cut(text, "\n")
	if at := strings.Index(first, name); name != "" && at >= 0 && len([]rune(first[:at])) <= 20 {
		if before, after := first[:at], first[at+len(name):]; !wordEnd.MatchString(before) && !wordStart.MatchString(after) {
			return before + tag + text[at+len(name):]
		}
	}
	at := mention.FindStringIndex(first)
	if at == nil || len([]rune(first[:at[0]])) > 20 {
		return tag + " " + text
	}
	end := at[1]
	for { // after the tags that follow it
		next := mention.FindStringIndex(first[end:])
		if next == nil || strings.Trim(first[end:end+next[0]], " ,") != "" {
			break
		}
		end += next[1]
	}
	return text[:end] + " " + tag + text[end:]
}

// untag takes the tag of one person out. Among the tags a message opens with it
// goes away; inside a sentence the name stays, as plain words, so it still reads well.
func untag(text, id, name string) string {
	tag := "@{" + id + "}"
	if opening := openers.FindString(text); strings.Contains(opening, tag) {
		kept := []string{}
		for _, m := range mention.FindAllString(opening, -1) {
			if m != tag {
				kept = append(kept, m)
			}
		}
		rest, ends := text[len(opening):], opening[strings.LastIndex(opening, "}")+1:]
		if len(kept) > 0 {
			rest = ends + rest
		}
		text = strings.Join(kept, " ") + rest
	}
	// "Hi @Ann @Bo, …": one of several in a row goes away as well.
	text = regexp.MustCompile(`(@\{[^}]*\}),? `+regexp.QuoteMeta(tag)).ReplaceAllString(text, "$1")
	text = regexp.MustCompile(regexp.QuoteMeta(tag)+`,? (@\{[^}]*\})`).ReplaceAllString(text, "$1")
	return strings.ReplaceAll(text, tag, name)
}
