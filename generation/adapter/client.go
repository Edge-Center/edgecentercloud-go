package adapter

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"

	"github.com/google/uuid"

	edgecloud "github.com/Edge-Center/edgecentercloud-go/v2"
)

// genClientOptions carries the parts of a generated client that every
// resource adapter shares: the server URL, the HTTP transport and the auth
// headers a legacy call would send.
type genClientOptions struct {
	baseURL    string
	httpClient *http.Client
	headers    http.Header
}

// legacyHeaders builds the header set a legacy SDK call sends, by asking the
// legacy Client for a probe request. The legacy Client keeps authentication
// and custom headers in an unexported field, so this is the only public way
// to get the exact same headers.
func legacyHeaders(client *edgecloud.Client) (http.Header, error) {
	baseReq, err := client.NewRequest(context.Background(), http.MethodGet, "/", nil)
	if err != nil {
		return nil, err
	}

	return baseReq.Header, nil
}

// withLegacyHeaders returns a generated-client RequestEditorFn that applies
// the headers of a legacy SDK call to every generated request.
func withLegacyHeaders(headers http.Header) func(context.Context, *http.Request) error {
	return func(_ context.Context, req *http.Request) error {
		for name, values := range headers {
			for _, value := range values {
				req.Header.Add(name, value)
			}
		}

		return nil
	}
}

// checkNon2xx restores a drained response body and decodes the legacy
// ResponseError from it. The generated client reads the whole body into
// memory, so the bytes are put back for the legacy CheckResponse, which
// re-reads them.
func checkNon2xx(response *edgecloud.Response, body []byte) error {
	if code := response.StatusCode; code < 200 || code > 299 {
		if response.Response != nil && response.Response.Body != nil {
			response.Response.Body = io.NopCloser(bytes.NewReader(body))
		}

		return edgecloud.CheckResponse(response.Response)
	}

	return nil
}

// validUUID mirrors the legacy isValidUUID argument validation: the same
// error type, message and synthetic 400 response, so callers cannot tell the
// two implementations apart.
func validUUID(id, name string) (*edgecloud.Response, error) {
	if _, err := uuid.Parse(id); err != nil {
		return &edgecloud.Response{
			Response: &http.Response{
				Status:     http.StatusText(http.StatusBadRequest),
				StatusCode: http.StatusBadRequest,
			},
		}, edgecloud.NewArgError(name, fmt.Sprintf("should be the correct UUID. current value is: %s", id))
	}

	return nil, nil //nolint:all
}

// derefOr returns the pointed-to value or fallback when the pointer is nil.
// Fields that the spec does not (yet) mark required arrive as pointers.
func derefOr[T any](ptr *T, fallback T) T {
	if ptr == nil {
		return fallback
	}

	return *ptr
}

// toGenStringPtr converts a legacy string option into a generated optional
// query parameter. Empty means unset, like the legacy omitempty.
func toGenStringPtr(value string) *string {
	if value == "" {
		return nil
	}

	return &value
}

// toGenIntPtr converts a legacy int option into a generated optional query
// parameter. Zero means unset, like the legacy omitempty.
func toGenIntPtr(value int) *int {
	if value == 0 {
		return nil
	}

	return &value
}
