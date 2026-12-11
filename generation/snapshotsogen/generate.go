// Package snapshotsogen contains the Snapshots client generated from the
// Edge Center Cloud API OpenAPI spec by ogen (ogen-go/ogen).
//
// Spec source: ../specs/spec.json, a Cloud API spec snapshot. The snapshot
// create response description has been synchronized with the Cloud API
// source; refresh the full spec when an updated export is available.
// Operations are selected by path_regex in .ogen.yml.
//
// Why ogen and not oapi-codegen: ogen generates the client shape the SDK
// wants —
//
//   - one method per operation, no WithResponse suffix and no response
//     envelopes: SnapshotDelete(ctx, params) (*TaskIdListSchema, error);
//   - the security scheme from the spec becomes a typed SecuritySource,
//     not a hand-written header hack;
//   - validation and JSON encoding are code-generated (no reflection).
//
// After ogen runs, simplifyparams replaces optional string and int query
// parameters with plain Go values. Zero values are omitted from requests;
// optional JSON fields and other parameters retain ogen wrappers.
package snapshotsogen

//go:generate go run github.com/ogen-go/ogen/cmd/ogen@v1.27.0 --config .ogen.yml --target . --package snapshotsogen --clean ../specs/spec.json
//go:generate go run ../cmd/simplifyparams .
