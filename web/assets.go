// Package web holds the static files of the pages: the styles, htmx and the page script.
package web

import "embed"

// Static has the paths of the addresses: static/css/styles.css is /static/css/styles.css.
//
//go:embed static
var Static embed.FS
