package adapter

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	edgecloud "github.com/Edge-Center/edgecentercloud-go/v2"
	snapshotgen "github.com/Edge-Center/edgecentercloud-go/v2/generation/snapshot/snapshotgen"
)

const (
	parityProjectID = 27520
	parityRegionID  = 8
	parityVolumeID  = "f0d19cec-5c3f-4853-886e-304915960ff6"
	parityTaskID    = "d478ae29-dedc-4869-82f0-96104425f565"
	parityAPIKey    = "test-api-key"
)

// parityRecord is what the mock server received from one SDK call.
type parityRecord struct {
	method string
	path   string
	query  string
	header http.Header
	body   string
}

// paritySnapshotBody is a snapshot-shaped JSON body for Get/List/MetadataUpdate.
const paritySnapshotBody = `{
	"region": "Region",
	"updated_at": "2019-05-29T05:39:20+0000",
	"created_at": "2019-05-29T05:32:41+0000",
	"name": "test-snapshot",
	"id": "726ecfcc-7fd0-4e30-a86e-7892524aa483",
	"region_id": 8,
	"project_id": 27520,
	"task_id": "a4d72afa-1c67-44af-9f91-0b893cd204da",
	"status": "available",
	"creator_task_id": "2358e3b1-5c42-4705-8950-6ddcfc19c3bd",
	"size": 2,
	"volume_id": "67baa7d1-08ea-4fc5-bef2-6b2465b7d227",
	"description": "after boot",
	"metadata": {"bootable": "False", "task_id": "a4d72afa-1c67-44af-9f91-0b893cd204da"}
}`

// parityClient starts a mock server under urlPrefix and returns a legacy
// client pointed at it. Every request is recorded and answered with the
// task response.
func parityClient(t *testing.T, requests *[]parityRecord, urlPrefix string) *edgecloud.Client {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc(urlPrefix+"/v1/snapshots/", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("failed to read request body: %v", err)
		}

		*requests = append(*requests, parityRecord{
			method: r.Method,
			path:   r.URL.Path,
			query:  r.URL.RawQuery,
			header: r.Header.Clone(),
			body:   string(body),
		})

		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/v1/snapshots/"+strconv.Itoa(parityProjectID)+"/"+strconv.Itoa(parityRegionID)):
			_, _ = w.Write([]byte(`{"count":1,"results":[` + paritySnapshotBody + `]}`))
		case r.Method == http.MethodGet || r.Method == http.MethodPut:
			_, _ = w.Write([]byte(paritySnapshotBody))
		default:
			_, _ = w.Write([]byte(`{"tasks":["` + parityTaskID + `"]}`))
		}
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client, err := edgecloud.New(
		nil,
		edgecloud.SetAPIKey(parityAPIKey),
		edgecloud.SetBaseURL(server.URL+urlPrefix),
		edgecloud.SetProject(parityProjectID),
		edgecloud.SetRegion(parityRegionID),
	)
	require.NoError(t, err)

	return client
}

// decodeJSONBody parses a JSON body into a map, so that key order does not
// matter and missing keys are distinguishable from null values.
func decodeJSONBody(t *testing.T, body string) map[string]any {
	t.Helper()

	var decoded map[string]any
	require.NoError(t, json.Unmarshal([]byte(body), &decoded))

	return decoded
}

