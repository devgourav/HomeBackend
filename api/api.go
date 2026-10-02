package api

import (
	_ "embed"
)

// OpenAPIYAML contains the raw embedded OpenAPI 3.1.0 specification.
//
//go:embed openapi.yaml
var OpenAPIYAML []byte
