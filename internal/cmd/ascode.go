package cmd

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/goharbormaster/harbormaster/internal/api"
	"github.com/goharbormaster/harbormaster/internal/ascode"
)

// HarborMaster-as-Code commands: export / plan / validate / apply
// over a harbor.yaml fleet spec. Execution is client-side like the
// rest of the CLI; plan talks to the server only to fetch live
// state for the diff.

const fleetSchemaComment = "# yaml-language-server: $schema=https://raw.githubusercontent.com/goharbormaster/harbormaster/main/schemas/harbor.schema.json\n"

func fleetFileFlags(fs *flag.FlagSet) *string {
	file := fs.String("f", "", "fleet spec file (harbor.yaml)")
	fs.StringVar(file, "file", "", "fleet spec file (harbor.yaml)")
	return file
}

func readFleetSpec(path string) (*ascode.FleetSpec, []byte, error) {
	if path == "" {
		return nil, nil, fmt.Errorf("-f/--file is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	spec, err := ascode.LoadSpec(data)
	if err != nil {
		return nil, nil, err
	}
	return spec, data, nil
}

func fetchLive(client *api.Client) (*ascode.LiveData, error) {
	clusters, err := client.ListClusters()
	if err != nil {
		return nil, fmt.Errorf("list clusters: %w", err)
	}
	live := &ascode.LiveData{
		Clusters:      clusters,
		AppsByCluster: map[string][]ascode.LiveApp{},
	}

	domains, err := client.ListDomains()
	if err != nil {
		return nil, fmt.Errorf("list domains: %w", err)
	}
	for _, d := range domains {
		live.Domains = append(live.Domains, ascode.LiveDomain{
			Name:        d.Domain,
			Description: d.Description,
			Managed:     d.Managed,
			Users:       d.Users,
			Groups:      d.Groups,
			LocalGroups: d.LocalGroups,
		})
	}

	settings, err := client.GetSettingsSubset()
	if err != nil {
		return nil, fmt.Errorf("get settings: %w", err)
	}
	if settings != nil {
		if s := settings.NodeAutoscaler; s != nil {
			live.Settings.NodeAutoscaler = &ascode.GlobalAutoscalerSpec{
				Enabled:                     s.Enabled,
				ScaleDownEnabled:            s.ScaleDownEnabled,
				PendingThresholdMinutes:     s.PendingThresholdMinutes,
				CooldownMinutes:             s.CooldownMinutes,
				ScaleUpUtilizationPercent:   s.ScaleUpUtilizationPercent,
				ScaleDownUtilizationPercent: s.ScaleDownUtilizationPercent,
			}
		}
		for _, r := range settings.AppRepositories {
			live.Settings.AppRepositories = append(live.Settings.AppRepositories, ascode.AppRepositorySpec{
				Name:   r.Name,
				Source: r.Source,
				Path:   r.Path,
				Branch: r.Branch,
			})
		}
		if s := settings.Updates; s != nil {
			live.Settings.Updates = &ascode.UpdatesSpec{CheckIntervalMinutes: s.CheckIntervalMinutes}
		}
		if s := settings.Pluto; s != nil {
			live.Settings.Pluto = &ascode.ToolSpec{BinPath: s.BinPath, AllowDownload: s.AllowDownload}
		}
		if s := settings.Trivy; s != nil {
			live.Settings.Trivy = &ascode.ToolSpec{BinPath: s.BinPath, AllowDownload: s.AllowDownload}
		}
	}

	for _, rec := range clusters {
		if rec.Kubeconfig == "" {
			continue
		}
		apps, err := client.ListClusterApps(rec.ID)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: installed apps for cluster %q: %v (skipped in export)\n", rec.Name, err)
			continue
		}
		for _, a := range apps {
			live.AppsByCluster[rec.ID] = append(live.AppsByCluster[rec.ID], ascode.LiveApp{
				Release:      a.Name,
				Namespace:    a.Namespace,
				Chart:        a.Chart,
				ChartVersion: a.ChartVersion,
				Status:       a.Status,
			})
		}
	}
	return live, nil
}

func RunExport(args []string) error {
	fs, serverURL, token := newAPIFlagSet("export")
	out := fs.String("o", "", "output file (default: stdout)")
	fs.StringVar(out, "out", "", "output file (default: stdout)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	client := newAPIClient(*serverURL, *token)
	live, err := fetchLive(client)
	if err != nil {
		return err
	}
	spec := ascode.BuildExport(*live)
	data, err := ascode.Marshal(spec)
	if err != nil {
		return err
	}
	payload := fleetSchemaComment + string(data)
	if *out != "" {
		if err := os.WriteFile(*out, []byte(payload), 0o644); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "wrote %s (%d clusters, %d domains, %d apps)\n", *out, len(spec.Clusters), len(spec.Domains), len(spec.Apps))
		return nil
	}
	fmt.Print(payload)
	return nil
}

func RunValidate(args []string) error {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	file := fleetFileFlags(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	spec, _, err := readFleetSpec(*file)
	if err != nil {
		return err
	}
	if err := ascode.Validate(spec); err != nil {
		return err
	}
	fmt.Printf("ok: %d clusters, %d domains, %d apps (no server contacted)\n", len(spec.Clusters), len(spec.Domains), len(spec.Apps))
	return nil
}

func RunPlan(args []string) error {
	fs, serverURL, token := newAPIFlagSet("plan")
	file := fleetFileFlags(fs)
	asJSON := fs.Bool("json", false, "print the plan as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	spec, _, err := readFleetSpec(*file)
	if err != nil {
		return err
	}
	if err := ascode.Validate(spec); err != nil {
		return err
	}
	expanded, err := ascode.ExpandEnv(spec)
	if err != nil {
		return err
	}
	client := newAPIClient(*serverURL, *token)
	live, err := fetchLive(client)
	if err != nil {
		return err
	}
	result := ascode.Plan(expanded, ascode.BuildExport(*live))

	if *asJSON {
		data, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(data))
	} else {
		for _, e := range result.Entries {
			line := fmt.Sprintf("%-9s %-18s %s", e.Action, e.Kind, e.Name)
			if e.Detail != "" {
				line += " — " + e.Detail
			}
			fmt.Println(line)
		}
		if len(result.Entries) == 0 {
			fmt.Println("no objects in spec or on server")
		}
	}
	if result.Drift {
		return &exitError{code: 2}
	}
	return nil
}

// RunApply reconciles the fleet spec through the API.
// --check is exactly `plan` (no mutations). Otherwise creates /
// updates / installs per the plan, streams deploy job logs when
// waiting, and exits 1 when anything failed or was blocked.
func RunApply(args []string) error {
	fs, serverURL, token := newAPIFlagSet("apply")
	file := fleetFileFlags(fs)
	check := fs.Bool("check", false, "plan only: show what would change, mutate nothing (same as `plan`)")
	noWait := fs.Bool("no-wait", false, "do not wait for cluster deploy jobs to finish")
	if err := fs.Parse(args); err != nil {
		return err
	}
	spec, _, err := readFleetSpec(*file)
	if err != nil {
		return err
	}
	if err := ascode.Validate(spec); err != nil {
		return err
	}
	expanded, err := ascode.ExpandEnv(spec)
	if err != nil {
		return err
	}
	client := newAPIClient(*serverURL, *token)
	live, err := fetchLive(client)
	if err != nil {
		return err
	}
	if *check {
		result := ascode.Plan(expanded, ascode.BuildExport(*live))
		for _, e := range result.Entries {
			line := fmt.Sprintf("%-9s %-18s %s", e.Action, e.Kind, e.Name)
			if e.Detail != "" {
				line += " — " + e.Detail
			}
			fmt.Println(line)
		}
		if result.Drift {
			return &exitError{code: 2}
		}
		return nil
	}
	baseDir := filepath.Dir(*file)
	var watch func(string) error
	wait := !*noWait
	if wait {
		watch = func(clusterName string) error { return watchJobUntilDone(client, clusterName) }
	}
	_, err = applyFleet(client, expanded, live, baseDir, wait, watch, os.Stdout)
	return err
}