// TestSnapshots_Create_Parity_LegacyVsGenerated drives the hand-written and
// the generated Create through the same kind of mock server and asserts that
// the requests and the results are identical.
func TestSnapshots_Create_Parity_LegacyVsGenerated(t *testing.T) {
	t.Parallel()

	request := &edgecloud.SnapshotCreateRequest{
		Name:        "test-snapshot",
		VolumeID:    parityVolumeID,
		Description: "after boot",
		Metadata:    edgecloud.Metadata{"key": "value"},
	}

	// The empty prefix matches the test servers, "/cloud" matches the shape
	// of the default base URL, which carries a path prefix.
	for _, urlPrefix := range []string{"", "/cloud"} {
		t.Run("base path "+strconv.Quote(urlPrefix), func(t *testing.T) {
			t.Parallel()

			var legacyRequests []parityRecord
			legacyTasks, legacyResp, err := parityClient(t, &legacyRequests, urlPrefix).Snapshots.Create(context.Background(), request)
			require.NoError(t, err)
			require.Len(t, legacyRequests, 1)

			var generatedRequests []parityRecord
			client := parityClient(t, &generatedRequests, urlPrefix)
			generatedTasks, generatedResp, err := NewSnapshotsService(client).Create(context.Background(), request)
			require.NoError(t, err)
			require.Len(t, generatedRequests, 1)

			legacyReq, generatedReq := legacyRequests[0], generatedRequests[0]

			// HTTP level: method, path with project and region, headers.
			assert.Equal(t, http.MethodPost, generatedReq.method)
			assert.Equal(t, legacyReq.path, generatedReq.path)
			assert.Equal(
				t,
				urlPrefix+"/v1/snapshots/"+strconv.Itoa(parityProjectID)+"/"+strconv.Itoa(parityRegionID),
				generatedReq.path,
			)

			for _, header := range []string{"Authorization", "Content-Type", "Accept", "User-Agent"} {
				assert.Equal(t, legacyReq.header.Get(header), generatedReq.header.Get(header), "header %s mismatch", header)
			}

			assert.Equal(t, "APIKey "+parityAPIKey, generatedReq.header.Get("Authorization"))

			// JSON body.
			assert.Equal(t, decodeJSONBody(t, legacyReq.body), decodeJSONBody(t, generatedReq.body))
			assert.Equal(
				t,
				map[string]any{
					"name":        "test-snapshot",
					"volume_id":   parityVolumeID,
					"description": "after boot",
					"metadata":    map[string]any{"key": "value"},
				},
				decodeJSONBody(t, generatedReq.body),
			)

			// Decoded result and HTTP status.
			assert.Equal(t, legacyTasks, generatedTasks)
			assert.Equal(t, &edgecloud.TaskResponse{Tasks: []string{parityTaskID}}, generatedTasks)
			require.NotNil(t, generatedResp)
			assert.Equal(t, http.StatusOK, generatedResp.StatusCode)
			assert.Equal(t, legacyResp.StatusCode, generatedResp.StatusCode)
		})
	}
}

// TestSnapshots_Delete_Parity_LegacyVsGenerated asserts the wire and result
// parity of the generated Delete.
func TestSnapshots_Delete_Parity_LegacyVsGenerated(t *testing.T) {
	t.Parallel()

	snapshotID := "726ecfcc-7fd0-4e30-a86e-7892524aa483"

	var legacyRequests []parityRecord
	legacyTasks, _, err := parityClient(t, &legacyRequests, "").Snapshots.Delete(context.Background(), snapshotID)
	require.NoError(t, err)

	var generatedRequests []parityRecord
	generatedTasks, _, err := NewSnapshotsService(parityClient(t, &generatedRequests, "")).Delete(context.Background(), snapshotID)
	require.NoError(t, err)

	assert.Equal(t, legacyRequests[0].method, generatedRequests[0].method)
	assert.Equal(t, http.MethodDelete, generatedRequests[0].method)
	assert.Equal(t, legacyRequests[0].path, generatedRequests[0].path)
	assert.Equal(t, "APIKey "+parityAPIKey, generatedRequests[0].header.Get("Authorization"))
	assert.Empty(t, generatedRequests[0].query)

	assert.Equal(t, legacyTasks, generatedTasks)
	assert.Equal(t, &edgecloud.TaskResponse{Tasks: []string{parityTaskID}}, generatedTasks)
}

// TestSnapshots_Get_Parity_LegacyVsGenerated asserts the wire and result
// parity of the generated Get.
func TestSnapshots_Get_Parity_LegacyVsGenerated(t *testing.T) {
	t.Parallel()

	snapshotID := "726ecfcc-7fd0-4e30-a86e-7892524aa483"

	var legacyRequests []parityRecord
	legacySnapshot, _, err := parityClient(t, &legacyRequests, "").Snapshots.Get(context.Background(), snapshotID)
	require.NoError(t, err)

	var generatedRequests []parityRecord
	generatedSnapshot, _, err := NewSnapshotsService(parityClient(t, &generatedRequests, "")).Get(context.Background(), snapshotID)
	require.NoError(t, err)

	assert.Equal(t, legacyRequests[0].method, generatedRequests[0].method)
	assert.Equal(t, legacyRequests[0].path, generatedRequests[0].path)
	assert.Equal(t, "APIKey "+parityAPIKey, generatedRequests[0].header.Get("Authorization"))

	assert.Equal(t, legacySnapshot, generatedSnapshot)
}

