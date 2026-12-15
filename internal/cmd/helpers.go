package cmd

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/goharbormaster/harbormaster/internal/api"
	"github.com/goharbormaster/harbormaster/internal/logger"
	"github.com/goharbormaster/harbormaster/internal/ssh"
)

const jobPollInterval = 2 * time.Second

func setInsecureSSHHostKey() {
	ssh.SetInsecureHostKey(true)
}

func newAPIFlagSet(name string) (*flag.FlagSet, *string, *string) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	// Defaults stay empty here; newAPIClient resolves the effective
	// connection (flags > env > config context > built-in default).
	serverURL := fs.String("server", "", "HarborMaster API server URL (env HARBORMASTER_SERVER, else current config context)")
	token := fs.String("token", "", "API bearer token (env HARBORMASTER_TOKEN, else current config context)")
	return fs, serverURL, token
}

func newAPIClient(serverURL, token string) *api.Client {
	serverURL, token = resolveConnection(serverURL, token)
	return api.New(serverURL, api.WithToken(token),
		api.WithCookie(strings.TrimSpace(os.Getenv("HARBORMASTER_COOKIE"))))
}

func watchJobUntilDone(client *api.Client, clusterName string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ticker := time.NewTicker(jobPollInterval)
	defer ticker.Stop()

	printed := 0
	for {
		st, err := client.GetClusterStatusContext(ctx, clusterName)
		if err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("interrupted while waiting for job")
			}
			return err
		}

		if len(st.Logs) < printed {
			printed = 0
		}
		for ; printed < len(st.Logs); printed++ {
			fmt.Println(st.Logs[printed])
		}

		switch st.State {
		case "completed":
			return nil
		case "failed":
			return fmt.Errorf("job failed: %s", st.Error)
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("interrupted while waiting for job (job continues in background)")
		case <-ticker.C:
		}
	}
}

type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error {
	*m = append(*m, v)
	return nil
}

func parseKeyValueFlags(items []string, flagName string) (map[string]string, error) {
	res := make(map[string]string, len(items))
	for _, item := range items {
		k, v, ok := strings.Cut(item, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("invalid --%s %q: expected key=value", flagName, item)
		}
		res[strings.TrimSpace(k)] = v
	}
	return res, nil
}

func initLogger(levelStr string) {
	var level slog.Level
	switch strings.ToLower(strings.TrimSpace(levelStr)) {
	case "debug":
		level = slog.LevelDebug
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}
	slog.SetDefault(slog.New(logger.Handler("json", level)))
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func maskDSN(dsn string) string {
	u, err := url.Parse(dsn)
	if err == nil && u.User != nil {
		u.User = url.UserPassword("***", "***")
		return u.String()
	}
	return dsn
}
