package cmd

import (
	"fmt"

	"github.com/goharbormaster/harbormaster/internal/api"
)

func RunStatus(args []string) error {
	fs, serverURL, token := newAPIFlagSet("status")
	cluster := fs.String("cluster", "", "Cluster name to show status for (default: any running job)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	client := newAPIClient(*serverURL, *token)
	var st api.JobStatus
	var err error
	if *cluster != "" {
		st, err = client.GetClusterStatus(*cluster)
	} else {
		st, err = client.GetStatus()
	}
	if err != nil {
		return err
	}

	fmt.Printf("State: %s | Progress: %d%% | Stage: %s\n", st.State, st.Progress, st.Stage)
	for _, line := range st.Logs {
		fmt.Println(line)
	}
	return nil
}
