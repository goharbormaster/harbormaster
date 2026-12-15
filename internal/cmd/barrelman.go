package cmd

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/goharbormaster/harbormaster/internal/api"
)

// RunBarrelman dispatches `harbormaster barrelman <list|info|fields|install|delete|test>`.
// Barrelmen are alerting plugins (RPC binaries under
// plugins/barrelmen/, plus the built-in "log" sink); like drydock
// commands they run against a running server over the API.
func RunBarrelman(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("missing barrelman subcommand (expected: list, info, fields, install, delete, test)")
	}
	sub, subArgs := args[0], args[1:]
	switch sub {
	case "list":
		return runBarrelmanList(subArgs)
	case "info":
		return runBarrelmanInfo(subArgs)
	case "fields":
		return runBarrelmanFields(subArgs)
	case "install":
		return runBarrelmanInstall(subArgs)
	case "delete", "remove":
		return runBarrelmanDelete(subArgs)
	case "test":
		return runBarrelmanTest(subArgs)
	default:
		return fmt.Errorf("unknown barrelman subcommand %q", sub)
	}
}

func findBarrelman(name string, serverURL, token string) (api.BarrelmanInfo, error) {
	barrelmen, err := newAPIClient(serverURL, token).ListBarrelmen()
	if err != nil {
		return api.BarrelmanInfo{}, err
	}
	for _, b := range barrelmen {
		if b.Name == name {
			return b, nil
		}
	}
	return api.BarrelmanInfo{}, fmt.Errorf("barrelman %q not found on server %s", name, serverURL)
}

func runBarrelmanList(args []string) error {
	fs, serverURL, token := newAPIFlagSet("barrelman list")
	if err := fs.Parse(args); err != nil {
		return err
	}
	barrelmen, err := newAPIClient(*serverURL, *token).ListBarrelmen()
	if err != nil {
		return err
	}
	if len(barrelmen) == 0 {
		fmt.Println("No barrelmen installed on the server.")
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "NAME\tOS/ARCH\tSIZE\tPATH")
	for _, d := range barrelmen {
		name := d.Name
		path := d.Path
		if d.Builtin {
			name += " (builtin)"
			path = "-"
		}
		fmt.Fprintf(w, "%s\t%s/%s\t%d\t%s\n", name, d.OS, d.Arch, d.SizeBytes, path)
	}
	return w.Flush()
}

func barrelmanNameArg(fs *flag.FlagSet, args []string, sub string) (string, string, string, string, error) {
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return "", "", "", "", err
	}
	name := ""
	if len(positional) > 0 {
		name = strings.TrimSpace(positional[0])
	}
	if name == "" {
		return "", "", "", "", fmt.Errorf("barrelman name is required: harbormaster barrelman %s <name>", sub)
	}
	return name, "", "", "", nil
}

func runBarrelmanInfo(args []string) error {
	fs, serverURL, token := newAPIFlagSet("barrelman info")
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	name := ""
	if len(positional) > 0 {
		name = strings.TrimSpace(positional[0])
	}
	if name == "" {
		return fmt.Errorf("barrelman name is required: harbormaster barrelman info <name>")
	}
	d, err := findBarrelman(name, *serverURL, *token)
	if err != nil {
		return err
	}
	fmt.Printf("Name:        %s\n", d.Name)
	fmt.Printf("Platform:    %s/%s\n", d.OS, d.Arch)
	fmt.Printf("Path:        %s\n", d.Path)
	fmt.Printf("Size:        %d bytes\n", d.SizeBytes)
	if d.Description != "" {
		fmt.Printf("Description: %s\n", firstLine(d.Description))
	}
	printSchemaFields("Fields", d.Schema)
	return nil
}

func runBarrelmanFields(args []string) error {
	fs, serverURL, token := newAPIFlagSet("barrelman fields")
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	name := ""
	if len(positional) > 0 {
		name = strings.TrimSpace(positional[0])
	}
	if name == "" {
		return fmt.Errorf("barrelman name is required: harbormaster barrelman fields <name>")
	}
	d, err := findBarrelman(name, *serverURL, *token)
	if err != nil {
		return err
	}
	fmt.Printf("%s (%s/%s)\n", d.Name, d.OS, d.Arch)
	printSchemaFields("Fields", d.Schema)
	if len(d.Schema) == 0 {
		fmt.Println("\nNo fields declared.")
	}
	return nil
}

