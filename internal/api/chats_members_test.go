package api

import (
	"reflect"
	"testing"
)

func TestGroupChatMemberIDs(t *testing.T) {
	order, groups := groupChatMemberIDs([]string{"ou_a", "cli_bot", "ou_b"})
	if !reflect.DeepEqual(order, []string{"open_id", "app_id"}) {
		t.Fatalf("order = %v", order)
	}
	if !reflect.DeepEqual(groups["open_id"], []string{"ou_a", "ou_b"}) {
		t.Fatalf("open_id group = %v", groups["open_id"])
	}
	if !reflect.DeepEqual(groups["app_id"], []string{"cli_bot"}) {
		t.Fatalf("app_id group = %v", groups["app_id"])
	}
	if ChatMemberIDType("cli_a8105c0b53f9902f") != "app_id" || ChatMemberIDType("ou_x") != "open_id" {
		t.Fatal("ChatMemberIDType")
	}
}
