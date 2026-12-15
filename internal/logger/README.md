# logger

`github.com/goharbormaster/harbormaster/internal/logger`

Logging setup for the server and CLI: builds `log/slog` handlers (level/format selection from `--log-level` / settings) so both processes share one structured-output format.

## Exported API

**Types:** `SlogHCLogger`

**Functions:** `Handler`, `NewHCLogAdapter`

**Methods:** `Log`, `Trace`, `Debug`, `Info`, `Warn`, `Error`, `IsTrace`, `IsDebug`, `IsInfo`, `IsWarn`, `IsError`, `ImpliedArgs`, `With`, `Name`, `Named`, `ResetNamed`, `SetLevel`, `GetLevel`, `StandardLogger`, `StandardWriter`

## Notes

- Plugin/SSH chatter is debug-level and secret-redacted at the call sites that emit it.
