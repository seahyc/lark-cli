package drafts

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http/httptest"
	"os"
	"testing"
)

func TestAHangUpIsNotLoggedAsAnError(t *testing.T) {
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	answer(httptest.NewRecorder(), nil, fmt.Errorf("wait: %w", context.Canceled))
	if out.Len() != 0 {
		t.Fatalf("logged %q", out.String())
	}
	answer(httptest.NewRecorder(), nil, errors.New("disk full"))
	if !bytes.Contains(out.Bytes(), []byte("error: disk full")) {
		t.Fatalf("a real error was not logged: %q", out.String())
	}
}
