package harbormaster

import "embed"

// DocsFS embeds the repository documentation served by the
// in-app Documentation view (GET /api/docs) plus the image
// assets the docs reference (GET /api/docs/assets/...).
// Embedding (rather than reading from disk) keeps the docs
// available in every deployment shape — release binaries and
// the Docker image ship no docs/ tree, and doc images would
// otherwise 404. Add new top-level docs to the patterns below;
// docs/*.md is picked up automatically.
var (
	//go:embed docs/*.md INSTALL.md README.md assets/screenshots/*.png assets/screenshots/*.gif assets/logos/*.png assets/logos/icons/*.png
	DocsFS embed.FS
)
