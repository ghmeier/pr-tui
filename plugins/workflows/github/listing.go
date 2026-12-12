package github

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/ghmeier/pr-tui/internal/shell"
)

// keptListing is the answer GitHub gave to a listing, with the entity tag that identifies it.
// Asking again with the tag lets GitHub answer that nothing changed without counting the request
// against the rate limit or sending the body again.
type keptListing struct {
	etag string
	body []byte
}

// response is what gh prints for a request made with -i, without the status line and the headers
// that nothing here reads.
type response struct {
	etag string
	body []byte
}

// parseResponse reads the headers and the body that gh api -i prints.
func parseResponse(output []byte) (response, error) {
	head, body, found := splitHead(output)
	if !found {
		return response{}, errors.New("gh printed no headers")
	}
	lines := strings.Split(string(head), "\n")
	if !strings.HasPrefix(lines[0], "HTTP/") {
		return response{}, fmt.Errorf("gh printed an unexpected status line %q", strings.TrimSpace(lines[0]))
	}
	parsed := response{body: body}
	for _, line := range lines[1:] {
		name, value, _ := strings.Cut(strings.TrimSpace(line), ":")
		if strings.EqualFold(name, "etag") {
			parsed.etag = strings.TrimSpace(value)
		}
	}
	return parsed, nil
}

// splitHead cuts the output at the empty line that ends the headers. The line endings are those of
// HTTP, but a program that rewrites them is not a reason to fail.
func splitHead(output []byte) (head, body []byte, found bool) {
	for _, separator := range []string{"\r\n\r\n", "\n\n"} {
		if head, body, found = bytes.Cut(output, []byte(separator)); found {
			return head, body, true
		}
	}
	return nil, nil, false
}

// isNotModified tells whether gh failed because GitHub answered 304. gh reports that status only as
// a one-line message that ends with it, so a longer message that happens to mention the status, as an
// error from the network or from a proxy might, is a real failure.
func isNotModified(err error) bool {
	message := strings.TrimSpace(err.Error())
	return !strings.Contains(message, "\n") &&
		(strings.HasSuffix(message, "HTTP 304") || strings.HasSuffix(message, "HTTP 304)"))
}

// listingBody is the body of a GET of the endpoint. It sends the tag kept from the last answer, and
// when GitHub says nothing changed, which gh reports as a failure with an empty body, it returns the
// body kept with the tag. Any other failure is an error.
func (github *provider) listingBody(endpoint string) ([]byte, error) {
	github.mutex.Lock()
	kept, hasKept := github.keptListings[endpoint]
	github.mutex.Unlock()

	arguments := []string{"gh", "api", "-i"}
	if hasKept {
		arguments = append(arguments, "-H", "If-None-Match: "+kept.etag)
	}
	output, err := shell.Run(append(arguments, endpoint)...)
	if err != nil {
		if hasKept && isNotModified(err) {
			return kept.body, nil
		}
		return nil, err
	}
	answer, err := parseResponse(output)
	if err != nil {
		return nil, err
	}
	if answer.etag != "" {
		github.mutex.Lock()
		github.keptListings[endpoint] = keptListing{etag: answer.etag, body: answer.body}
		github.mutex.Unlock()
	}
	return answer.body, nil
}
