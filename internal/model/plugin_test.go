package model

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestPluginConfigMarshalKeepsNamespacesSeparate(t *testing.T) {
	cfg := PluginConfig{
		Conn:       map[string]string{"baseURL": "http://127.0.0.1:8697", "shared": "conn-value"},
		Additional: map[string]string{"disksControllerType": "pvscsi", "shared": "additional-value"},
	}

	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var decoded struct {
		Conn       map[string]string `json:"conn"`
		Additional map[string]string `json:"additional"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal structured: %v", err)
	}
	if decoded.Conn["shared"] != "conn-value" || decoded.Additional["shared"] != "additional-value" {
		t.Errorf("namespaces conflated in %s", data)
	}
	if decoded.Additional["disksControllerType"] != "pvscsi" {
		t.Errorf("additional key lost in %s", data)
	}
}

func TestPluginConfigRoundTrip(t *testing.T) {
	want := PluginConfig{
		Conn:       map[string]string{"baseURL": "http://127.0.0.1:8697", "username": "u", "password": "p"},
		Additional: map[string]string{"disksControllerType": "buslogic"},
	}
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var got PluginConfig
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round-trip mismatch:\n got %+v\nwant %+v", got, want)
	}
}

func TestPluginConfigUnmarshalStructured(t *testing.T) {
	var got PluginConfig
	err := json.Unmarshal([]byte(`{"conn":{"baseURL":"http://x"},"additional":{"disksControllerType":"pvscsi"}}`), &got)
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Conn["baseURL"] != "http://x" {
		t.Errorf("conn not parsed: %+v", got)
	}
	if got.Additional["disksControllerType"] != "pvscsi" {
		t.Errorf("additional not parsed: %+v", got)
	}
}

func TestPluginConfigUnmarshalLegacyFlat(t *testing.T) {
	var got PluginConfig
	err := json.Unmarshal([]byte(`{"baseURL":"http://x","password":"p"}`), &got)
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Conn["baseURL"] != "http://x" || got.Conn["password"] != "p" {
		t.Errorf("legacy flat keys not treated as conn: %+v", got)
	}
	if len(got.Additional) != 0 {
		t.Errorf("legacy flat must not invent additional keys: %+v", got)
	}
}

func TestPluginConfigUnmarshalEmptyAndNull(t *testing.T) {
	for _, in := range []string{`{}`, `null`} {
		var got PluginConfig
		if err := json.Unmarshal([]byte(in), &got); err != nil {
			t.Fatalf("unmarshal %s: %v", in, err)
		}
		if len(got.Conn) != 0 || len(got.Additional) != 0 {
			t.Errorf("unmarshal %s: want empty, got %+v", in, got)
		}
	}
}
