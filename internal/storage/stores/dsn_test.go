package stores

import (
	"strings"
	"testing"
)

func TestMySQLDriverDSN(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    []string // substrings that must appear, in order-independent check
		wantErr string
	}{
		{
			name: "url style with port and params",
			in:   "mysql://user:pass@db.internal:3307/mydb?tls=skip-verify",
			want: []string{"user:pass@tcp(db.internal:3307)/mydb", "tls=skip-verify", "parseTime=true"},
		},
		{
			name: "url style default port",
			in:   "mysql://user:pass@localhost/harbormaster",
			want: []string{"user:pass@tcp(localhost:3306)/harbormaster"},
		},
		{
			name: "driver native with scheme passthrough",
			in:   "mysql://user:pass@tcp(127.0.0.1:3306)/db",
			want: []string{"user:pass@tcp(127.0.0.1:3306)/db"},
		},
		{
			name: "driver native without scheme passthrough",
			in:   "user:pass@unix(/var/run/mysqld.sock)/db",
			want: []string{"user:pass@unix(/var/run/mysqld.sock)/db"},
		},
		{
			name:    "missing user",
			in:      "mysql://db.internal/mydb",
			wantErr: "username",
		},
		{
			name:    "empty",
			in:      "   ",
			wantErr: "empty MySQL DSN",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := MySQLDriverDSN(tt.in)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("want error containing %q, got dsr=%q err=%v", tt.wantErr, got, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			for _, want := range tt.want {
				if !strings.Contains(got, want) {
					t.Errorf("DSN %q does not contain %q", got, want)
				}
			}
		})
	}
}
