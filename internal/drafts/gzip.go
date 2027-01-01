package drafts

import (
	"compress/gzip"
	"io"
	"net/http"
	"strings"
)

// squeezed sends what write gives gzipped to a browser that takes it: the page's
// files and its list are several hundred kilobytes of text, mostly read on a phone.
func squeezed(w http.ResponseWriter, r *http.Request, write func(http.ResponseWriter)) {
	w.Header().Set("Vary", "Accept-Encoding")
	if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		write(w)
		return
	}
	w.Header().Set("Content-Encoding", "gzip")
	z, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
	defer z.Close()
	write(packer{w, z})
}

type packer struct {
	http.ResponseWriter
	to io.Writer
}

func (p packer) Write(b []byte) (int, error) { return p.to.Write(b) }
