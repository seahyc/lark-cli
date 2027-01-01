package cmd

import "testing"

func TestEmojiNameKeepsMixedCase(t *testing.T) {
	for in, want := range map[string]string{"smile": "SMILE", "OK": "OK", "OnIt": "OnIt", "OneSecond": "OneSecond", "+1": "+1"} {
		if got := emojiName(in); got != want {
			t.Errorf("emojiName(%q) = %q, want %q", in, got, want)
		}
	}
}
