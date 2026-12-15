package cmd

import (
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/goharbormaster/harbormaster/internal/api"
	"github.com/goharbormaster/harbormaster/internal/model"
)

func RunCluster(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("missing cluster subcommand (expected: list, create, delete, kubeconfig)")
	}

	sub, subArgs := args[0], args[1:]
	switch sub {
	case "list":
		return runClusterList(subArgs)
	case "create":
		return runClusterCreate(subArgs)
	case "delete":
		return runClusterDelete(subArgs)
	case "kubeconfig":
		return runClusterKubeconfig(subArgs)
	default:
		return fmt.Errorf("unknown cluster subcommand %q", sub)
	}
}

func runClusterList(args []string) error {
	fs, serverURL, token := newAPIFlagSet("cluster list")
	if err := fs.Parse(args); err != nil {
		return err
	}

	clusters, err := newAPIClient(*serverURL, *token).ListClusters()
	if err != nil {
		return err
	}

	if len(clusters) == 0 {
		fmt.Println("No clusters registered.")
		return nil
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tDOMAIN\tPLATFORM\tNODES\tVIP\tSTATUS")
	for _, c := range clusters {
		nodeCount := len(c.Nodes)
		if nodeCount == 0 {
			nodeCount = c.Config.ControlPlane.Count + c.Config.Worker.Count + c.Config.LB.Count
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d\t%s\t%s\n",
			c.ID, c.Name, c.Domain, c.Platform, nodeCount, c.Config.Provision.ControlVIP, c.Status)
	}
	return w.Flush()
}

type clusterCreateArgs struct {
	serverURL  string
	token      string
	filePath   string
	platform   string
	force      bool
	wait       bool
	conn       map[string]string
	additional map[string]string
}

// parseClusterCreateArgs parses `cluster create` flags. Both repeatable
// key=value flags must be registered before the single Parse call, each
// bound to its own slice. (Previously --additional was bound to the conn
// slice and Parse ran twice, so additional config was always lost.)
func parseClusterCreateArgs(args []string) (clusterCreateArgs, error) {
	var out clusterCreateArgs

	fs, serverURL, token := newAPIFlagSet("cluster create")
	filePath := fs.String("f", "", "Path to cluster.yaml configuration file (required)")
	platform := fs.String("platform", "vmware-workstation", "Drydock plugin name")
	force := fs.Bool("force", false, "Force recreate existing VMs")
	wait := fs.Bool("wait", true, "Wait and stream progress until deployment completes")
	connFlags := multiFlag{}
	fs.Var(&connFlags, "conn", "Plugin connection key=value pair (can be repeated, e.g. --conn baseURL=http://127.0.0.1:8697)")
	additionalFlags := multiFlag{}
	fs.Var(&additionalFlags, "additional", "Plugin additional config key=value pair (can be repeated, e.g. --additional someVar=someVal)")

	if err := fs.Parse(args); err != nil {
		return clusterCreateArgs{}, err
	}
	if strings.TrimSpace(*filePath) == "" {
		return clusterCreateArgs{}, fmt.Errorf("flag -f <cluster.yaml> is required")
	}

	connMap, err := parseKeyValueFlags(connFlags, "conn")
	if err != nil {
		return clusterCreateArgs{}, err
	}
	additionalMap, err := parseKeyValueFlags(additionalFlags, "additional")
	if err != nil {
		return clusterCreateArgs{}, err
	}

	out.serverURL = *serverURL
	out.token = *token
	out.filePath = *filePath
	out.platform = *platform
	out.force = *force
	out.wait = *wait
	out.conn = connMap
	out.additional = additionalMap
	return out, nil
}

func runClusterCreate(args []string) error {
	parsed, err := parseClusterCreateArgs(args)
	if err != nil {
		return err
	}

	clusterCfg, err := model.LoadClusterConfig(parsed.filePath)
	if err != nil {
		return err
	}

	client := newAPIClient(parsed.serverURL, parsed.token)
	req := api.DeployRequest{
		Platform:   parsed.platform,
		PluginConn: model.PluginConfig{Conn: parsed.conn, Additional: parsed.additional},
		Cluster:    clusterCfg,
		Force:      parsed.force,
	}

	if err := client.CreateCluster(req); err != nil {
		return err
	}
	fmt.Printf("Deployment started for cluster %q...\n", clusterCfg.ClusterName)

	if parsed.wait {
		return watchJobUntilDone(client, clusterCfg.ClusterName)
	}
	return nil
}

func runClusterDelete(args []string) error {
	fs, serverURL, token := newAPIFlagSet("cluster delete")
	name := fs.String("name", "", "Cluster ID or (unique) name to delete (required)")
	wait := fs.Bool("wait", true, "Wait until deletion completes")
	if err := fs.Parse(args); err != nil {
		return err
	}

	clusterName := strings.TrimSpace(*name)
	if clusterName == "" {
		return fmt.Errorf("flag --name <cluster-id-or-name> is required")
	}

	client := newAPIClient(*serverURL, *token)
	if err := client.DeleteCluster(clusterName); err != nil {
		return err
	}
	fmt.Printf("Deletion started for cluster %q...\n", clusterName)

	if *wait {
		return watchJobUntilDone(client, clusterName)
	}
	return nil
}

func runClusterKubeconfig(args []string) error {
	fs, serverURL, token := newAPIFlagSet("cluster kubeconfig")
	name := fs.String("name", "", "Cluster ID or (unique) name (required)")
	out := fs.String("out", "", "Output file path (defaults to <name>.yaml)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	clusterName := strings.TrimSpace(*name)
	if clusterName == "" {
		return fmt.Errorf("flag --name <cluster-id-or-name> is required")
	}

	outPath := strings.TrimSpace(*out)
	if outPath == "" {
		outPath = clusterName + ".yaml"
	}

	if err := newAPIClient(*serverURL, *token).DownloadKubeconfig(clusterName, outPath); err != nil {
		return err
	}
	fmt.Printf("Saved kubeconfig to %s\n", outPath)
	return nil
}
