package cmd

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// kubectl-style client connection config: named contexts (server URL +
// bearer token) stored in a per-user YAML file, selected with
// `harbormaster config use-context`. Resolution order for API commands:
// explicit --server/--token flags > HARBORMASTER_SERVER/HARBORMASTER_TOKEN
// env > current context from the config file > built-in defaults.

type clientContext struct {
	Name   string `yaml:"name"`
	Server string `yaml:"server,omitempty"`
	Token  string `yaml:"token,omitempty"`
	User   string `yaml:"user,omitempty"`
}

type clientConfig struct {
	CurrentContext string          `yaml:"current-context,omitempty"`
	Contexts       []clientContext `yaml:"contexts,omitempty"`
}

func clientConfigPath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("HARBORMASTER_CONFIG")); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", herr
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "harbormaster", "config.yaml"), nil
}

func loadClientConfig() (*clientConfig, string, error) {
	path, err := clientConfigPath()
	if err != nil {
		return nil, "", err
	}
	cfg := &clientConfig{}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, path, nil
	}
	if err != nil {
		return nil, path, err
	}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, path, fmt.Errorf("parse %s: %w", path, err)
	}
	return cfg, path, nil
}

func saveClientConfig(cfg *clientConfig) error {
	path, err := clientConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	// The file holds bearer tokens: owner-only.
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	// WriteFile's mode only applies when creating: tighten an existing
	// file too (a pre-existing config may have been created world-readable).
	return os.Chmod(path, 0o600)
}

func (c *clientConfig) findContext(name string) *clientContext {
	for i := range c.Contexts {
		if c.Contexts[i].Name == name {
			return &c.Contexts[i]
		}
	}
	return nil
}

