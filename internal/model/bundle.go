package model

// BundleApp is one app entry in a bundle. ID may be an alternative group
// ("gitlab|gitea"): the first installed or available alternative wins.
type BundleApp struct {
	ID    string `json:"id" yaml:"id"`
	Order int    `json:"order" yaml:"order"`
}

// AppBundle is a named, ordered set of apps installed together. Extends
// pulls another bundle's apps in first (their order is offset so the
// extending bundle always continues after them).
type AppBundle struct {
	ID          string      `json:"id" yaml:"id"`
	Name        string      `json:"name" yaml:"name"`
	Version     string      `json:"version,omitempty" yaml:"version,omitempty"`
	Description string      `json:"description,omitempty" yaml:"description,omitempty"`
	// Icon is a Lucide icon name (kebab-case, e.g. "database") rendered in
	// the bundle card tile. Empty or unknown names fall back to "layers".
	Icon        string      `json:"icon,omitempty" yaml:"icon,omitempty"`
	Extends     []string    `json:"extends,omitempty" yaml:"extends,omitempty"`
	Apps        []BundleApp `json:"apps" yaml:"apps"`
	Readme      string      `json:"readme,omitempty" yaml:"readme,omitempty"`
	// Source is set at load time (builtin | uploaded | repository), never stored.
	Source string `json:"source,omitempty" yaml:"-"`
}
