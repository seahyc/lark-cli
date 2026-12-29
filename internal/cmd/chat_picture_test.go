package cmd

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/yjwong/lark-cli/internal/api"
)

const (
	owner        = "ou_owner"
	grey         = "https://x.feishucdn.com/static-resource/v1/default-avatar_v3_0074_aa~?image_size=100x100"
	chosen       = "https://x.feishucdn.com/static-resource/v1/v3_008i_689a~?image_size=100x100"
	colleagueKey = "ou_ann"
)

type fakePictureLark struct {
	chat     api.ChatDetail
	members  []string
	noUpload bool
	set      []string
}

func three() *fakePictureLark {
	return &fakePictureLark{
		chat:    api.ChatDetail{Name: "Ann & Owner", ChatMode: "group", ChatType: "private", UserCount: 2, BotCount: 1, Avatar: grey},
		members: []string{owner, colleagueKey},
	}
}

func (f *fakePictureLark) Person(id string) (string, []byte, error) { return "Ann", nil, nil } // no picture
func (f *fakePictureLark) Upload([]byte) (string, error) {
	if f.noUpload {
		return "", errors.New("upload refused")
	}
	return "img_1", nil
}
func (f *fakePictureLark) Chats() ([]string, error) { return []string{"oc_1"}, nil }
func (f *fakePictureLark) Chat(string) (*api.ChatDetail, error) {
	c := f.chat
	return &c, nil
}
func (f *fakePictureLark) Members(string) (out []api.ChatMember, err error) {
	for _, id := range f.members {
		out = append(out, api.ChatMember{MemberID: id, Name: id})
	}
	return out, nil
}
func (f *fakePictureLark) SetAvatar(chat, key string) error {
	f.set = append(f.set, chat+" "+key)
	return nil
}

func TestChatPictureOnlyForThree(t *testing.T) {
	for name, change := range map[string]func(*fakePictureLark){
		"a third person":     func(f *fakePictureLark) { f.chat.UserCount = 3; f.members = append(f.members, "ou_bo") },
		"a second bot":       func(f *fakePictureLark) { f.chat.BotCount = 2 },
		"no owner":           func(f *fakePictureLark) { f.members = []string{"ou_bo", colleagueKey} },
		"public":             func(f *fakePictureLark) { f.chat.ChatType = "public" },
		"external":           func(f *fakePictureLark) { f.chat.External = true },
		"picture chosen":     func(f *fakePictureLark) { f.chat.Avatar = chosen },
		"picture not stated": func(f *fakePictureLark) { f.chat.Avatar = "" },
	} {
		f := three()
		change(f)
		if p := setChatPicture(f, "oc_1", owner, true, false, nil); p.Action != "skipped" || p.Why == "" || len(f.set) != 0 {
			t.Errorf("%s: %+v, set %v", name, p, f.set)
		}
	}
}

func TestChatPictureDryRunThenApply(t *testing.T) {
	f := three()
	if p := setChatPicture(f, "oc_1", owner, false, false, nil); p.Action != "would_set" || len(f.set) != 0 {
		t.Fatalf("dry run: %+v, set %v", p, f.set)
	}
	if p := setChatPicture(f, "oc_1", owner, true, false, nil); p.Action != "set" || !slices.Equal(f.set, []string{"oc_1 img_1"}) {
		t.Fatalf("apply: %+v, set %v", p, f.set)
	}
	f = three()
	f.chat.Avatar = chosen
	if p := setChatPicture(f, "oc_1", owner, true, true, nil); p.Action != "set" {
		t.Fatalf("force: %+v", p)
	}
	f = three()
	f.noUpload = true
	if p := setChatPicture(f, "oc_1", owner, true, false, nil); p.Action != "failed" || len(f.set) != 0 {
		t.Fatalf("failed upload: %+v", p)
	}
}

func TestChatPictureGivenImage(t *testing.T) {
	f := three()
	if p := setChatPicture(f, "oc_1", owner, true, false, []byte("drawn")); p.Action != "set" || len(f.set) != 1 {
		t.Fatalf("%+v, set %v", p, f.set)
	}
	f = three()
	f.chat.UserCount = 3
	if p := setChatPicture(f, "oc_1", owner, true, false, []byte("drawn")); p.Action != "skipped" || len(f.set) != 0 {
		t.Fatalf("not three: %+v, set %v", p, f.set)
	}
}

func TestColleagueOf(t *testing.T) {
	for _, c := range []struct {
		members []string
		want    bool
	}{
		{[]string{owner, "ou_ann"}, true},
		{[]string{"ou_ann", owner, "ou_ann"}, true},
		{[]string{"ou_ann"}, false},
		{[]string{"ou_ann", "ou_bo"}, false},
		{[]string{owner, "ou_ann", "ou_bo"}, false},
		{[]string{owner, "cli_otherbot"}, false},
		{nil, false},
	} {
		if _, got := colleagueOf(c.members, owner); got != c.want {
			t.Errorf("%v: %v", c.members, got)
		}
	}
}

func TestGroupIsMadeWithoutAPictureThatFails(t *testing.T) {
	for _, c := range []struct {
		name       string
		keyErr     error
		refuse     bool
		calls      []string
		wantLogged bool
	}{
		{name: "picture works", calls: []string{"img_1"}},
		{name: "cannot be drawn", keyErr: errors.New("no"), calls: []string{""}, wantLogged: true},
		{name: "Lark refuses it", refuse: true, calls: []string{"img_1", ""}, wantLogged: true},
	} {
		var calls []string
		logged := ""
		id, err := createWithPicture(
			func() (string, error) {
				if c.keyErr != nil {
					return "", c.keyErr
				}
				return "img_1", nil
			},
			func(avatar string) (string, error) {
				calls = append(calls, avatar)
				if c.refuse && avatar != "" {
					return "", errors.New("illegal avatar key")
				}
				return "oc_new", nil
			},
			func(format string, args ...any) { logged = fmt.Sprintf(format, args...) })
		if id != "oc_new" || err != nil || !slices.Equal(calls, c.calls) || (logged != "") != c.wantLogged {
			t.Errorf("%s: id %q err %v calls %v log %q", c.name, id, err, calls, logged)
		}
	}
}
