package drydocks

import "github.com/goharbormaster/harbormaster/internal/model"

var _ model.PluginProvider = (*Drydock)(nil)

type Drydock struct {
	model.Plugin

	// config is the Init-time plugin config (connection + additional
	// + settings); the additional namespace carries operator limits
	// such as maxConcurrentVMOperations.
	config model.PluginConfig
}
