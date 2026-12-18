package model

import "time"

// ClusterBlueprint is a saved, reusable cluster specification: the
// create-cluster inputs (platform, plugin connection, cluster config)
// plus an optional app set. It is not a live cluster - instantiating a
// blueprint prefills the create form.
//
// Secrets are references only: a blueprint never stores plaintext SSH
// passwords/keys or tokens, just Quartermaster IDs or empty fields to
// fill at create time.
type ClusterBlueprint struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Platform    string         `json:"platform,omitempty"`
	PluginConn  PluginConfig   `json:"pluginConn,omitempty"`
	Cluster     ClusterConfig  `json:"cluster"`
	Apps        []AppBlueprint `json:"apps,omitempty"`
	// BuiltIn marks starter blueprints shipped with HarborMaster:
	// usable and exportable, but not editable or deletable (save a
	// copy instead).
	BuiltIn   bool      `json:"builtIn,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// AppBlueprint is one catalog app saved in a blueprint: the app ID plus
// the field values and values override entered at install time.
type AppBlueprint struct {
	AppID      string            `json:"appId"`
	Fields     map[string]string `json:"fields,omitempty"`
	ValuesYAML string            `json:"valuesYaml,omitempty"`
}
