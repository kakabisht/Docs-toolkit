package fetch

import (
	"bytes"
	"log"
	"testing"
)

// Go's HTTP/2 client logs servers that send a body with a HEAD response. The
// response is still read, so the line is only noise in docsbot's output.
func TestQuietLog(t *testing.T) {
	var b bytes.Buffer
	l := log.New(QuietWriter(&b), "", 0)
	l.Printf("protocol error: received DATA on a HEAD request")
	l.Printf("something else went wrong")
	if got := b.String(); got != "something else went wrong\n" {
		t.Errorf("logged %q", got)
	}
}
