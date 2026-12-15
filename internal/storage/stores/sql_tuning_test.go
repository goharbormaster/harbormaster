package stores

import (
	"strings"
	"testing"
	"time"
)

func fakeEnv(vars map[string]string) func(string) string {
	return func(key string) string { return vars[key] }
}

func TestSQLTuningDefaults(t *testing.T) {
	got, err := sqlTuningFromEnv(fakeEnv(nil))
	if err != nil {
		t.Fatal(err)
	}
	want := DefaultSQLTuning()
	if got != want {
		t.Errorf("defaults = %+v, want %+v", got, want)
	}
	// The documented default values themselves.
	if DefaultSQLMaxOpenConns != 5 || DefaultSQLMaxIdleConns != 2 ||
		DefaultSQLConnMaxLifetime != 30*time.Minute ||
		DefaultSQLPingTimeout != 10*time.Second ||
		DefaultSQLQueryTimeout != 15*time.Second {
		t.Error("built-in defaults changed unexpectedly")
	}
	// Blank values count as unset.
	got, err = sqlTuningFromEnv(fakeEnv(map[string]string{EnvSQLMaxOpenConns: "  "}))
	if err != nil || got.MaxOpenConns != DefaultSQLMaxOpenConns {
		t.Errorf("blank env = %+v, %v", got, err)
	}
}

func TestSQLTuningFromEnvOverrides(t *testing.T) {
	got, err := sqlTuningFromEnv(fakeEnv(map[string]string{
		EnvSQLMaxOpenConns:    "42",
		EnvSQLMaxIdleConns:    "7",
		EnvSQLConnMaxLifetime: "90s",
		EnvSQLPingTimeout:     "3s",
		EnvSQLQueryTimeout:    "45s",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := SQLTuning{
		MaxOpenConns: 42, MaxIdleConns: 7, ConnMaxLifetime: 90 * time.Second,
		PingTimeout: 3 * time.Second, QueryTimeout: 45 * time.Second,
	}
	if got != want {
		t.Errorf("tuning = %+v, want %+v", got, want)
	}
	if got.pingTimeout() != 3*time.Second || got.queryTimeout() != 45*time.Second {
		t.Errorf("timeout accessors = %s/%s", got.pingTimeout(), got.queryTimeout())
	}
}

func TestSQLTuningZeroFallsBackToDefaults(t *testing.T) {
	var zero SQLTuning
	if zero.pingTimeout() != DefaultSQLPingTimeout || zero.queryTimeout() != DefaultSQLQueryTimeout {
		t.Error("zero tuning must fall back to default timeouts")
	}
}

func TestSQLTuningInvalidValues(t *testing.T) {
	cases := []struct {
		name string
		vars map[string]string
	}{
		{"non-integer conns", map[string]string{EnvSQLMaxOpenConns: "many"}},
		{"zero open conns", map[string]string{EnvSQLMaxOpenConns: "0"}},
		{"negative idle conns", map[string]string{EnvSQLMaxIdleConns: "-1"}},
		{"idle above open", map[string]string{EnvSQLMaxOpenConns: "2", EnvSQLMaxIdleConns: "9"}},
		{"bad duration", map[string]string{EnvSQLQueryTimeout: "soon"}},
		{"zero ping timeout", map[string]string{EnvSQLPingTimeout: "0s"}},
		{"negative query timeout", map[string]string{EnvSQLQueryTimeout: "-5s"}},
		{"negative lifetime", map[string]string{EnvSQLConnMaxLifetime: "-1m"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := sqlTuningFromEnv(fakeEnv(tc.vars)); err == nil {
				t.Errorf("expected error for %v", tc.vars)
			}
		})
	}
}

func TestSQLTuningFromRealEnv(t *testing.T) {
	t.Setenv(EnvSQLMaxOpenConns, "23")
	t.Setenv(EnvSQLMaxIdleConns, "4")
	got, err := SQLTuningFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if got.MaxOpenConns != 23 || got.MaxIdleConns != 4 {
		t.Errorf("env tuning = %+v", got)
	}
	// Errors name the offending variable.
	t.Setenv(EnvSQLMaxOpenConns, "lots")
	if _, err := SQLTuningFromEnv(); err == nil || !strings.Contains(err.Error(), EnvSQLMaxOpenConns) {
		t.Errorf("invalid env err = %v, want it to name %s", err, EnvSQLMaxOpenConns)
	}
}
