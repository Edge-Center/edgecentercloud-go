// This test demonstrates that the generated client is usable directly,
// with no hand-written wrapper: a mock server answers the five snapshot
// operations and the test calls them the way an SDK consumer would.
//
// It is intentionally written from the consumer's point of view: implement
// the SecuritySource, build a client, call a method, get the typed response.
package snapshotsogen_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	snapshotsogen "github.com/Edge-Center/edgecentercloud-go/v2/generation/snapshotsogen"
	"github.com/ogen-go/ogen/validate"
)

const (
	testProjectID = 27520
	testRegionID  = 8
	testSnapshot  = "726ecfcc-7fd0-4e30-a86e-7892524aa483"
	testTaskID    = "d478ae29-dedc-4869-82f0-96104425f565"
	testAPIKey    = "test-api-key"
)

// security is the consumer-side implementation of the generated
// SecuritySource: it hands the API key to every call.
type security struct{}

func (security) APIKey(_ context.Context, _ snapshotsogen.OperationName) (snapshotsogen.APIKey, error) {
	return snapshotsogen.APIKey{APIKey: "APIKey " + testAPIKey}, nil
}

// snapshotJSON is what the API answers for Get/List/MetadataPut.
func snapshotJSON() map[string]any {
	return map[string]any{
		"id":          testSnapshot,
		"name":        "test-snapshot",
		"description": "after boot",
		"status":      "available",
		"size":        2,
		"volume_id":   "67baa7d1-08ea-4fc5-bef2-6b2465b7d227",
		"created_at":  "2019-05-29T05:32:41+0000",
		"region":      "Region",
		"region_id":   testRegionID,
		"project_id":  testProjectID,
		"metadata":    map[string]any{"bootable": "False"},
	}
}

// newMockServer answers all five snapshot operations and records requests.
func newMockServer(t *testing.T, requests *[]string) *httptest.Server {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/snapshots/", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*requests = append(*requests, r.Method+" "+r.URL.Path+" "+r.URL.RawQuery+" "+string(body))

		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodGet && !strings.HasSuffix(r.URL.Path, "/"+testSnapshot):
			// List
			_ = json.NewEncoder(w).Encode(map[string]any{
				"count":   1,
				"results": []any{snapshotJSON()},
			})
		case r.Method == http.MethodGet:
			// Get single
			_ = json.NewEncoder(w).Encode(snapshotJSON())
		case r.Method == http.MethodPut:
			// MetadataPut
			_ = json.NewEncoder(w).Encode(snapshotJSON())
		default:
			// Create / Delete -> task ids
			_ = json.NewEncoder(w).Encode(map[string]any{"tasks": []string{testTaskID}})
		}
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return server
}

// newClient builds the generated client against the mock server — the whole
// consumer-side setup there is.
func newClient(t *testing.T, serverURL string) *snapshotsogen.Client {
	t.Helper()

	client, err := snapshotsogen.NewClient(serverURL, security{})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	return client
}

// TestGeneratedClient_Create proves the happy path: one call, one typed
// response, auth header on the wire.
func TestGeneratedClient_Create(t *testing.T) {
	var requests []string
	server := newMockServer(t, &requests)
	client := newClient(t, server.URL)

	req := &snapshotsogen.SnapshotCreateRequest{
		Name:     "test-snapshot",
		VolumeID: "f0d19cec-5c3f-4853-886e-304915960ff6",
	}

	res, err := client.SnapshotsCreate(context.Background(), req, snapshotsogen.SnapshotsCreateParams{
		ProjectID: testProjectID,
		RegionID:  testRegionID,
	})
	if err != nil {
		t.Fatalf("SnapshotsCreate: %v", err)
	}

	if len(res.Tasks) != 1 || res.Tasks[0] != testTaskID {
		t.Fatalf("unexpected tasks: %+v", res.Tasks)
	}

	// The request hit the right URL.
	if !strings.Contains(requests[0], "POST /v1/snapshots/27520/8 ") {
		t.Fatalf("unexpected request: %s", requests[0])
	}
}

