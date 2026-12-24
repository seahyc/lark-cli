package cmd

import (
	"strings"
	"testing"
)

func TestReadAPIData(t *testing.T) {
	for _, c := range []struct{ value, stdin, want string }{
		{`{"a":1}`, "ignored", `{"a":1}`},
		{"-", `{"b":2}`, `{"b":2}`},
	} {
		got, err := readAPIData(c.value, strings.NewReader(c.stdin))
		if err != nil || string(got) != c.want {
			t.Errorf("readAPIData(%q) = %q, %v; want %q", c.value, got, err, c.want)
		}
	}
}