func (c *clientConfig) currentContext() *clientContext {
	if c.CurrentContext == "" {
		return nil
	}
	return c.findContext(c.CurrentContext)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// resolveConnection applies flag > env > config-file > default
// precedence. When a forwarded cookie is present (UI console child),
// the config file is skipped entirely so the server host's local
// contexts can never leak into a browser session.
func resolveConnection(flagServer, flagToken string) (string, string) {
	server := firstNonEmpty(flagServer, os.Getenv("HARBORMASTER_SERVER"))
	token := firstNonEmpty(flagToken, os.Getenv("HARBORMASTER_TOKEN"))
	if strings.TrimSpace(os.Getenv("HARBORMASTER_COOKIE")) == "" {
		if cfg, _, err := loadClientConfig(); err == nil {
			if cur := cfg.currentContext(); cur != nil {
				server = firstNonEmpty(server, cur.Server)
				token = firstNonEmpty(token, cur.Token)
			}
		}
	}
	if server == "" {
		server = DefaultAPIURL
	}
	return server, token
}

func maskToken(token string) string {
	token = strings.TrimSpace(token)
	if token == "" {
		return "(none)"
	}
	if len(token) <= 8 {
		return "***"
	}
	return token[:4] + "..." + token[len(token)-4:]
}

// --- `harbormaster config` subcommands ---

func RunConfig(args []string) error {
	if len(args) < 1 {
		printConfigUsage(os.Stderr)
		return fmt.Errorf("missing config subcommand")
	}
	sub, subArgs := args[0], args[1:]
	switch sub {
	case "view":
		return runConfigView(subArgs)
	case "set-context":
		return runConfigSetContext(subArgs)
	case "use-context":
		return runConfigUseContext(subArgs)
	case "get-contexts":
		return runConfigGetContexts(subArgs)
	case "delete-context":
		return runConfigDeleteContext(subArgs)
	case "current-context":
		return runConfigCurrentContext(subArgs)
	case "-h", "--help", "help":
		printConfigUsage(os.Stdout)
		return nil
	default:
		return fmt.Errorf("unknown config subcommand %q", sub)
	}
}

func printConfigUsage(w io.Writer) {
	fmt.Fprintf(w, `Manage CLI connection contexts (kubectl-style)

Usage:
  harbormaster config <command> [arguments]

Commands:
  view             Show the resolved connection (config file, context, server, masked token)
  set-context      Create or update a context: set-context NAME --server URL [--token T] [--user U] [--current]
  use-context      Switch the current context: use-context NAME
  get-contexts     List contexts (* marks the current one)
  delete-context   Delete a context: delete-context NAME
  current-context  Print the current context name

The config file lives at HARBORMASTER_CONFIG or under the per-user
config directory (harbormaster/config.yaml) and holds bearer tokens,
so it is written with owner-only permissions. Resolution order for
API commands: --server/--token flags > HARBORMASTER_SERVER /
HARBORMASTER_TOKEN env > current context > built-in defaults.
`)
}

func runConfigView(args []string) error {
	fs := flag.NewFlagSet("config view", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, path, err := loadClientConfig()
	if err != nil {
		return err
	}
	server, token := resolveConnection("", "")
	fmt.Printf("Config file: %s\n", path)
	if cfg.CurrentContext != "" {
		fmt.Printf("Current context: %s\n", cfg.CurrentContext)
	} else {
		fmt.Println("Current context: (none)")
	}
	fmt.Printf("Server: %s\n", server)
	fmt.Printf("Token: %s\n", maskToken(token))
	if len(cfg.Contexts) > 0 {
		names := make([]string, 0, len(cfg.Contexts))
		for _, c := range cfg.Contexts {
			names = append(names, c.Name)
		}
		fmt.Printf("Contexts: %s\n", strings.Join(names, ", "))
	}
	return nil
}

func runConfigSetContext(args []string) error {
	fs := flag.NewFlagSet("config set-context", flag.ContinueOnError)
	server := fs.String("server", "", "HarborMaster API server URL")
	token := fs.String("token", "", "API bearer token")
	user := fs.String("user", "", "Display user name recorded with the context")
	current := fs.Bool("current", false, "Switch to this context after saving")
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(positional) < 1 || strings.TrimSpace(positional[0]) == "" {
		return fmt.Errorf("context name is required: harbormaster config set-context NAME --server URL")
	}
	name := strings.TrimSpace(positional[0])

	cfg, path, err := loadClientConfig()
	if err != nil {
		return err
	}
	ctx := cfg.findContext(name)
	created := ctx == nil
	if created {
		cfg.Contexts = append(cfg.Contexts, clientContext{Name: name})
		ctx = &cfg.Contexts[len(cfg.Contexts)-1]
	}
	if strings.TrimSpace(*server) != "" {
		ctx.Server = strings.TrimSpace(*server)
	}
	if strings.TrimSpace(*token) != "" {
		ctx.Token = strings.TrimSpace(*token)
	}
	if strings.TrimSpace(*user) != "" {
		ctx.User = strings.TrimSpace(*user)
	}
	if ctx.Server == "" {
		return fmt.Errorf("--server is required when creating context %q", name)
	}
	if *current || cfg.CurrentContext == "" {
		cfg.CurrentContext = name
	}
	if err := saveClientConfig(cfg); err != nil {
		return err
	}
	fmt.Printf("Context %q saved.\n", name)
	if cfg.CurrentContext == name {
		fmt.Printf("Current context is now %q. (%s)\n", name, path)
	}
	return nil
}

func runConfigUseContext(args []string) error {
	fs := flag.NewFlagSet("config use-context", flag.ContinueOnError)
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(positional) < 1 || strings.TrimSpace(positional[0]) == "" {
		return fmt.Errorf("context name is required: harbormaster config use-context NAME")
	}
	name := strings.TrimSpace(positional[0])
	cfg, _, err := loadClientConfig()
	if err != nil {
		return err
	}
	if cfg.findContext(name) == nil {
		return fmt.Errorf("context %q not found (see 'harbormaster config get-contexts')", name)
	}
	cfg.CurrentContext = name
	if err := saveClientConfig(cfg); err != nil {
		return err
	}
	fmt.Printf("Switched to context %q.\n", name)
	return nil
}

func runConfigGetContexts(args []string) error {
	fs := flag.NewFlagSet("config get-contexts", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, _, err := loadClientConfig()
	if err != nil {
		return err
	}
	if len(cfg.Contexts) == 0 {
		fmt.Println("No contexts configured. Create one with: harbormaster config set-context NAME --server URL")
		return nil
	}
	fmt.Printf("%-8s %-16s %-40s %s\n", "CURRENT", "NAME", "SERVER", "USER")
	for _, c := range cfg.Contexts {
		marker := ""
		if c.Name == cfg.CurrentContext {
			marker = "*"
		}
		user := c.User
		if user == "" {
			user = "-"
		}
		fmt.Printf("%-8s %-16s %-40s %s\n", marker, c.Name, c.Server, user)
	}
	return nil
}

func runConfigDeleteContext(args []string) error {
	fs := flag.NewFlagSet("config delete-context", flag.ContinueOnError)
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(positional) < 1 || strings.TrimSpace(positional[0]) == "" {
		return fmt.Errorf("context name is required: harbormaster config delete-context NAME")
	}
	name := strings.TrimSpace(positional[0])
	cfg, _, err := loadClientConfig()
	if err != nil {
		return err
	}
	idx := -1
	for i := range cfg.Contexts {
		if cfg.Contexts[i].Name == name {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("context %q not found", name)
	}
	cfg.Contexts = append(cfg.Contexts[:idx], cfg.Contexts[idx+1:]...)
	if cfg.CurrentContext == name {
		cfg.CurrentContext = ""
	}
	if err := saveClientConfig(cfg); err != nil {
		return err
	}
	fmt.Printf("Context %q deleted.\n", name)
	return nil
}

func runConfigCurrentContext(args []string) error {
	fs := flag.NewFlagSet("config current-context", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, _, err := loadClientConfig()
	if err != nil {
		return err
	}
	if cfg.CurrentContext == "" {
		return fmt.Errorf("no current context configured")
	}
	fmt.Println(cfg.CurrentContext)
	return nil
}
