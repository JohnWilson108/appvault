// Package profiles embeds the built-in application profiles so a single
// binary can pack these apps without any external files.
package profiles

import "embed"

// FS holds every bundled *.yaml profile.
//
//go:embed *.yaml
var FS embed.FS
