package cmd

import (
	"time"

	"github.com/goharbormaster/harbormaster/internal/config"
)

// Version is the HarborMaster release version (see changelogs/). Release
// builds override it via -X ldflags with the git tag (release.yml).
var Version = "1.2.0"

// Defaults are owned by internal/config; these aliases keep the existing
// cmd call sites (help text, flag defaults) unchanged.
const (
	DefaultWebAddr  = config.DefaultAddr
	DefaultAPIURL   = config.DefaultAPIURL
	DefaultStoreDSN = config.DefaultStoreDSN
	ShutdownTimeout = 15 * time.Second
)
