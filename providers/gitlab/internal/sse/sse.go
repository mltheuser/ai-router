// Package sse reads the server-sent-event streams the gateway answers with.
package sse

import (
	"bufio"
	"bytes"
	"iter"
	"net/http"

	"github.com/mltheuser/ai-router/httpx"
)

// Incomplete is the error for a stream that ended before its final event.
// The gateway ends a response this way, without an error, about 240 seconds in.
func Incomplete() error {
	return httpx.NewError(http.StatusBadGateway, "the GitLab gateway ended the response before it was complete")
}

// Events yields the data of each event in stream.
func Events(stream []byte) iter.Seq[[]byte] {
	return func(yield func([]byte) bool) {
		scanner := bufio.NewScanner(bytes.NewReader(stream))
		scanner.Buffer(nil, len(stream)+1)
		var data []byte
		for scanner.Scan() {
			line := scanner.Bytes()
			switch {
			case len(line) == 0:
				if len(data) > 0 && !yield(data) {
					return
				}
				data = nil
			case bytes.HasPrefix(line, []byte("data:")):
				if len(data) > 0 {
					data = append(data, '\n')
				}
				data = append(data, bytes.TrimPrefix(bytes.TrimPrefix(line, []byte("data:")), []byte(" "))...)
			}
		}
		if len(data) > 0 {
			yield(data)
		}
	}
}
