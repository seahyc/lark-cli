package drafts

import "testing"

func TestTagsAsLarkWritesThem(t *testing.T) {
	in := `<at user_id="ou_1">Ada Bot</at> and <at id=ou_2></at>, <at user_id="all">everyone</at>`
	if got, carried := asMentions(in); got != "@{ou_1} and @{ou_2}, @{all}" || carried["ou_1"] != "Ada Bot" {
		t.Fatalf("got %q %v", got, carried)
	}
	if got := unmarked(in); got != "@Ada Bot and @ou_2, @everyone" {
		t.Fatalf("got %q", got)
	}
}
