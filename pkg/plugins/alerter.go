package plugins

import (
	"net/rpc"
	"time"

	"github.com/hashicorp/go-plugin"
)

// AlerterPluginName is the go-plugin service name barrelmen must register.
const AlerterPluginName = "alerter"

// Alert is one notification event dispatched to barrelmen (alerting
// plugins). Severity is "info", "warning", or "critical".
type Alert struct {
	ID          string            `json:"id"`
	Event       string            `json:"event"` // e.g. "job.started", "job.failed", "autoscaler.scale-up"
	Severity    string            `json:"severity"`
	Title       string            `json:"title"`
	Body        string            `json:"body"`
	ClusterID   string            `json:"clusterId,omitempty"`
	ClusterName string            `json:"clusterName,omitempty"`
	Domain      string            `json:"domain,omitempty"`
	JobID       string            `json:"jobId,omitempty"`
	Action      string            `json:"action,omitempty"`
	Error       string            `json:"error,omitempty"`
	Timestamp   time.Time         `json:"timestamp"`
	Labels      map[string]string `json:"labels,omitempty"`
}

// Alerter is the contract barrelman (alerting) plugins implement.
// Notify is fire-and-forget from the plugin's point of view: delivery
// retries and routing are the host's job.
type Alerter interface {
	// GetSchema declares the connection fields the plugin needs
	// (e.g. a Telegram bot token + chat ID), rendered by the host UI.
	GetSchema() ([]ConnFieldSchema, error)
	// Init receives the operator-configured connection values for
	// this barrelman (Settings → Barrelmen), keyed by schema key.
	Init(config map[string]string) error
	// Notify delivers one alert through the plugin's channel.
	Notify(alert Alert) error
}

// AlerterPluginMap is the go-plugin plugin set for barrelman binaries.
var AlerterPluginMap = map[string]plugin.Plugin{
	AlerterPluginName: &AlerterPlugin{},
}

// AlerterPlugin adapts an Alerter implementation to go-plugin (server
// side) and dispenses RPCClient proxies (host side).
type AlerterPlugin struct {
	Impl Alerter
}

func (p *AlerterPlugin) Server(*plugin.MuxBroker) (any, error) {
	return &AlerterRPCServer{Impl: p.Impl}, nil
}

func (p *AlerterPlugin) Client(_ *plugin.MuxBroker, c *rpc.Client) (any, error) {
	return &AlerterRPCClient{client: c}, nil
}

type AlerterRPCServer struct {
	Impl Alerter
}

type AlerterRPCClient struct {
	client *rpc.Client
}

var _ Alerter = (*AlerterRPCClient)(nil)

func (c *AlerterRPCClient) GetSchema() ([]ConnFieldSchema, error) {
	return rpcCall[struct{}, []ConnFieldSchema](c.client, "Plugin.GetSchema", struct{}{})
}

func (c *AlerterRPCClient) Init(config map[string]string) error {
	_, err := rpcCall[map[string]string, struct{}](c.client, "Plugin.Init", config)
	return err
}

func (c *AlerterRPCClient) Notify(alert Alert) error {
	_, err := rpcCall[Alert, struct{}](c.client, "Plugin.Notify", alert)
	return err
}

func (s *AlerterRPCServer) GetSchema(_ struct{}, resp *[]ConnFieldSchema) error {
	schema, err := s.Impl.GetSchema()
	if err != nil {
		return err
	}
	*resp = schema
	return nil
}

func (s *AlerterRPCServer) Init(config map[string]string, _ *struct{}) error {
	return s.Impl.Init(config)
}

func (s *AlerterRPCServer) Notify(alert Alert, _ *struct{}) error {
	return s.Impl.Notify(alert)
}
