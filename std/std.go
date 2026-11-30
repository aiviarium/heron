// Package std embeds the standard packages, which are Heron source. They're
// read and checked like any other package; the embedded copy is the fallback
// a newer copy from the registry replaces.
package std

import "embed"

// FS holds every standard package as <name>/package.heron and the files it
// includes, such as doc/package.heron for std/doc. An earlier major version
// kept installable beside the current one is <name>/v<major>/package.heron,
// as types/v1/package.heron for std/types@1.
//
//go:embed */*.heron */v1/*.heron site/icons
var FS embed.FS
