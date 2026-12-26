# stores

`github.com/goharbormaster/harbormaster/internal/storage/stores`

Concrete store implementations behind `internal/storage`'s interfaces: JSON file stores (jobs use write-behind coalescing — non-terminal upserts debounce, terminal flushes are synchronous) and SQL stores following a payload-blob pattern with dialect-correct placeholders/ESCAPE handling and reserved-word-safe table quoting.

## Exported API

**Types:** `SQLTuning`, `JSONClusterStore`, `SQLClusterStore`, `JSONTokenStore`, `SQLTokenStore`, `JSONUserStore`, `SQLUserStore`, `JSONGroupStore`, `SQLGroupStore`, `JSONJobStore`, `JSONBareMetalHostStore`, `JSONDomainStore`, `SQLJobStore`, `SQLDomainStore`, `SQLBareMetalHostStore`, `JSONNetworkPoolStore`, `SQLNetworkPoolStore`, `JSONDNSZoneStore`, `SQLDNSZoneStore`, `JSONDNSRecordStore`, `SQLDNSRecordStore`, `JSONMetricSampleStore`, `SQLMetricSampleStore`, `JSONQuartermasterStore`, `SQLQuartermasterStore`, `JSONBlueprintStore`, `SQLBlueprintStore`, `JSONSessionStore`, `SQLSessionStore`, `RedisSessionStore`

**Constants and variables:** `EnvSQLMaxOpenConns`, `EnvSQLMaxIdleConns`, `EnvSQLConnMaxLifetime`, `EnvSQLPingTimeout`, `EnvSQLQueryTimeout`, `DefaultSQLMaxOpenConns`, `DefaultSQLMaxIdleConns`, `DefaultSQLConnMaxLifetime`, `DefaultSQLPingTimeout`, `DefaultSQLQueryTimeout`, `ErrNotFound`, `ErrAmbiguousCluster`, `ErrTokenNotFound`, `ErrUserNotFound`, `ErrGroupNotFound`, `ErrJobNotFound`, `ErrBareMetalHostNotFound`, `ErrDomainNotFound`

**Functions:** `NewJSONClusterStore`, `NewJSONBareMetalHostStore`, `NewJSONDomainStore`, `NewJSONGroupStore`, `NewJSONJobStore`, `NewJSONTokenStore`, `NewJSONUserStore`, `NewPostgresClusterStore`, `MySQLDriverDSN`, `NewSQLClusterStore`, `NewSQLClusterStoreWithDB`, `OpenPooledSQL`, `NewPostgresBareMetalHostStore`, `NewSQLBareMetalHostStore`, `NewSQLBareMetalHostStoreWithDB`, `NewPostgresDomainStore`, `NewSQLDomainStore`, `NewSQLDomainStoreWithDB`, `NewPostgresGroupStore`, `NewSQLGroupStore`, `NewSQLGroupStoreWithDB`, `NewPostgresJobStore`, `NewSQLJobStore`, `NewSQLJobStoreWithDB`, `NewPostgresTokenStore`, `NewSQLTokenStore`, `NewSQLTokenStoreWithDB`, `DefaultSQLTuning`, `SQLTuningFromEnv`, `NewPostgresUserStore`, `NewSQLUserStore`, `NewSQLUserStoreWithDB`

**Methods:** `List`, `Get`, `GetByName`, `Upsert`, `Delete`, `Close`, `GetByID`, `Prune`, `GetByHash`, `Append`

## Notes

- SQL stores are covered by build-tagged integration tests against real PostgreSQL/MySQL.
