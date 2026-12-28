package drafts

import (
	"strings"
	"testing"
)

var room = map[string]string{"ou_mei": "Mei Lin Tan", "ou_wei1": "Wei Chen", "ou_wei2": "Wei Chen", "ou_kam": "Syed Kamran", "ou_li": "李小明"}

func TestPlainTags(t *testing.T) {
	for text, want := range map[string]string{
		"Hi @Mei Lin Tan, look":            "Mei Lin Tan=ou_mei",
		"Hi @Mei please look":              "Mei=ou_mei",
		"(@Kamran) and @Kamran's list":     "Kamran=ou_kam Kamran=ou_kam",
		"@Wei Chen: yours":                 "Wei Chen=ou_wei1,ou_wei2",
		"ask @Bob about it":                "Bob=",
		"请@李小明 看一下":                        "李小明=ou_li",
		"@all please":                      "all=",
		"mail a@b.example or a.b@mei.test": "",
		"use @types/node and `@Mei`":       "",
		"see https://x.test/@Mei":          "",
		"[x](https://x.test/@Mei) ok":      "",
		"tagged @{ou_mei} and @ 5pm, @5":   "",
		"```\n@Mei\n``` done":              "",
	} {
		var got []string
		for _, w := range plainTags(text, room) {
			if text[w.from+1:w.to] != w.name || text[w.from] != '@' {
				t.Errorf("%q: wrong place for %q", text, w.name)
			}
			got = append(got, w.name+"="+strings.Join(w.fits, ","))
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

func TestAddAndRemoveTagsInText(t *testing.T) {
	for _, c := range [][3]string{
		{"Hi @{a}, news", "b", "Hi @{a} @{b}, news"},
		{"@{a} @{b} news", "c", "@{a} @{b} @{c} news"},
		{"@{a}, @{b}: news", "c", "@{a}, @{b} @{c}: news"},
		{"News.\n@{a} look", "b", "@{b} News.\n@{a} look"},
		{"A long first line that ends with @{a}", "b", "@{b} A long first line that ends with @{a}"},
		{"Hi @{a}, news", "a", "Hi @{a}, news"},
		{"Hi Ann, news for Ann", "b", "Hi @{b}, news for Ann"},
		{"Hi Anna, news", "b", "@{b} Hi Anna, news"},
	} {
		if got := addTag(c[0], c[1], "Ann"); got != c[2] {
			t.Errorf("add %s to %q: %q", c[1], c[0], got)
		}
	}
	for _, c := range [][3]string{
		{"@{a} @{b}, news", "b", "@{a}, news"},
		{"@{a} @{b}, news", "a", "@{b}, news"},
		{"@{a}, news", "a", "news"},
		{"Hi @{a} @{b}, news", "a", "Hi @{b}, news"},
		{"Hi @{a} @{b}, news", "b", "Hi @{a}, news"},
		{"Hi @{a}, news.\n\nOK, @{a}?", "a", "Hi Ann, news.\n\nOK, Ann?"},
		{"@{a}: do x\n@{b}: do y", "b", "@{a}: do x\nAnn: do y"},
		{"Hi @{b}", "a", "Hi @{b}"},
	} {
		if got := untag(c[0], c[1], "Ann"); got != c[2] {
			t.Errorf("remove %s from %q: %q", c[1], c[0], got)
		}
	}
}

func TestPlainNameStopsApprovalUntilSettled(t *testing.T) {
	w := newWorld(t)
	d := w.add("Hi @Ann, and @Nobody too")
	hash := d.Payload.Hash()
	refused := func(d *Draft, hash, why string) {
		t.Helper()
		if err := w.store.Check(d.ID, d.Rev, hash, ""); err == nil || !strings.Contains(err.Error(), why) {
			t.Fatalf("not refused for %q: %v", why, err)
		}
		if _, err := w.store.Send(d.ID, d.Rev, hash, "", Proof{}); err == nil || len(w.lark.sent) != 0 {
			t.Fatalf("sent: %v", err)
		}
	}
	refused(d, hash, "@Ann")
	b, _ := w.store.brief(d, nil)
	if got := b.(*Brief).Unsettled; len(got) != 2 {
		t.Fatalf("the thread is not told: %q", got)
	}
	w.store.listen(d.ID, 0)
	if l := w.store.loose(d); len(l) != 2 || len(l[0].Fits) != 1 || l[0].Fits[0].ID != ann || len(l[1].Fits) != 0 {
		t.Fatalf("%+v", l)
	}
	if _, err := w.store.Tag(d.ID, d.Rev, Tagging{Name: map[string]string{"Ann": "ou_stranger"}}); err == nil {
		t.Fatal("somebody outside the chat was tagged")
	}
	e, err := w.store.Tag(d.ID, d.Rev, Tagging{Name: map[string]string{"Ann": ann}})
	if err != nil || e.Text != "Hi @{ou_ann}, and @Nobody too" || e.Rev == d.Rev || e.Payload.Hash() == hash || !e.Edited {
		t.Fatalf("%+v %v", e, err)
	}
	refused(e, e.Payload.Hash(), "@Nobody")
	if err := w.store.Check(d.ID, d.Rev, hash, ""); err != errChanged {
		t.Fatalf("the old text can still be approved: %v", err)
	}
	f, err := w.store.Tag(d.ID, e.Rev, Tagging{Name: map[string]string{"Nobody": ""}})
	if err != nil || f.Text != e.Text {
		t.Fatalf("%+v %v", f, err)
	}
	if err := w.store.Check(d.ID, f.Rev, f.Payload.Hash(), ""); err != nil {
		t.Fatal(err)
	}
}

func TestTagSeveralAtOnceNeedsANewApproval(t *testing.T) {
	w := newWorld(t)
	d := w.add("@{Ann Lee} news")
	e, err := w.store.Tag(d.ID, d.Rev, Tagging{Add: []string{"ou_owner"}, Remove: []string{ann}})
	if err != nil || e.Text != "@{ou_owner} news" {
		t.Fatalf("%+v %v", e, err)
	}
	if e, err = w.store.Tag(d.ID, e.Rev, Tagging{Add: []string{ann}}); err != nil || e.Text != "@{ou_owner} @{ou_ann} news" {
		t.Fatalf("%+v %v", e, err)
	}
	if tags := w.store.tags(e); len(tags) != 2 || !tags[0].You || tags[1].Name != "Ann Lee" {
		t.Fatalf("%+v", tags)
	}
	if err := w.store.Check(d.ID, d.Rev, d.Payload.Hash(), ""); err != errChanged {
		t.Fatal("the version before can still be approved")
	}
	if _, err := w.store.Tag(d.ID, d.Rev, Tagging{Add: []string{ann}}); err != errChanged {
		t.Fatal("changed from an old version")
	}
	if _, err := w.store.Tag(d.ID, e.Rev, Tagging{Add: []string{"ou_stranger"}}); err == nil {
		t.Fatal("somebody outside the chat was tagged")
	}
}

func TestTaggedPersonNotInTheChat(t *testing.T) {
	w := newWorld(t)
	d := w.add("@{ou_bo} news")
	if tags := w.store.tags(d); len(tags) != 1 || !tags[0].Away || tags[0].Name != "Bo Tan" {
		t.Fatalf("%+v", tags)
	}
	if err := w.store.Check(d.ID, d.Rev, d.Payload.Hash(), ""); err == nil || !strings.Contains(err.Error(), "Bo Tan is tagged but is not in this chat") {
		t.Fatal(err)
	}
	e, err := w.store.Tag(d.ID, d.Rev, Tagging{Remove: []string{"ou_bo"}})
	if err != nil || e.Text != "news" {
		t.Fatalf("%+v %v", e, err)
	}
	if err := w.store.Check(e.ID, e.Rev, e.Payload.Hash(), ""); err != nil {
		t.Fatal(err)
	}
}

func TestWhereIsFreshOrSaidToBeUnknown(t *testing.T) {
	w := newWorld(t)
	d := w.add("news")
	p := NewPage(w.store)
	see := func() view { return p.view(d, w.store.talks[d.ID]) }
	if v := see(); v.Looked || v.Lost {
		t.Fatal("it says Lark was asked")
	}
	w.store.listen(d.ID, 0)
	if v := see(); !v.Looked || v.Lost || v.To.Members != 2 || len(v.People) != 2 || v.To.Avatar != d.To.Avatar {
		t.Fatalf("%+v", v)
	}
	w.lark.blind = true
	w.store.listen(d.ID, 0)
	if v := see(); !v.Lost || v.To.Name != "Ann & Owner" || len(v.People) != 2 {
		t.Fatalf("%+v", v)
	}
}

func TestTagsInAGroupThatDoesNotExistYet(t *testing.T) {
	w := newWorld(t)
	d, err := w.store.Add(Request{Origin: w.session, To: "ou_bo,ou_cy", Text: "@{ou_bo} hello", Why: "y"})
	if err != nil {
		t.Fatal(err)
	}
	if v := NewPage(w.store).view(d, nil); len(v.People) != 3 || len(v.Loose) != 0 || len(v.Tags) != 1 || !v.Looked {
		t.Fatalf("%+v", v)
	}
	e, err := w.store.Tag(d.ID, d.Rev, Tagging{Add: []string{cy}})
	if err != nil || e.Text != "@{ou_bo} @{ou_cy} hello" || !e.To.New || len(w.lark.made) != 0 {
		t.Fatalf("%+v %v", e, err)
	}
}
