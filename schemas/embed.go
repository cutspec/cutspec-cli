package schemas

import _ "embed"

// TimelineSchemaJSON holds the embedded canonical timeline.schema.json contract.
//
//go:embed timeline.schema.json
var TimelineSchemaJSON []byte
