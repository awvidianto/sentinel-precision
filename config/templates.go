package config

import (
	"embed"
)

// Prompt template seeds shipped with the binary. They are written once, on the
// first start where the operator has no active template for the key; after that
// the operator owns the versions and an upgrade never overwrites them.
//
//go:embed prompt-templates/*.md
var TemplateFS embed.FS
