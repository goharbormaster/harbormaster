# storage

`github.com/goharbormaster/harbormaster/internal/storage`

Entity-store backend selection. `OpenBackend` returns all entity stores (clusters, tokens, users, groups, jobs, domains, bare-metal hosts) over one selected backend: JSON files by default, or PostgreSQL/MySQL tables on one shared pool when the DSN is a SQL URL. First SQL start imports existing JSON once per store (`*.migrated` renames).

## Exported API

**Types:** `Backend`, `ClusterStore`, `TokenStore`, `UserStore`, `GroupStore`, `BareMetalHostStore`, `DomainStore`, `JobStore`

**Constants and variables:** `ErrNotFound`, `ErrAmbiguousCluster`, `ErrTokenNotFound`, `ErrUserNotFound`, `ErrGroupNotFound`, `ErrJobNotFound`, `ErrBareMetalHostNotFound`, `ErrDomainNotFound`

**Functions:** `NewDomainStore`, `NewBareMetalHostStore`, `NewClusterStore`, `NewTokenStore`, `NewUserStore`, `NewGroupStore`, `NewJobStore`, `OpenBackend`

**Methods:** `Close`

## Notes

- `Backend.Close` owns the shared pool and is idempotent; per-store `Close` is a no-op in SQL mode.