// TestSnapshots_List_Parity_LegacyVsGenerated asserts the wire and result
// parity of the generated List, including the query parameters.
func TestSnapshots_List_Parity_LegacyVsGenerated(t *testing.T) {
	t.Parallel()

	options := &edgecloud.SnapshotListOptions{VolumeID: parityVolumeID, Limit: 10}

	var legacyRequests []parityRecord
	legacySnapshots, _, err := parityClient(t, &legacyRequests, "").Snapshots.List(context.Background(), options)
	require.NoError(t, err)

	var generatedRequests []parityRecord
	generatedSnapshots, _, err := NewSnapshotsService(parityClient(t, &generatedRequests, "")).List(context.Background(), options)
	require.NoError(t, err)

	assert.Equal(t, legacyRequests[0].method, generatedRequests[0].method)
	assert.Equal(t, legacyRequests[0].path, generatedRequests[0].path)
	// Parameter order is not part of the contract: addOptions sorts the query
	// alphabetically, the generated client keeps the struct field order.
	assert.ElementsMatch(t, strings.Split(legacyRequests[0].query, "&"), strings.Split(generatedRequests[0].query, "&"))
	assert.ElementsMatch(
		t,
		[]string{"limit=10", "volume_id=" + parityVolumeID},
		strings.Split(generatedRequests[0].query, "&"),
	)

	assert.Equal(t, legacySnapshots, generatedSnapshots)
	assert.Len(t, generatedSnapshots, 1)
}

// TestSnapshots_List_WithoutOptions_Parity asserts that a nil options value
// produces a request without any query parameters, like the legacy path.
func TestSnapshots_List_WithoutOptions_Parity(t *testing.T) {
	t.Parallel()

	var generatedRequests []parityRecord
	snapshots, _, err := NewSnapshotsService(parityClient(t, &generatedRequests, "")).List(context.Background(), nil)
	require.NoError(t, err)
	require.Len(t, generatedRequests, 1)

	assert.Empty(t, generatedRequests[0].query)
	assert.Len(t, snapshots, 1)
}

// TestSnapshots_MetadataUpdate_Parity_LegacyVsGenerated asserts the wire and
// result parity of the generated MetadataUpdate, including the raw JSON body.
func TestSnapshots_MetadataUpdate_Parity_LegacyVsGenerated(t *testing.T) {
	t.Parallel()

	snapshotID := "726ecfcc-7fd0-4e30-a86e-7892524aa483"
	request := &edgecloud.MetadataCreateRequest{Metadata: edgecloud.Metadata{"key": "value", "cost-center": "Atlanta"}}

	var legacyRequests []parityRecord
	legacySnapshot, _, err := parityClient(t, &legacyRequests, "").Snapshots.MetadataUpdate(context.Background(), snapshotID, request)
	require.NoError(t, err)

	var generatedRequests []parityRecord
	generatedSnapshot, _, err := NewSnapshotsService(parityClient(t, &generatedRequests, "")).MetadataUpdate(context.Background(), snapshotID, request)
	require.NoError(t, err)

	assert.Equal(t, legacyRequests[0].method, generatedRequests[0].method)
	assert.Equal(t, http.MethodPut, generatedRequests[0].method)
	assert.Equal(t, legacyRequests[0].path, generatedRequests[0].path)
	assert.Equal(t, legacyRequests[0].query, generatedRequests[0].query)
	assert.Equal(t, "APIKey "+parityAPIKey, generatedRequests[0].header.Get("Authorization"))
	assert.Equal(t, decodeJSONBody(t, legacyRequests[0].body), decodeJSONBody(t, generatedRequests[0].body))
	assert.Equal(t, map[string]any{"key": "value", "cost-center": "Atlanta"}, decodeJSONBody(t, generatedRequests[0].body))

	assert.Equal(t, legacySnapshot, generatedSnapshot)
}

