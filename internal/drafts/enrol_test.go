package drafts

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTheFirstPasskeyOfANewAddressNeedsTheLink(t *testing.T) {
	const site, rp = "https://desk.example.org", "desk.example.org"
	var got []Key
	page, link, err := Enrol(Address{Origin: site, RPID: rp}, "YC", time.Hour, func(k Key) { got = append(got, k) })
	if err != nil {
		t.Fatal(err)
	}
	ticket := link[strings.Index(link, "=")+1:]
	call := func(path string, body any, into any) int {
		raw, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		page.ServeHTTP(w, httptest.NewRequest("POST", site+path, strings.NewReader(string(raw))))
		if into != nil {
			json.Unmarshal(w.Body.Bytes(), into)
		}
		return w.Code
	}
	first := httptest.NewRecorder()
	page.ServeHTTP(first, httptest.NewRequest(http.MethodGet, site+"/", nil))
	if first.Code != 200 || first.Header().Get("Content-Security-Policy") == "" {
		t.Fatal(first.Code)
	}
	if c := call("/api/enrol/begin", map[string]string{"ticket": "first-guess"}, nil); c != 403 {
		t.Fatal(c)
	}
	if c := call("/api/answer", map[string]string{}, nil); c != 401 {
		t.Fatal(c)
	}
	var asked struct{ Options struct{ Challenge string } }
	if c := call("/api/enrol/begin", map[string]string{"ticket": ticket}, &asked); c != 200 {
		t.Fatal(c)
	}
	made := born(t, newKey(t, "bmV3"), asked.Options.Challenge, rp, site)
	body := struct {
		Ticket string `json:"ticket"`
		created
	}{ticket, made}
	if c := call("/api/enrol/finish", body, nil); c != 200 || len(got) != 1 {
		t.Fatal(c, got)
	}
	if c := call("/api/enrol/finish", body, nil); c != 403 || len(got) != 1 {
		t.Fatal("the link added a second passkey", c)
	}
}