func TestGeneratedClient_CreateHTTPErrors(t *testing.T) {
	for _, status := range []int{400, 401, 403, 409, 500} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			const body = `{"message":"example error"}`
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_, _ = io.WriteString(w, body)
			}))
			defer server.Close()

			result, err := newClient(t, server.URL).SnapshotsCreate(context.Background(),
				&snapshotsogen.SnapshotCreateRequest{Name: "test", VolumeID: "volume"},
				snapshotsogen.SnapshotsCreateParams{ProjectID: testProjectID, RegionID: testRegionID})
			if result != nil {
				t.Fatalf("expected nil result, got %+v", result)
			}
			var statusErr *validate.UnexpectedStatusCodeError
			if !errors.As(err, &statusErr) || statusErr.StatusCode != status {
				t.Fatalf("expected HTTP %d status error, got %v", status, err)
			}
			got, readErr := io.ReadAll(statusErr.Payload.Body)
			if readErr != nil || string(got) != body {
				t.Fatalf("unexpected response body %q: %v", got, readErr)
			}
		})
	}
}

// TestGeneratedClient_List proves query params and the typed list response.
func TestGeneratedClient_List(t *testing.T) {
	var requests []string
	server := newMockServer(t, &requests)
	client := newClient(t, server.URL)

	res, err := client.SnapshotsList(context.Background(), snapshotsogen.SnapshotsListParams{
		ProjectID: testProjectID,
		RegionID:  testRegionID,
		VolumeID:  "f0d19cec-5c3f-4853-886e-304915960ff6",
		Limit:     10,
	})
	if err != nil {
		t.Fatalf("SnapshotsList: %v", err)
	}

	if !res.Count.Set || res.Count.Value != 1 {
		t.Fatalf("unexpected count: %+v", res.Count)
	}
	if len(res.Results) != 1 || res.Results[0].Name != "test-snapshot" {
		t.Fatalf("unexpected results: %+v", res.Results)
	}

	// Query params hit the wire.
	if !strings.Contains(requests[0], "volume_id=f0d19cec-5c3f-4853-886e-304915960ff6") ||
		!strings.Contains(requests[0], "limit=10") {
		t.Fatalf("query params missing: %s", requests[0])
	}
}

// TestGeneratedClient_ListWithoutOptionalParams proves that omitted optional
// query parameters are left out of the request.
func TestGeneratedClient_ListWithoutOptionalParams(t *testing.T) {
	var requests []string
	server := newMockServer(t, &requests)
	client := newClient(t, server.URL)

	res, err := client.SnapshotsList(context.Background(), snapshotsogen.SnapshotsListParams{
		ProjectID: testProjectID,
		RegionID:  testRegionID,
	})
	if err != nil {
		t.Fatalf("SnapshotsList: %v", err)
	}

	if !res.Count.Set || res.Count.Value != 1 {
		t.Fatalf("unexpected count: %+v", res.Count)
	}
	if len(res.Results) != 1 || res.Results[0].Name != "test-snapshot" {
		t.Fatalf("unexpected results: %+v", res.Results)
	}

	if requests[0] != "GET /v1/snapshots/27520/8  " {
		t.Fatalf("unexpected optional query params: %s", requests[0])
	}
}

// TestGeneratedClient_Get proves the single-entity path params flow.
func TestGeneratedClient_Get(t *testing.T) {
	var requests []string
	server := newMockServer(t, &requests)
	client := newClient(t, server.URL)

	res, err := client.SnapshotsGet(context.Background(), snapshotsogen.SnapshotsGetParams{
		ProjectID:  testProjectID,
		RegionID:   testRegionID,
		SnapshotID: testSnapshot,
	})
	if err != nil {
		t.Fatalf("SnapshotsGet: %v", err)
	}

	if res.ID != testSnapshot || res.Name != "test-snapshot" || res.Size != 2 {
		t.Fatalf("unexpected snapshot: %+v", res)
	}

	if !strings.Contains(requests[0], "GET /v1/snapshots/27520/8/726ecfcc-7fd0-4e30-a86e-7892524aa483") {
		t.Fatalf("unexpected request: %s", requests[0])
	}
}

