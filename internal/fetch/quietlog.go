package fetch

import (
	"bytes"
	"io"
)

// transportNoise are lines Go's HTTP/2 client writes to the standard logger
// about a server's mistakes that don't change the result: the status of a
// HEAD response that also sends a body is still read.
var transportNoise = [][]byte{
	[]byte("protocol error: received DATA on a HEAD request"),
}

// QuietWriter wraps w, dropping transport noise; set it with log.SetOutput.
func QuietWriter(w io.Writer) io.Writer { return quiet{w} }

type quiet struct{ w io.Writer }

func (q quiet) Write(p []byte) (int, error) {
	for _, n := range transportNoise {
		if bytes.Contains(p, n) {
			return len(p), nil
		}
	}
	return q.w.Write(p)
}
