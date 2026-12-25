package apps

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/proc"
)

const (
	appReposDirName    = "app-repos"
	appRepoSyncTimeout = 5 * time.Minute
)

// appRepoBranchSafeRe mirrors the settings-side branch validation:
// conservative charset, never a leading dash (option-shaped).
var appRepoBranchSafeRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)

// AppRepositoryStatus is the sync state of one configured app
// repository, served to Settings → Apps.
type AppRepositoryStatus struct {
	Name         string `json:"name"`
	Source       string `json:"source"`
	Path         string `json:"path"`
	Branch       string `json:"branch,omitempty"`
	State        string `json:"state"` // "pending" | "ok" | "error"
	Apps         int    `json:"apps"`
	Bundles      int    `json:"bundles"`
	LastSyncedAt string `json:"lastSyncedAt,omitempty"`
	LastError    string `json:"lastError,omitempty"`
}

const (
	AppRepoStatePending = "pending"
	AppRepoStateOK      = "ok"
	AppRepoStateError   = "error"
)

// SetCatalogRepositories replaces the configured app repositories
// (Settings → Apps, applied live). Statuses of removed repositories
// are dropped; new ones start pending.
func (m *Manager) SetCatalogRepositories(repos []model.AppRepositoryConfig) {
	m.repoMu.Lock()
	m.appRepos = append([]model.AppRepositoryConfig(nil), repos...)
	if m.repoStatus == nil {
		m.repoStatus = make(map[string]AppRepositoryStatus)
	}
	keep := make(map[string]bool, len(repos))
	for _, r := range repos {
		keep[repoStatusKey(r)] = true
	}
	for k := range m.repoStatus {
		if !keep[k] {
			delete(m.repoStatus, k)
		}
	}
	m.invalidateCatalogCache()
	m.repoMu.Unlock()
	// Drop synced bundles of removed repositories, unless a sync is
	// running (it prunes at the end with the then-current list).
	if m.repoSyncMu.TryLock() {
		m.pruneRepoBundles(repos)
		m.repoSyncMu.Unlock()
	}
}

func (m *Manager) catalogRepositories() []model.AppRepositoryConfig {
	m.repoMu.RLock()
	defer m.repoMu.RUnlock()
	return append([]model.AppRepositoryConfig(nil), m.appRepos...)
}

func repoStatusKey(repo model.AppRepositoryConfig) string {
	return strings.ToLower(repo.EffectiveName())
}

// AppRepositoryStatuses returns the configured repositories with
// their last sync state (pending until first sync).
func (m *Manager) AppRepositoryStatuses() []AppRepositoryStatus {
	repos := m.catalogRepositories()
	m.repoMu.RLock()
	defer m.repoMu.RUnlock()
	out := make([]AppRepositoryStatus, 0, len(repos))
	for _, r := range repos {
		st, ok := m.repoStatus[repoStatusKey(r)]
		if !ok {
			st = AppRepositoryStatus{State: AppRepoStatePending}
			if root, rok := m.repoAppsRoot(r); rok {
				st.Apps = len(scanAppsDirectory(root, false, nil))
				if st.Apps > 0 || root != "" {
					st.State = AppRepoStateOK
				}
			}
		}
		st.Name = r.EffectiveName()
		st.Source = r.Source
		st.Path = r.Path
		st.Branch = r.Branch
		out = append(out, st)
	}
	if out == nil {
		out = []AppRepositoryStatus{}
	}
	return out
}

// ErrAppRepoSyncInProgress is returned when a repository sync is
// already running (syncs are serialized; callers map this to 409
// instead of queueing behind minutes of git operations).
var ErrAppRepoSyncInProgress = errors.New("app repository sync already in progress")

// SyncAppRepositories fetches every configured repository (git
// clone/pull into the cache dir, or local directory validation),
// refreshes statuses, and invalidates the catalog cache.
func (m *Manager) SyncAppRepositories(ctx context.Context) ([]AppRepositoryStatus, error) {
	if !m.repoSyncMu.TryLock() {
		return nil, ErrAppRepoSyncInProgress
	}
	defer m.repoSyncMu.Unlock()

	repos := m.catalogRepositories()
	for _, repo := range repos {
		st := m.syncOneAppRepository(ctx, repo)
		m.repoMu.Lock()
		if m.repoStatus == nil {
			m.repoStatus = make(map[string]AppRepositoryStatus)
		}
		m.repoStatus[repoStatusKey(repo)] = st
		m.repoMu.Unlock()
	}
	m.invalidateCatalogCache()
	m.pruneRepoBundles(m.catalogRepositories())
	return m.AppRepositoryStatuses(), nil
}

