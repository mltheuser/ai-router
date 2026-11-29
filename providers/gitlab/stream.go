package gitlab

import (
	"bufio"
	"bytes"
	"net/http"

	"github.com/mltheuser/ai-router/httpx"
)

// Cloudflare, in front of the gateway, gives up on a response that sends
// nothing for about 125 seconds and answers 524, well before the gateway's own
// 240-second limit. A long generation sent as one response is cut at 125
// seconds. Streamed, it sends bytes from the start and runs until the
// gateway's limit. So the provider always streams from the gateway, reads the
// stream to its end and rebuilds the response the copied mapping expects
// (anthropic_stream.go, openai_stream.go); clients still get one response.

// events yields the data of each server-sent event in body.
func events(body []byte) func(yield func([]byte) bool) {
	return func(yield func([]byte) bool) {
		scanner := bufio.NewScanner(bytes.NewReader(body))
		scanner.Buffer(nil, len(body)+1)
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

// cutOff is the error for a stream that ended before the response did: the
// gateway closes a request at its 240-second limit without an error event.
func cutOff() error {
	return httpx.NewError(http.StatusGatewayTimeout,
		"the GitLab gateway ended the response before it was complete; it allows a request at most 240 seconds")
}
