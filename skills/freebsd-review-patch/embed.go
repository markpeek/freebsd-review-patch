// Package reviewskill supplies the shared review instructions to the binary.
package reviewskill

import (
	"embed"
)

// Guidance is also read directly by the installed skill.
//
//go:embed references/review-guidance.md
var Guidance string

// Checks holds the detailed check files that Guidance links to. A headless
// review receives the ones whose triggers match the patch.
//
//go:embed references/checks/*.md
var Checks embed.FS