func (m *Manager) syncOneAppRepository(ctx context.Context, repo model.AppRepositoryConfig) AppRepositoryStatus {
	st := AppRepositoryStatus{
		Name:   repo.EffectiveName(),
		Source: repo.Source,
		Path:   repo.Path,
		Branch: repo.Branch,
		State:  AppRepoStatePending,
	}
	ctx, cancel := context.WithTimeout(ctx, appRepoSyncTimeout)
	defer cancel()

	root, err := m.fetchAppRepository(ctx, repo)
	if err != nil {
		st.State = AppRepoStateError
		st.LastError = err.Error()
		slog.Warn("app repository sync failed", "repo", st.Name, "source", repo.Source, "error", err)
		return st
	}
	st.Apps = len(scanAppsDirectory(root, false, nil))
	bundles, err := ImportRepoBundles(m.bundlesDir(), repoCacheSlug(repo), m.repoBaseDir(repo))
	if err != nil {
		st.State = AppRepoStateError
		st.LastError = err.Error()
		slog.Warn("app repository bundle sync failed", "repo", st.Name, "error", err)
		return st
	}
	st.Bundles = bundles
	st.State = AppRepoStateOK
	st.LastSyncedAt = time.Now().Format(time.RFC3339)
	slog.Info("app repository synced", "repo", st.Name, "apps", st.Apps, "bundles", st.Bundles, "root", root)
	return st
}

// fetchAppRepository materializes the repository's apps directory
// and returns it. Local sources are used in place; git sources are
// cloned/updated under <dataDir>/app-repos/<slug>-<hash8>.
func (m *Manager) fetchAppRepository(ctx context.Context, repo model.AppRepositoryConfig) (string, error) {
	src := strings.TrimSpace(repo.Source)
	if src == "" {
		return "", fmt.Errorf("repository source is empty")
	}
	if path, ok := localRepoPath(src); ok {
		root, err := joinAppsPath(path, repo.Path)
		if err != nil {
			return "", err
		}
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			return "", fmt.Errorf("local apps path %q not found", root)
		}
		return root, nil
	}

	// Defense in depth (settings validation enforces the same rules):
	// reject ext:: transports and option-shaped sources before git
	// ever sees them, and cap the branch to a conservative charset.
	if strings.HasPrefix(src, "-") || strings.Contains(src, "::") || strings.ContainsAny(src, " \t\r\n") {
		return "", fmt.Errorf("repository source %q is not allowed", src)
	}
	lowerSrc := strings.ToLower(src)
	if !strings.HasPrefix(lowerSrc, "https://") && !strings.HasPrefix(lowerSrc, "http://") &&
		!strings.HasPrefix(lowerSrc, "ssh://") && !strings.HasPrefix(lowerSrc, "git://") &&
		!strings.HasPrefix(lowerSrc, "git@") {
		return "", fmt.Errorf("repository source %q: only https/ssh/git URLs are allowed for remote sources", src)
	}
	if b := strings.TrimSpace(repo.Branch); b != "" && !appRepoBranchSafeRe.MatchString(b) {
		return "", fmt.Errorf("repository branch %q is not allowed", b)
	}

	gitPath, err := exec.LookPath("git")
	if err != nil {
		return "", fmt.Errorf("git executable not found (needed to sync repository %q): %w", repo.Source, err)
	}
	dest := filepath.Join(m.appReposCacheDir(), repoCacheSlug(repo))
	if err := os.MkdirAll(m.appReposCacheDir(), 0o755); err != nil {
		return "", fmt.Errorf("creating app repos cache dir: %w", err)
	}

	isClone := false
	if _, err := os.Stat(filepath.Join(dest, ".git")); err != nil {
		_ = os.RemoveAll(dest)
		args := []string{"clone", "--depth", "1"}
		if strings.TrimSpace(repo.Branch) != "" {
			args = append(args, "--branch", strings.TrimSpace(repo.Branch))
		}
		args = append(args, "--", src, dest)
		if err := runGit(ctx, gitPath, "", args...); err != nil {
			return "", fmt.Errorf("cloning %q: %w", src, err)
		}
		isClone = true
	}
	if !isClone {
		if err := runGit(ctx, gitPath, dest, "remote", "set-url", "origin", src); err != nil {
			return "", fmt.Errorf("updating remote of %q: %w", repo.EffectiveName(), err)
		}
		if err := runGit(ctx, gitPath, dest, "fetch", "--prune", "origin"); err != nil {
			return "", fmt.Errorf("fetching %q: %w", repo.Source, err)
		}
		if strings.TrimSpace(repo.Branch) != "" {
			branch := strings.TrimSpace(repo.Branch)
			if err := runGit(ctx, gitPath, dest, "checkout", "-f", branch); err != nil {
				return "", fmt.Errorf("checking out branch %q: %w", branch, err)
			}
			if err := runGit(ctx, gitPath, dest, "reset", "--hard", "origin/"+branch); err != nil {
				return "", fmt.Errorf("resetting to origin/%s: %w", branch, err)
			}
		} else if err := runGit(ctx, gitPath, dest, "reset", "--hard", "origin/HEAD"); err != nil {
			// Fall back to fast-forward pull when origin/HEAD is unset.
			if err2 := runGit(ctx, gitPath, dest, "pull", "--ff-only"); err2 != nil {
				return "", fmt.Errorf("updating %q: %w", repo.Source, err)
			}
		}
	}

	root, err := joinAppsPath(dest, repo.Path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("apps path %q not found in repository %q (path=%q)", root, repo.EffectiveName(), repo.Path)
	}
	return root, nil
}

