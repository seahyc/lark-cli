package drafts

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestThePageFilesAreSmallAndNotSentAgain(t *testing.T) {
	h := newWorld(t).page
	get := func(headers ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", origin+"/app.js", nil)
		for i := 0; i < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	plain := get()
	packed := get("Accept-Encoding", "gzip, br")
	z, err := gzip.NewReader(packed.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := io.ReadAll(z); string(got) != plain.Body.String() || packed.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("gzipped script differs: %v", packed.Header())
	}
	tag := plain.Header().Get("ETag")
	if again := get("If-None-Match", tag); tag == "" || again.Code != http.StatusNotModified || again.Body.Len() != 0 || again.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("unchanged script sent again: %d %v", again.Code, again.Header())
	}
}
