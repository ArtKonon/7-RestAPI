// Package swagger embeds the OpenAPI specification and the Swagger UI page, so the
// server serves them no matter which directory it is started from.
package swagger

import "embed"

// Files holds index.html and init.js (Swagger UI) and openapi.yaml.
//
//go:embed index.html init.js openapi.yaml
var Files embed.FS
