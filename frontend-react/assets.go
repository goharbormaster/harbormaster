// Package frontendreact embeds the built React UI (produced by
// `npm run build` in this directory) plus the i18n language packs
// and built-in theme metadata, so the Go server can serve the
// whole frontend from the binary. The dist directory is build
// output (gitignored except .gitkeep); CI and release builds run
// the Node build before compiling the binary.
package frontendreact

import "embed"

// FS contains the built React UI files (dist/index.html, dist/assets/...).
// The all: prefix is required so the dist/.gitkeep placeholder counts
// as an embeddable file before the first `npm run build` (go:embed
// ignores dotfiles by default and would fail with "contains no
// embeddable files").
//
//go:embed all:dist
//go:embed all:packs
//go:embed all:themes
var FS embed.FS
