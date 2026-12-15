package plugins

import (
	"encoding/json"
	"net"
	"net/rpc"
	"reflect"
	"testing"
)

// External plugin authors import this package directly; keep the public
// contract exercised here (not only through the internal/model aliases).
func TestPluginConfigStructuredRoundTrip(t *testing.T) {
	want := PluginConfig{
		Conn:       map[string]string{"baseURL": "https://hypervisor.local:8006", "token": "t"},
		Additional: map[string]string{"controllerType": "pvscsi"},
		Settings:   map[string]string{"operationTimeoutSeconds": "300"},
	}
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var got PluginConfig
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round-trip mismatch:\n got %+v\nwant %+v", got, want)
	}
}

// legacyPluginService mimics a pre-settings plugin binary: it exports
// every historical RPC method except GetSettingsSchema.
type legacyPluginService struct{}

func (legacyPluginService) Init(InitArgs, *struct{}) error { return nil }
func (legacyPluginService) GetConnectionSchema(struct{}, *[]ConnFieldSchema) error {
	return nil
}
func (legacyPluginService) GetAdditionalSchema(struct{}, *[]AdditionalFieldSchema) error {
	return nil
}

func TestRPCClientSettingsSchemaDegradesForLegacyPlugin(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	server := rpc.NewServer()
	if err := server.RegisterName("Plugin", legacyPluginService{}); err != nil {
		t.Fatal(err)
	}
	go server.ServeConn(serverConn)
	defer clientConn.Close()

	rpcClient := rpc.NewClient(clientConn)
	client := &RPCClient{client: rpcClient}
	schema, err := client.GetSettingsSchema()
	if err != nil {
		t.Fatalf("legacy plugin (no GetSettingsSchema method) must degrade to empty schema, got error: %v", err)
	}
	if len(schema) != 0 {
		t.Errorf("legacy plugin schema = %v, want empty", schema)
	}
	// Sanity: a method that does exist still round-trips.
	if _, err := client.GetConnectionSchema(); err != nil {
		t.Errorf("existing method should work: %v", err)
	}
}

func TestHandshakeAndPluginMap(t *testing.T) {
	if Handshake.MagicCookieKey == "" || Handshake.MagicCookieValue == "" {
		t.Error("handshake cookie must be set")
	}
	if _, ok := PluginMap[DrydockPluginName]; !ok {
		t.Errorf("PluginMap must register %q", DrydockPluginName)
	}
	if _, ok := PluginMap[DrydockPluginName].(*DrydockPlugin); !ok {
		t.Errorf("PluginMap[%q] must be *DrydockPlugin", DrydockPluginName)
	}
}