// TestGeneratedClient_Delete proves the delete path and task response.
func TestGeneratedClient_Delete(t *testing.T) {
	var requests []string
	server := newMockServer(t, &requests)
	client := newClient(t, server.URL)

	res, err := client.SnapshotsDelete(context.Background(), snapshotsogen.SnapshotsDeleteParams{
		ProjectID:  testProjectID,
		RegionID:   testRegionID,
		SnapshotID: testSnapshot,
	})
	if err != nil {
		t.Fatalf("SnapshotsDelete: %v", err)
	}

	if len(res.Tasks) != 1 || res.Tasks[0] != testTaskID {
		t.Fatalf("unexpected tasks: %+v", res.Tasks)
	}
}

// TestGeneratedClient_MetadataPut proves the free-form metadata body.
func TestGeneratedClient_MetadataPut(t *testing.T) {
	var requests []string
	server := newMockServer(t, &requests)
	client := newClient(t, server.URL)

	res, err := client.SnapshotsUpdateMetadata(context.Background(),
		snapshotsogen.MetadataSchema{"key": "value"},
		snapshotsogen.SnapshotsUpdateMetadataParams{
			ProjectID:  testProjectID,
			RegionID:   testRegionID,
			SnapshotID: testSnapshot,
		},
	)
	if err != nil {
		t.Fatalf("SnapshotsUpdateMetadata: %v", err)
	}

	if res.ID != testSnapshot {
		t.Fatalf("unexpected snapshot: %+v", res)
	}

	// The flat metadata map went onto the wire as-is.
	var sent map[string]any
	if err := json.Unmarshal([]byte(lastBody(requests[0])), &sent); err != nil {
		t.Fatalf("request body is not JSON: %v", err)
	}
	if sent["key"] != "value" {
		t.Fatalf("unexpected metadata body: %s", requests[0])
	}
}

// TestGeneratedClient_Security proves the SecuritySource ends up as the
// Authorization header on every request.
func TestGeneratedClient_Security(t *testing.T) {
	var auths []string
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/snapshots/", func(w http.ResponseWriter, r *http.Request) {
		auths = append(auths, r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tasks":["` + testTaskID + `"]}`))
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client := newClient(t, server.URL)

	_, err := client.SnapshotsDelete(context.Background(), snapshotsogen.SnapshotsDeleteParams{
		ProjectID:  testProjectID,
		RegionID:   testRegionID,
		SnapshotID: testSnapshot,
	})
	if err != nil {
		t.Fatalf("SnapshotsDelete: %v", err)
	}

	if len(auths) != 1 || auths[0] != "APIKey "+testAPIKey {
		t.Fatalf("auth header missing: %+v", auths)
	}
}

// TestGeneratedClient_APIError proves non-2xx surfaces as an error without
// any manual status checking in consumer code.
func TestGeneratedClient_APIError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/snapshots/", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid parameter"}`))
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client := newClient(t, server.URL)

	res, err := client.SnapshotsDelete(context.Background(), snapshotsogen.SnapshotsDeleteParams{
		ProjectID:  testProjectID,
		RegionID:   testRegionID,
		SnapshotID: testSnapshot,
	})
	if err == nil {
		t.Fatalf("expected error, got response: %+v", res)
	}
	if res != nil {
		t.Fatalf("expected nil response, got: %+v", res)
	}
	if !strings.Contains(err.Error(), "unexpected status code") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// lastBody extracts the JSON body from a recorded "METHOD path query body" string.
func lastBody(recorded string) string {
	parts := strings.SplitN(recorded, " ", 4)
	if len(parts) < 4 {
		return ""
	}
	return parts[3]
}