func runBarrelmanInstall(args []string) error {
	fs, serverURL, token := newAPIFlagSet("barrelman install")
	nameFlag := fs.String("name", "", "Barrelman name (default: binary file stem / index name)")
	readmeFlag := fs.String("readme", "", "Path to a README.md to store beside the binary (optional)")
	version := fs.String("version", "", "Release tag to install (default: latest; release installs only)")
	allowUnverified := fs.Bool("allow-unverified", false, "Allow release installs without a checksums.txt asset")
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(positional) == 0 {
		return fmt.Errorf("binary path or plugin spec is required: harbormaster barrelman install <file>|<name>|<author>/<repo>[@version] [--name NAME] [--readme README.md]")
	}
	spec := positional[0]

	var readme []byte
	if *readmeFlag != "" {
		readme, err = os.ReadFile(*readmeFlag)
		if err != nil {
			return fmt.Errorf("read readme: %w", err)
		}
	}

	// Local file flow (existing behaviour): a path that exists on disk
	// is uploaded directly.
	if _, statErr := os.Stat(spec); statErr == nil {
		binary, err := os.ReadFile(spec)
		if err != nil {
			return fmt.Errorf("read plugin binary: %w", err)
		}
		name := strings.TrimSpace(*nameFlag)
		if name == "" {
			name = strings.TrimSuffix(filepath.Base(spec), filepath.Ext(spec))
		}
		fmt.Printf("Installing barrelman %q to %s...\n", name, *serverURL)
		if err := newAPIClient(*serverURL, *token).UploadBarrelman(name, binary, readme); err != nil {
			return fmt.Errorf("upload barrelman: %w", err)
		}
		fmt.Printf("Installed barrelman %q.\n", name)
		return nil
	}

	// Release flow: bare name resolves via the plugin index, otherwise
	// the spec is an author/repo[@version] or GitHub URL (same forms
	// as drydock install).
	ctx := context.Background()
	hc := &http.Client{Timeout: drydockDownloadTimeout}
	resolved, entryName, err := resolvePluginSpec(ctx, hc, spec, "barrelman")
	if err != nil {
		return err
	}
	author, repo, err := parseDrydockSpec(resolved)
	if err != nil {
		return err
	}
	if v := specVersion(resolved); v != "" && *version == "" {
		*version = v
	}
	binary, releaseReadme, desc, err := downloadDrydockRelease(ctx, hc, author, repo, *version, *allowUnverified)
	if err != nil {
		return err
	}
	if readme == nil {
		readme = releaseReadme
	}
	name := strings.TrimSpace(*nameFlag)
	if name == "" {
		name = entryName
	}
	if name == "" {
		name = strings.TrimPrefix(repo, "barrelman-")
	}
	fmt.Printf("Installing barrelman %q (%s) to %s...\n", name, desc, *serverURL)
	if err := newAPIClient(*serverURL, *token).UploadBarrelman(name, binary, readme); err != nil {
		return fmt.Errorf("upload barrelman: %w", err)
	}
	fmt.Printf("Installed barrelman %q.\n", name)
	return nil
}

func runBarrelmanDelete(args []string) error {
	fs, serverURL, token := newAPIFlagSet("barrelman delete")
	yes := fs.Bool("yes", false, "Skip confirmation prompt")
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	name := ""
	if len(positional) > 0 {
		name = strings.TrimSpace(positional[0])
	}
	if name == "" {
		return fmt.Errorf("barrelman name is required: harbormaster barrelman delete <name>")
	}
	if !*yes {
		fmt.Printf("Delete barrelman %q from server %s? [y/N] ", name, *serverURL)
		reader := bufio.NewReader(os.Stdin)
		answer, err := reader.ReadString('\n')
		if err != nil && answer == "" {
			return err
		}
		if ans := strings.ToLower(strings.TrimSpace(answer)); ans != "y" && ans != "yes" {
			fmt.Println("Aborted.")
			return nil
		}
	}
	if err := newAPIClient(*serverURL, *token).DeleteBarrelman(name); err != nil {
		return err
	}
	fmt.Printf("Deleted barrelman %q.\n", name)
	return nil
}

func runBarrelmanTest(args []string) error {
	fs, serverURL, token := newAPIFlagSet("barrelman test")
	severity := fs.String("severity", "warning", "Alert severity (info, warning, critical)")
	title := fs.String("title", "", "Alert title (default: test alert)")
	body := fs.String("body", "", "Alert body (default: generic test message)")
	clusterFlag := fs.String("cluster", "", "Test through this cluster's barrelman scope (cluster ID or name)")
	domainFlag := fs.String("domain", "", "Test through this domain's barrelman scope")
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	name := ""
	if len(positional) > 0 {
		name = strings.TrimSpace(positional[0])
	}
	if name == "" {
		return fmt.Errorf("barrelman name is required: harbormaster barrelman test <name>")
	}
	if *clusterFlag != "" && *domainFlag != "" {
		return fmt.Errorf("--cluster and --domain are mutually exclusive (each scope is unique)")
	}
	req := api.BarrelmanTestRequest{Title: *title, Body: *body, Severity: *severity}
	client := newAPIClient(*serverURL, *token)
	scope := "global scope"
	switch {
	case *clusterFlag != "":
		if err := client.TestBarrelmanCluster(*clusterFlag, name, req); err != nil {
			return err
		}
		scope = fmt.Sprintf("cluster %q scope", *clusterFlag)
	case *domainFlag != "":
		if err := client.TestBarrelmanDomain(*domainFlag, name, req); err != nil {
			return err
		}
		scope = fmt.Sprintf("domain %q scope", *domainFlag)
	default:
		if err := client.TestBarrelman(name, req); err != nil {
			return err
		}
	}
	fmt.Printf("Sent test alert via barrelman %q (%s).\n", name, scope)
	return nil
}