func tailLines(s string, n int) string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return "(no output)"
	}
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func runGit(ctx context.Context, gitPath, dir string, args ...string) error {
	// Never allow the ext:: transport (arbitrary command execution
	// via a crafted repository URL), regardless of caller checks.
	args = append([]string{"-c", "protocol.ext.allow=never"}, args...)
	cmd := exec.CommandContext(ctx, gitPath, args...)
	proc.Hide(cmd)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	// Tail-capped capture: a runaway git clone/fetch must not buffer
	// unbounded output in memory (CombinedOutput grows without limit).
	out := newTailBuffer(256 << 10)
	cmd.Stdout = out
	cmd.Stderr = out
	err := cmd.Run()
	if err != nil {
		return fmt.Errorf("git %s: %w: %s", strings.Join(args[:min(2, len(args))], " "), err, tailLines(out.String(), 10))
	}
	return nil
}

// repoAppsRoot resolves the directory scanned for a repository's
// apps without fetching anything.
func (m *Manager) repoAppsRoot(repo model.AppRepositoryConfig) (string, bool) {
	if path, ok := localRepoPath(repo.Source); ok {
		root, err := joinAppsPath(path, repo.Path)
		if err != nil {
			return "", false
		}
		if info, err := os.Stat(root); err == nil && info.IsDir() {
			return root, true
		}
		return root, false
	}
	dest := filepath.Join(m.appReposCacheDir(), repoCacheSlug(repo))
	root, err := joinAppsPath(dest, repo.Path)
	if err != nil {
		return "", false
	}
	if info, err := os.Stat(root); err == nil && info.IsDir() {
		return root, true
	}
	return root, false
}

func (m *Manager) appReposCacheDir() string {
	return filepath.Join(filepath.Dir(m.AppsDir), appReposDirName)
}

// repoBaseDir is a repository's checkout root (local source in place, git
// source under the cache dir) - where bundles.yaml lives, independent of
// the apps subdirectory configured via Path.
func (m *Manager) repoBaseDir(repo model.AppRepositoryConfig) string {
	if path, ok := localRepoPath(repo.Source); ok {
		return path
	}
	return filepath.Join(m.appReposCacheDir(), repoCacheSlug(repo))
}

// bundlesDir is the bundles tree next to the apps directory
// (<data-dir>/bundles).
func (m *Manager) bundlesDir() string {
	return filepath.Join(filepath.Dir(m.AppsDir), BundlesDirName)
}

// pruneRepoBundles deletes synced bundle trees whose repository is no
// longer configured. Trees of configured repositories are kept (even when
// their last sync failed) and rewritten by the next successful sync.
func (m *Manager) pruneRepoBundles(repos []model.AppRepositoryConfig) {
	keep := make(map[string]bool, len(repos))
	for _, r := range repos {
		keep[repoCacheSlug(r)] = true
	}
	dir := filepath.Join(m.bundlesDir(), bundlesReposDirName)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if keep[e.Name()] {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			slog.Warn("removing stale repository bundles failed", "entry", e.Name(), "error", err)
		}
	}
}

func repoCacheSlug(repo model.AppRepositoryConfig) string {
	name := repo.EffectiveName()
	slug := strings.ToLower(name)
	var b strings.Builder
	for _, r := range slug {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		s = "repo"
	}
	sum := sha256.Sum256([]byte(repo.Source + "\x00" + name))
	return s + "-" + hex.EncodeToString(sum[:])[:8]
}

func localRepoPath(source string) (string, bool) {
	src := strings.TrimSpace(source)
	if strings.HasPrefix(src, "file://") {
		return strings.TrimPrefix(src, "file://"), true
	}
	if filepath.IsAbs(src) || filepath.VolumeName(src) != "" {
		return src, true
	}
	if strings.HasPrefix(src, "./") || strings.HasPrefix(src, "../") || strings.HasPrefix(src, ".\\") || strings.HasPrefix(src, "..\\") {
		if abs, err := filepath.Abs(src); err == nil {
			return abs, true
		}
		return src, true
	}
	return "", false
}

// joinAppsPath joins base+sub and guarantees the result stays
// inside base (sub is operator-configured, never trusted).
func joinAppsPath(base, sub string) (string, error) {
	base = filepath.Clean(base)
	joined := filepath.Join(base, filepath.FromSlash(strings.TrimSpace(sub)))
	rel, err := filepath.Rel(base, joined)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("apps path %q escapes repository root %q", sub, base)
	}
	return joined, nil
}
