package plugins

import (
	"net/rpc"
	"strings"

	"github.com/hashicorp/go-plugin"
)

// DrydockPluginName is the go-plugin service name drydocks must register.
const DrydockPluginName = "drydock"

// Handshake is the go-plugin handshake configuration every drydock
// plugin must serve with (both sides must agree on all fields).
var Handshake = plugin.HandshakeConfig{
	ProtocolVersion:  1,
	MagicCookieKey:   "HARBORMASTER_PLUGIN",
	MagicCookieValue: "HARBORMASTER_v1",
}

// PluginMap is the go-plugin plugin set for the host side.
var PluginMap = map[string]plugin.Plugin{
	DrydockPluginName: &DrydockPlugin{},
}

// DrydockPlugin adapts a PluginProvider implementation to go-plugin
// (server side) and dispenses RPCClient proxies (host side).
type DrydockPlugin struct {
	Impl PluginProvider
}

func (p *DrydockPlugin) Server(*plugin.MuxBroker) (any, error) {
	return &RPCServer{Impl: p.Impl}, nil
}

func (p *DrydockPlugin) Client(_ *plugin.MuxBroker, c *rpc.Client) (any, error) {
	return &RPCClient{client: c}, nil
}

type RPCServer struct {
	Impl PluginProvider
}

type RPCClient struct {
	client *rpc.Client
}

var _ PluginProvider = (*RPCClient)(nil)

func (c *RPCClient) Init(config PluginConfig) error {
	_, err := rpcCall[InitArgs, struct{}](c.client, "Plugin.Init", InitArgs{Config: config})
	return err
}

func (c *RPCClient) CreateVM(args CreateVMArgs) error {
	_, err := rpcCall[CreateVMArgs, struct{}](c.client, "Plugin.CreateVM", args)
	return err
}

func (c *RPCClient) DeleteVM(args DeleteVMArgs) error {
	_, err := rpcCall[DeleteVMArgs, struct{}](c.client, "Plugin.DeleteVM", args)
	return err
}

func (c *RPCClient) GetVMIP(args VMArgs) (string, error) {
	return rpcCall[VMArgs, string](c.client, "Plugin.GetVMIP", args)
}

func (c *RPCClient) GetConnectionSchema() ([]ConnFieldSchema, error) {
	return rpcCall[struct{}, []ConnFieldSchema](c.client, "Plugin.GetConnectionSchema", struct{}{})
}

func (c *RPCClient) GetAdditionalSchema() ([]AdditionalFieldSchema, error) {
	return rpcCall[struct{}, []AdditionalFieldSchema](c.client, "Plugin.GetAdditionalSchema", struct{}{})
}

// GetSettingsSchema degrades gracefully for plugin binaries built
// against an older SDK (before plugin settings existed): the RPC
// server reports the missing method, which we treat as "no settings".
func (c *RPCClient) GetSettingsSchema() ([]SettingsFieldSchema, error) {
	schema, err := rpcCall[struct{}, []SettingsFieldSchema](c.client, "Plugin.GetSettingsSchema", struct{}{})
	if err != nil && strings.Contains(err.Error(), "can't find") {
		return nil, nil
	}
	return schema, err
}

// GetPerNodeSchema degrades gracefully for plugin binaries built
// against an older SDK (before per-node schemas existed).
func (c *RPCClient) GetPerNodeSchema() ([]PerNodeFieldSchema, error) {
	schema, err := rpcCall[struct{}, []PerNodeFieldSchema](c.client, "Plugin.GetPerNodeSchema", struct{}{})
	if err != nil && strings.Contains(err.Error(), "can't find") {
		return nil, nil
	}
	return schema, err
}

func (c *RPCClient) StartVM(args VMArgs) error {
	_, err := rpcCall[VMArgs, struct{}](c.client, "Plugin.StartVM", args)
	return err
}

func (c *RPCClient) StopVM(args VMArgs) error {
	_, err := rpcCall[VMArgs, struct{}](c.client, "Plugin.StopVM", args)
	return err
}

func (c *RPCClient) GetVMPowerState(args VMArgs) (PowerState, error) {
	return rpcCall[VMArgs, PowerState](c.client, "Plugin.GetVMPowerState", args)
}

func rpcCall[Req, Resp any](client *rpc.Client, method string, req Req) (Resp, error) {
	var resp Resp
	err := client.Call(method, req, &resp)
	return resp, err
}

func (s *RPCServer) Init(args InitArgs, _ *struct{}) error {
	return s.Impl.Init(args.Config)
}

func (s *RPCServer) CreateVM(args CreateVMArgs, _ *struct{}) error {
	return s.Impl.CreateVM(args)
}

func (s *RPCServer) DeleteVM(args DeleteVMArgs, _ *struct{}) error {
	return s.Impl.DeleteVM(args)
}

func (s *RPCServer) GetVMIP(args VMArgs, resp *string) error {
	ip, err := s.Impl.GetVMIP(args)
	if err != nil {
		return err
	}
	*resp = ip
	return nil
}

func (s *RPCServer) GetConnectionSchema(_ struct{}, resp *[]ConnFieldSchema) error {
	schema, err := s.Impl.GetConnectionSchema()
	if err != nil {
		return err
	}
	*resp = schema
	return nil
}

func (s *RPCServer) GetAdditionalSchema(_ struct{}, resp *[]AdditionalFieldSchema) error {
	schema, err := s.Impl.GetAdditionalSchema()
	if err != nil {
		return err
	}
	*resp = schema
	return nil
}

func (s *RPCServer) GetSettingsSchema(_ struct{}, resp *[]SettingsFieldSchema) error {
	schema, err := s.Impl.GetSettingsSchema()
	if err != nil {
		return err
	}
	*resp = schema
	return nil
}

func (s *RPCServer) GetPerNodeSchema(_ struct{}, resp *[]PerNodeFieldSchema) error {
	schema, err := s.Impl.GetPerNodeSchema()
	if err != nil {
		return err
	}
	*resp = schema
	return nil
}

func (s *RPCServer) StartVM(args VMArgs, _ *struct{}) error {
	return s.Impl.StartVM(args)
}

func (s *RPCServer) StopVM(args VMArgs, _ *struct{}) error {
	return s.Impl.StopVM(args)
}

func (s *RPCServer) GetVMPowerState(args VMArgs, resp *PowerState) error {
	state, err := s.Impl.GetVMPowerState(args)
	if err != nil {
		return err
	}
	*resp = state
	return nil
}