// TestSnapshots_Create_Generated_MinimalBody asserts that optional fields are
// omitted, not serialized as null, matching the legacy wire format.
func TestSnapshots_Create_Generated_MinimalBody(t *testing.T) {
	t.Parallel()

	request := &edgecloud.SnapshotCreateRequest{Name: "test-snapshot", VolumeID: parityVolumeID}

	var requests []parityRecord
	client := parityClient(t, &requests, "")

	tasks, resp, err := NewSnapshotsService(client).Create(context.Background(), request)
	require.NoError(t, err)
	require.Len(t, requests, 1)
	assert.Equal(t, &edgecloud.TaskResponse{Tasks: []string{parityTaskID}}, tasks)
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	body := decodeJSONBody(t, requests[0].body)
	assert.Equal(t, "test-snapshot", body["name"])
	assert.Equal(t, parityVolumeID, body["volume_id"])
	assert.NotContains(t, body, "description")
	assert.NotContains(t, body, "metadata")
}

// TestSnapshots_Create_Generated_NilBody keeps the legacy validation error and
// sends no request.
func TestSnapshots_Create_Generated_NilBody(t *testing.T) {
	t.Parallel()

	var requests []parityRecord
	client := parityClient(t, &requests, "")

	tasks, resp, err := NewSnapshotsService(client).Create(context.Background(), nil)
	require.Error(t, err)

	var argError *edgecloud.ArgError
	require.ErrorAs(t, err, &argError)
	assert.Nil(t, tasks)
	assert.Nil(t, resp)
	assert.Empty(t, requests, "no request expected for nil body")
}

// TestSnapshots_MetadataUpdate_Generated_NilBody keeps the legacy validation
// error and sends no request.
func TestSnapshots_MetadataUpdate_Generated_NilBody(t *testing.T) {
	t.Parallel()

	var requests []parityRecord
	client := parityClient(t, &requests, "")

	snapshot, resp, err := NewSnapshotsService(client).MetadataUpdate(context.Background(), "726ecfcc-7fd0-4e30-a86e-7892524aa483", nil)
	require.Error(t, err)

	var argError *edgecloud.ArgError
	require.ErrorAs(t, err, &argError)
	assert.Nil(t, snapshot)
	assert.Nil(t, resp)
	assert.Empty(t, requests, "no request expected for nil body")
}

// TestSnapshots_Delete_Generated_InvalidUUID keeps the legacy argument
// validation and sends no request.
func TestSnapshots_Delete_Generated_InvalidUUID(t *testing.T) {
	t.Parallel()

	var requests []parityRecord
	client := parityClient(t, &requests, "")

	tasks, resp, err := NewSnapshotsService(client).Delete(context.Background(), "not-a-uuid")
	require.Error(t, err)

	var argError *edgecloud.ArgError
	require.ErrorAs(t, err, &argError)
	assert.Nil(t, tasks)
	require.NotNil(t, resp)
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	assert.Empty(t, requests, "no request expected for an invalid UUID")
}

// TestSnapshots_Get_Generated_InvalidUUID keeps the legacy argument
// validation and sends no request.
func TestSnapshots_Get_Generated_InvalidUUID(t *testing.T) {
	t.Parallel()

	var requests []parityRecord
	client := parityClient(t, &requests, "")

	snapshot, resp, err := NewSnapshotsService(client).Get(context.Background(), "not-a-uuid")
	require.Error(t, err)

	var argError *edgecloud.ArgError
	require.ErrorAs(t, err, &argError)
	assert.Nil(t, snapshot)
	require.NotNil(t, resp)
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	assert.Empty(t, requests, "no request expected for an invalid UUID")
}

// TestSnapshots_Create_Generated_RegionNotSet keeps the legacy client
// validation and sends no request.
func TestSnapshots_Create_Generated_RegionNotSet(t *testing.T) {
	t.Parallel()

	var requests []parityRecord
	client := parityClient(t, &requests, "")
	client.Region = 0

	tasks, resp, err := NewSnapshotsService(client).Create(context.Background(), &edgecloud.SnapshotCreateRequest{
		Name:     "test-snapshot",
		VolumeID: parityVolumeID,
	})
	require.Error(t, err)

	var argError *edgecloud.ArgError
	require.ErrorAs(t, err, &argError)
	assert.Nil(t, tasks)
	require.NotNil(t, resp)
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	assert.Empty(t, requests, "no request expected when the region is not set")
}

