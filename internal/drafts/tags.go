package drafts

import (
	"log"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Tags are the people a Lark message mentions. The owner sees each of them, and
// adds or takes out people himself. That changes the text, so it needs a new
// approval. A name that would reach nobody, or that could be several people,
// stops the approval until he says what is meant.

// around is a chat as Lark described it when a draft in it was last looked at.
type around struct {
	chat   string
	place  Place
	names  map[string]string // open_id to name
	detail map[string]string // tells people with the same name apart
	at     time.Time         // when Lark said so
	asked  time.Time         // when Lark was last asked
	lost   bool              // the last time it did not say
}

// Tag is one person a message mentions, or everyone.
type Tag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	You  bool   `json:"you,omitempty"`
	More string `json:"more,omitempty"` // set when somebody else in the chat has this name
	Away bool   `json:"away,omitempty"` // not in the chat, as far as Lark says: it leaves bots out
}

// Loose is a name in a message that notifies nobody as it stands.
type Loose struct {
	Name string `json:"name"`           // as it is written, without the @
	ID   string `json:"id,omitempty"`   // of a tag; empty for plain text
	Fits []Tag  `json:"fits,omitempty"` // who in the chat it may mean
}

var (
	notText = regexp.MustCompile("(?s)```.*?```|`[^`\n]*`|https?://[^\\s,，]+|\\]\\([^)\\s]*\\)")
	oneWord = regexp.MustCompile(`^\p{L}[\p{L}\p{M}\p{N}_-]*`)
	another = regexp.MustCompile(`^ (\p{L}[\p{L}\p{M}\p{N}_-]*)`)
	spaced  = regexp.MustCompile(`^[\p{Latin}\p{Cyrillic}\p{Greek}\p{M}\p{N}_-]+$`) // a script with spaces between words
)

type written struct {
	from, to int // what a tag takes the place of
	name     string
	fits     []string // open_ids
}

// plainTags finds what is written as @Name but is not a tag. An address (a@b.c),
// a package (@types/node), links and code are not names.
func plainTags(text string, names map[string]string) (out []written) {
	masked := notText.ReplaceAllStringFunc(text, func(s string) string { return strings.Repeat("`", len(s)) })
	for from, r := range masked {
		if r != '@' && r != '＠' {
			continue
		}
		start := from + utf8.RuneLen(r)
		rest := masked[start:]
		word := oneWord.FindString(rest)
		if before := masked[:from]; word == "" || before != "" && strings.ContainsRune("abcdefghijklmnopqrstuvwxyz0123456789_", unicode.ToLower(rune(before[len(before)-1]))) {
			continue
		}
		w := written{from, start + len(word), word, nil}
		if full := longest(names, rest); full != "" { // also one without spaces around it, as in Chinese
			w.to, w.name = start+len(full), text[start:start+len(full)]
			w.fits = called(names, full)
			out = append(out, w)
			continue
		}
		w.fits = called(names, word)
		// "@Mei Lin, …" goes on as far as somebody's name does.
		for end := w.to; len(w.fits) > 0; {
			more := another.FindString(masked[end:])
			if end += len(more); more == "" {
				break
			}
			fits := called(names, text[start:end])
			if len(fits) == 0 {
				break
			}
			w.to, w.name, w.fits = end, text[start:end], fits
		}
		if len(w.fits) == 0 {
			after, slash := strings.CutPrefix(masked[w.to:], "/")
			if slash && oneWord.MatchString(after) || from > 0 && strings.ContainsRune("/.-", rune(masked[from-1])) {
				continue
			}
			if !spaced.MatchString(word) { // where the name ends is anybody's guess, so nothing is taken out
				w.to = start
			}
		}
		out = append(out, w)
	}
	return out
}

// longest is the longest full name of a member that text begins with.
func longest(names map[string]string, text string) (found string) {
	for _, name := range names {
		if len(name) <= len(found) || len(name) > len(text) || !strings.EqualFold(text[:len(name)], name) {
			continue
		}
		if spaced.MatchString(strings.ReplaceAll(name, " ", "")) && wordStart.MatchString(text[len(name):]) {
			continue // "@Anna" is not Ann
		}
		found = text[:len(name)]
	}
	return found
}

