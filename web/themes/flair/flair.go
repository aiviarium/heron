// Package flair embeds Flair, the docs theme Heron ships, so a site can
// name it as "heron:flair", or extend it, without installing it.
package flair

import "embed"

// FS holds the theme package: heron-theme.json, tokens.json and flair.css.
//
//go:embed heron-theme.json tokens.json flair.css
var FS embed.FS
