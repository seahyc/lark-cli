package drafts

import (
	"strings"
	"testing"
	"time"
)

var room = map[string]string{"ou_mei": "Mei Lin Tan", "ou_wei1": "Wei Chen", "ou_wei2": "Wei Chen", "ou_karim": "Abdel Karim", "ou_li": "李小明", "ou_ob": "Mary O'Brien"}

func TestPlainTags(t *testing.T) {
	for text, want := range map[string]string{
		"Hi @Mei Lin Tan, look":            "Mei Lin Tan=ou_mei",
		"Hi @Mei please look":              "Mei=ou_mei",
		"(@Karim) and @Karim's list":       "Karim=ou_karim Karim=ou_karim",
		"@Wei Chen: yours":                 "Wei Chen=ou_wei1,ou_wei2",
		"ask @Bob about it":                "Bob=",
		"请@李小明看一下":                         "李小明=ou_li",
		"请@小红看一下":                          "小红看一下=",
		"@Mary O'Brien: yours":             "Mary O'Brien=ou_ob",
		"@Bob/@Mei please, done.@Mei":      "Bob= Mei=ou_mei Mei=ou_mei",
		"＠Mei look":                        "Mei=ou_mei",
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
			if !strings.HasPrefix(strings.TrimLeft(text[w.from:], "@＠"), w.name) {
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
		{"- one\n- two", "b", "@{b}\n- one\n- two"},
	} {
		if got := addTag(c[0], c[1], "Ann"); got != c[2] {
			t.Errorf("add %s to %q: %q", c[1], c[0], got)
		}
	}
	for _, c := range [][3]string{
		{"@{a} @{b}, news", "b", "@{a}, news"},
		{"@{a} @{b}, news", "a", "@{b}, news"},
		{"@{a}, news", "a", "news"},
		{"@{a}'s MR is ready", "a", "Ann's MR is ready"},
		{"@{a} will check, @{b} deploys", "a", "Ann will check, @{b} deploys"},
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
	<-w.store.locate(d.ID, 0)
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
	if err != nil || e.Text != "@{ou_owner} Ann Lee news" {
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
	d := w.add("@{ou_bo} news") // the owner sees it, and may send it so
	if tags := w.store.tags(d); len(tags) != 1 || !tags[0].Away || tags[0].Name != "Bo Tan" {
		t.Fatalf("%+v", tags)
	}
	if err := w.store.Check(d.ID, d.Rev, d.Payload.Hash(), ""); err != nil {
		t.Fatal(err)
	}
	e := w.add("@{ou_bot} news") // Lark has no name for it: perhaps a bot
	if err := w.store.Check(e.ID, e.Rev, e.Payload.Hash(), ""); err == nil {
		t.Fatal("somebody unknown was tagged without a question")
	}
	e, err := w.store.Tag(e.ID, e.Rev, Tagging{Name: map[string]string{"ou_bot": ""}})
	if err != nil || e.Text != "@{ou_bot} news" {
		t.Fatalf("%+v %v", e, err)
	}
	if err := w.store.Check(e.ID, e.Rev, e.Payload.Hash(), ""); err != nil {
		t.Fatal(err)
	}
}

// What he settled holds for the text he settled it for, also after a restart.
func TestKeptAsTextHoldsAfterARestart(t *testing.T) {
	w := newWorld(t)
	d := w.add("the @Ann Lee decorator")
	<-w.store.locate(d.ID, 0)
	d, err := w.store.Tag(d.ID, d.Rev, Tagging{Name: map[string]string{"Ann Lee": ""}})
	if err != nil {
		t.Fatal(err)
	}
	w.reopen()
	if l := w.store.loose(w.store.data.Drafts[d.ID]); len(l) != 0 {
		t.Fatalf("%+v", l)
	}
	e, err := w.store.Replace(d.ID, Request{Origin: w.session, Text: "Hi @Ann Lee, please approve"})
	if err != nil || len(w.store.loose(e)) != 1 {
		t.Fatalf("a new text was not looked at again: %v", err)
	}
	for _, c := range []struct {
		plain, name string
		want        bool
	}{{"Ann Lee", "Ann", true}, {"Ann", "Ann Lee", true}, {"Ann", "Anna", false}, {"Mei Lin", "Mei Tan", false}, {"小明", "小明看一下", true}} {
		if got := (&Draft{Plain: []string{c.plain}}).kept(c.name, false); got != c.want {
			t.Errorf("%q kept, %q: %v", c.plain, c.name, got)
		}
	}
}

func TestSomebodyTaggedLeavesBeforeItGoesOut(t *testing.T) {
	w := newWorld(t)
	id := "oc_leavers000000000000"
	w.lark.groups[id] = []string{"ou_owner", "Bo", cy}
	d, err := w.store.Add(Request{Origin: w.session, To: id, Text: "@{ou_cy} hello @media", Why: "y"})
	if err != nil {
		t.Fatal(err)
	}
	d, err = w.store.Tag(d.ID, d.Rev, Tagging{Name: map[string]string{"media": ""}})
	if err != nil {
		t.Fatal(err)
	}
	w.signIn()
	w.at = w.now.Add(time.Hour)
	if code, out := w.approve(d, ""); code != 200 {
		t.Fatal(code, out)
	}
	w.lark.groups[id] = []string{"ou_owner", "Bo"}
	w.now = w.at.Add(time.Second)
	if err := w.store.SendDue(); err != nil {
		t.Fatal(err)
	}
	if got := w.store.data.Drafts[d.ID]; got.State != Waiting || !strings.Contains(got.Stopped, "has left the chat") || len(w.lark.sent) != 0 {
		t.Fatalf("%s %q", got.State, got.Stopped)
	}
}

func TestTheOwnerCanBeTaggedInTheirOwnChat(t *testing.T) {
	w := newWorld(t)
	d, err := w.store.Add(Request{Origin: w.session, To: "me", Text: "news", Why: "y"})
	if err != nil {
		t.Fatal(err)
	}
	if e, err := w.store.Tag(d.ID, d.Rev, Tagging{Add: []string{"ou_owner"}}); err != nil || e.Text != "@{ou_owner} news" {
		t.Fatal(err)
	}
}

// The chat may take long to describe. What somebody just wrote there still stops the approval.
func TestASlowChatDoesNotHideWhatWasSaid(t *testing.T) {
	w := newWorld(t)
	d := w.add("news")
	w.lark.slow = make(chan struct{})
	defer close(w.lark.slow)
	w.lark.talk = []Said{{ID: "om_1", From: "Ann Lee", Text: "stop!", At: d.Updated.Add(time.Minute)}}
	w.signIn()
	start := time.Now()
	if code, _ := w.approve(d, ""); code != 409 || time.Since(start) > 2*time.Second {
		t.Fatal(code, time.Since(start))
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
	<-w.store.locate(d.ID, 0)
	if v := see(); !v.Looked || v.Lost || v.To.Members != 2 || len(v.People) != 2 || v.To.Avatar != d.To.Avatar {
		t.Fatalf("%+v", v)
	}
	w.lark.blind = true
	<-w.store.locate(d.ID, 0)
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

func TestReusedPrivateGroupGoesOnlyToTheApprovedPeople(t *testing.T) {
	w := newWorld(t)
	id := "oc_three0000000000000"
	w.lark.groups[id] = []string{"ou_owner", "ou_bo", cy}
	w.lark.groupNames = map[string]string{id: "Bo Tan, Cy Lin & Owner"}
	add := func() *Draft {
		d, err := w.store.Add(Request{Origin: w.session, To: "ou_bo,ou_cy", Text: "@{ou_bo} @{ou_cy} hello", Why: "y"})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := add()
	if d.To.New || d.Payload.ChatID != id || len(d.Payload.Members) != 3 {
		t.Fatalf("%+v", d)
	}
	other := d.Payload
	other.Members = other.Members[:2]
	if other.Hash() == d.Payload.Hash() {
		t.Fatal("the signature does not cover the members")
	}
	w.lark.groups[id] = append(w.lark.groups[id], ann)
	w.signIn()
	if code, _ := w.approve(d, ""); code != 409 || len(w.lark.sent) != 0 {
		t.Fatalf("somebody joined, and it was approved: %d", code)
	}
	if _, _, err := w.store.deliver(d); err == nil || len(w.lark.sent) != 0 {
		t.Fatal("it went to a group with somebody else in it")
	}
	if e := add(); !e.To.New || e.Payload.Group == nil || len(e.Payload.Members) != 0 {
		t.Fatalf("a group with somebody else in it was reused: %+v", e)
	}
}

func TestAPageNeverShowsTheChatOfAnEarlierVersion(t *testing.T) {
	w := newWorld(t)
	id := "oc_three0000000000000"
	w.lark.groups[id] = []string{"ou_owner", "ou_bo", cy}
	w.lark.groupNames = map[string]string{id: "Bo Tan, Cy Lin & Owner"}
	d, err := w.store.Add(Request{Origin: w.session, To: "ou_bo,ou_cy", Text: "@{ou_bo} hello", Why: "y"})
	if err != nil {
		t.Fatal(err)
	}
	w.lark.groups[id] = append(w.lark.groups[id], ann)
	<-w.store.locate(d.ID, 0)
	if v := NewPage(w.store).view(d, nil); len(v.People) != 4 {
		t.Fatalf("%+v", v.People)
	}
	e, err := w.store.Replace(d.ID, Request{Origin: w.session, Text: "@{ou_bo} hello again", Why: "y"})
	if err != nil || e.Payload.Group == nil {
		t.Fatalf("%+v %v", e, err)
	}
	<-w.store.locate(d.ID, 0)
	if v := NewPage(w.store).view(e, nil); !v.To.New || v.To.Members != 3 || len(v.People) != 3 {
		t.Fatalf("it shows the old group: %+v", v)
	}
}

func TestADraftFromBeforeMembersGoesOnlyToWhoItWasWrittenTo(t *testing.T) {
	w := newWorld(t)
	id := "oc_three0000000000000"
	w.lark.groups[id] = []string{"ou_owner", "ou_bo", cy}
	w.lark.groupNames = map[string]string{id: "Bo Tan, Cy Lin & Owner"}
	d, err := w.store.Add(Request{Origin: w.session, To: "ou_bo,ou_cy", Text: "@{ou_bo} hello", Why: "y"})
	if err != nil {
		t.Fatal(err)
	}
	d.Payload.Members = nil
	w.lark.groups[id] = append(w.lark.groups[id], ann)
	if _, _, err := w.store.deliver(d); err == nil || len(w.lark.sent) != 0 {
		t.Fatal("it went to a group with somebody else in it")
	}
	w.lark.groups[id] = w.lark.groups[id][:3]
	if _, _, err := w.store.deliver(d); err != nil || len(w.lark.sent) != 1 {
		t.Fatal(err)
	}
}

func TestKeepingOneNameDoesNotKeepALongerOne(t *testing.T) {
	d := &Draft{Plain: []string{"Ann"}}
	if !d.kept("Ann", true) || d.kept("Ann Lee", true) || !d.kept("Ann Lee", false) {
		t.Fatal()
	}
	if got := untag("@{ou_a} @{ou_b}'s change is ready", "ou_b", "Bo Tan"); got != "@{ou_a} Bo Tan's change is ready" {
		t.Fatal(got)
	}
}