// kept says whether the owner wants this name as text. While it is not known who is in
// the chat, only the first word of a name is, so one that begins with the other is the same.
func (d *Draft) kept(name string, known bool) bool {
	if known {
		return slices.Contains(d.Plain, name)
	}
	return slices.ContainsFunc(d.Plain, func(p string) bool {
		short, long := p, name
		if len(short) > len(long) {
			short, long = long, short
		}
		rest, same := strings.CutPrefix(long, short)
		return same && (rest == "" || rest[0] == ' ' || !spaced.MatchString(long))
	})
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

// where is what Lark said about the chat a draft goes to now. A new version may go
// to another chat than the one that was looked at.
func (s *Store) where(d *Draft) *around {
	if w := s.wheres[d.ID]; w != nil && w.chat != "" && w.chat == d.Payload.ChatID {
		return w
	}
	return nil
}

// locate asks Lark about the chat of a draft again if that was not done within
// maxAge. The channel closes once it is known, or known to be unknown.
func (s *Store) locate(id string, maxAge time.Duration) <-chan struct{} {
	done := make(chan struct{})
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.data.Drafts[id]
	if d == nil || !d.open() || d.Payload.ChatID == "" || d.Payload.Outside != nil {
		close(done)
		return done
	}
	if have := s.where(d); have != nil && s.now().Sub(have.asked) < maxAge {
		close(done)
		return done
	}
	chat := d.Payload.ChatID
	go func() {
		defer close(done)
		now := &around{chat: chat, detail: map[string]string{}}
		var err error
		now.place, now.names, err = s.place(chat)
		count := map[string]int{}
		for _, name := range now.names {
			count[strings.ToLower(name)]++
		}
		for id, name := range now.names {
			if count[strings.ToLower(name)] > 1 {
				now.detail[id] = s.lark.Detail(id)
			}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		d := s.data.Drafts[id]
		if d == nil || d.Payload.ChatID != chat {
			return // it goes somewhere else by now
		}
		old := s.where(d)
		if now.at = s.now(); err != nil {
			log.Printf("%s: its chat could not be read", id)
			now = &around{chat: chat, lost: true}
			if old != nil {
				*now = *old
				now.lost = true
			}
		}
		now.asked = s.now()
		s.wheres[id] = now
		if old == nil || old.lost != now.lost || !reflect.DeepEqual(old.place, now.place) || !reflect.DeepEqual(old.names, now.names) {
			s.touch()
		}
	}()
	return done
}

// await waits for locate, but not long.
func await(done <-chan struct{}) {
	select {
	case <-done:
	case <-time.After(talkWait):
	}
}

// place is a chat and its people, by open_id. In the owner's own chat that is the owner.
func (s *Store) place(chat string) (Place, map[string]string, error) {
	place, names, err := s.lark.Place(chat)
	if err == nil && place.Direct && chat == s.cfg.OwnerChat {
		place.Name, names = "You", map[string]string{s.cfg.OwnerID: s.cfg.OwnerName}
	}
	return place, names, err
}

// left is somebody a draft tags who was in the chat when it was approved and is not any more.
func (s *Store) left(d *Draft) string {
	names := s.people(d)
	for _, t := range s.tags(d) {
		if names != nil && t.Away && !slices.Contains(d.Away, t.ID) {
			return t.Name
		}
	}
	return ""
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
	if w := s.where(d); w != nil {
		return w.names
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
	if w := s.where(d); w != nil {
		t.More = w.detail[id]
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
		if t.Away && t.Name == t.ID && !slices.Contains(d.Plain, t.ID) { // Lark names nobody for it; a bot looks the same
			out = append(out, Loose{Name: t.Name, ID: t.ID})
		}
	}
	names := s.people(d)
	for _, w := range plainTags(d.Text, names) {
		if d.kept(w.name, names != nil) || slices.ContainsFunc(out, func(l Loose) bool { return l.ID == "" && l.Name == w.name }) {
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
			return problem(409, "Lark does not say who the tagged %s is. Settle that first.", l.ID)
		}
		return problem(409, "“@%s” is plain text and tags nobody. Settle that first.", l.Name)
	}
	if names, only := s.people(d), s.readers(d); len(only) > 0 && names != nil && !onlyThese(names, only) {
		return problem(409, "The people in this group have changed since this was written. Nothing was sent. The thread must write it again.")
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

var listed = regexp.MustCompile("^\\s*([-*+>#]|\\d+[.)]|```)")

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
				after := text[all[i].to:]
				if oneWord.MatchString(after) {
					after = " " + after
				}
				text = text[:all[i].from] + "@{" + who + "}" + after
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
		if listed.MatchString(text) {
			return tag + "\n" + text
		}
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

// untag takes the tag of one person out. Where it stands among other tags, or on its own
// before a comma, it goes away; elsewhere the name stays as words, so the sentence still reads.
func untag(text, id, name string) string {
	tag := "@{" + id + "}"
	text = strings.NewReplacer(tag+"'", name+"'", tag+"’", name+"’").Replace(text) // "@Bo's change" stays Bo's
	if opening := openers.FindString(text); strings.Contains(opening, tag) {
		kept := []string{}
		for _, m := range mention.FindAllString(opening, -1) {
			if m != tag {
				kept = append(kept, m)
			}
		}
		rest, ends := text[len(opening):], opening[strings.LastIndex(opening, "}")+1:]
		if len(kept) > 0 {
			text = strings.Join(kept, " ") + ends + rest
		} else if strings.ContainsAny(ends, ",:") || rest == "" || rest[0] == '\n' {
			text = strings.TrimLeft(rest, "\n")
		}
	}
	text = regexp.MustCompile(`(@\{[^}]*\}),? `+regexp.QuoteMeta(tag)).ReplaceAllString(text, "$1")
	text = regexp.MustCompile(regexp.QuoteMeta(tag)+`,? (@\{[^}]*\})`).ReplaceAllString(text, "$1")
	return strings.ReplaceAll(text, tag, name)
}