// TestSnapshots_Create_Generated_APIError asserts that a non-2xx response
// surfaces as *edgecloud.ResponseError, like on the legacy path.
func TestSnapshots_Create_Generated_APIError(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/snapshots/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid parameter"}`))
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client, err := edgecloud.New(
		nil,
		edgecloud.SetBaseURL(server.URL),
		edgecloud.SetProject(parityProjectID),
		edgecloud.SetRegion(parityRegionID),
	)
	require.NoError(t, err)

	tasks, resp, err := NewSnapshotsService(client).Create(context.Background(), &edgecloud.SnapshotCreateRequest{
		Name:     "test-snapshot",
		VolumeID: parityVolumeID,
	})
	require.Error(t, err)
	assert.Nil(t, tasks)

	var responseError *edgecloud.ResponseError
	require.True(t, errors.As(err, &responseError), "expected *edgecloud.ResponseError, got %T", err)
	assert.Equal(t, "invalid parameter", responseError.Message)

	require.NotNil(t, resp)
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

// jsonFields maps struct json-tag names to their kinds (optional fields are
// pointer-based, required are plain). It fails the test for types without
// json tags.
func jsonFields(t *testing.T, typ reflect.Type) map[string]string {
	t.Helper()

	fields := make(map[string]string, typ.NumField())
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)

		tag := field.Tag.Get("json")
		require.NotEmpty(t, tag, "%s.%s has no json tag", typ.Name(), field.Name)

		name, directive, _ := strings.Cut(tag, ",")
		kind := "required"
		if strings.Contains(directive, "omitempty") {
			kind = "optional"
		} else if field.Type.Kind() == reflect.Ptr {
			// Optional fields without omitempty still serialize as null only
			// when set, matching the legacy omitempty wire behavior.
			kind = "optional"
		}

		fields[name] = kind
	}

	return fields
}

// assertJSONFieldParity fails when the legacy and generated types drift
// apart: a field is added, removed, renamed, or its optionality changes.
// The error message names the adapter place to update.
func assertJSONFieldParity(t *testing.T, legacyType, genType reflect.Type, adapterHint string) {
	t.Helper()

	legacyFields := jsonFields(t, legacyType)
	genFields := jsonFields(t, genType)

	for name, kind := range legacyFields {
		genKind, ok := genFields[name]
		if !ok {
			assert.Failf(t, "legacy field missing in generated type",
				"json field %q exists in %s but not in %s: the spec snapshot is likely stale, "+
					"re-check the upstream spec and re-run go generate",
				name, legacyType.Name(), genType.Name())
			continue
		}

		assert.Equal(t, kind, genKind, "optionality of json field %q differs between %s and %s",
			name, legacyType.Name(), genType.Name())
	}

	for name := range genFields {
		if _, ok := legacyFields[name]; !ok {
			assert.Failf(t, "generated field missing in legacy type",
				"json field %q exists in %s but not in %s: the API evolved; extend the legacy type and %s",
				name, genType.Name(), legacyType.Name(), adapterHint)
		}
	}
}

// TestSnapshot_CreateRequest_NoDrift guards against a silent drift when the
// API gains a new field. The generated type gets it after re-running go
// generate, while the legacy one (and the hand-written mapping in
// toSnapshotGenCreateRequest) lags behind without any compile error.
func TestSnapshot_CreateRequest_NoDrift(t *testing.T) {
	t.Parallel()

	assertJSONFieldParity(
		t,
		reflect.TypeOf(edgecloud.SnapshotCreateRequest{}),
		reflect.TypeOf(snapshotgen.CreateSnapshotSchema{}),
		"toSnapshotGenCreateRequest in generation/adapter/snapshots.go",
	)
}

// TestTaskResponse_NoDrift guards the response side: new task fields would be
// dropped silently by the legacy TaskResponse and fromSnapshotGenTaskResponse.
func TestTaskResponse_NoDrift(t *testing.T) {
	t.Parallel()

	assertJSONFieldParity(
		t,
		reflect.TypeOf(edgecloud.TaskResponse{}),
		reflect.TypeOf(snapshotgen.TaskIdListSchema{}),
		"fromSnapshotGenTaskResponse in generation/adapter/snapshots.go",
	)
}

// TestSnapshot_NoDrift guards the Get/List/MetadataUpdate response side.
func TestSnapshot_NoDrift(t *testing.T) {
	t.Parallel()

	assertJSONFieldParity(
		t,
		reflect.TypeOf(edgecloud.Snapshot{}),
		reflect.TypeOf(snapshotgen.SnapshotSchema{}),
		"fromGenSnapshot in generation/adapter/snapshots.go",
	)
}
