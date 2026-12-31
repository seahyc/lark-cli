package drafts

import "testing"

func TestAMessageWrittenAsHTMLIsShownAsItsWords(t *testing.T) {
	for in, want := range map[string]string{
		"<p>@Chris @Ann Lee see the channel</p>":              "@Chris @Ann Lee see the channel",
		"<p>one</p><p>two<br/>three &amp; four</p>":           "one\ntwo\nthree & four",
		`<div><a href="https://example.com/x">here</a></div>`: "here (https://example.com/x)",
		"<p><ul><li>a</li><li>b</li></ul></p>":                "• a\n• b",
		"<p>long words </p…":                                  "long words …",
		"<p>run <name> first</p>":                             "run <name> first",
		"<p><img src=x onerror=alert(1)>hi</p>":               "<img src=x onerror=alert(1)>hi",
		"use <p> for a paragraph":                             "use <p> for a paragraph",
		"<pid> is the number":                                 "<pid> is the number",
	} {
		if got := unmarked(in); got != want {
			t.Errorf("unmarked(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestThePageIsGivenTheWordsOfAQuotedMessage(t *testing.T) {
	said := []Said{{ID: "om_1", Text: "<p>when?</p>"}}
	if got := unmarkedSaid(said); got[0].Text != "when?" || said[0].Text != "<p>when?</p>" {
		t.Errorf("shown %q, kept %q", got[0].Text, said[0].Text)
	}
}
