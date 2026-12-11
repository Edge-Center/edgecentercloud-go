// Package snapshotgen contains code generated from the Edge Center Cloud API
// OpenAPI spec.
//
// Spec source: ../../specs/spec.json, the full spec snapshot as delivered by
// the Cloud API. The snapshot is not edited in this repository: the operations
// to generate are selected by tags in config.yaml, and spec fixes are made in
// the Cloud API upstream.
//
// Fields typed [T, null] in the spec (CreateSnapshotSchema.description) are
// generated as nullable.Nullable[T] via the nullable-type config option, so an
// unset field is omitted on the wire instead of serialized as JSON null,
// matching the legacy SDK.
package snapshotgen

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0 --config config.yaml ../../specs/spec.json
