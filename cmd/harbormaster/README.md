# harbormaster

`github.com/goharbormaster/harbormaster/cmd/harbormaster`

Binary entrypoint. `main` delegates to `internal/cmd.Execute`, maps returned errors to process exit codes (including the as-code exitError codes 1/2), and exits quietly for coded errors so CLI commands can control their own output.

## Exported API

## Notes

- Single main package; all command logic lives in `internal/cmd`.
- Build with `go build ./cmd/harbormaster` (release builds stamp `Version` via `-X` ldflags).
