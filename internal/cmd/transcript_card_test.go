package cmd

import (
	"testing"

	"github.com/yjwong/lark-cli/internal/api"
)

func TestDecodeCardAsLarkGivesItBack(t *testing.T) {
	body := `{"title":"🔴 Open · Queue is stuck","elements":[[{"tag":"text","text":"📝 "},{"tag":"text","text":"What happened"},{"tag":"text","text":"\nNothing drains."}],[{"tag":"at","user_id":"ou_1","user_name":"Ada"},{"tag":"text","text":" look "},{"tag":"a","href":"https://example.com","text":"here"}],[{"tag":"button","text":"Acknowledge"},{"tag":"hr"}]]}`
	want := "[card] 🔴 Open · Queue is stuck\n📝 What happened\nNothing drains.\n@Ada look here\n[Acknowledge]"
	if got := decodeCard(&api.MessageBody{Content: body}); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
