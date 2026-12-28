package model

// The plugin SDK contract lives in pkg/plugins (public SDK for
// third-party plugin authors). These aliases keep the internal import
// path working with identical types while external plugins import
// github.com/goharbormaster/harbormaster/pkg/plugins directly.
import (
	pkgplugins "github.com/goharbormaster/harbormaster/pkg/plugins"
)

type (
	PowerState            = pkgplugins.PowerState
	ConnFieldSchema       = pkgplugins.ConnFieldSchema
	AdditionalFieldSchema = pkgplugins.AdditionalFieldSchema
	PerNodeFieldSchema    = pkgplugins.PerNodeFieldSchema
	SettingsFieldSchema   = pkgplugins.SettingsFieldSchema
	PluginProvider        = pkgplugins.PluginProvider
	Plugin                = pkgplugins.Plugin
	PluginConfig          = pkgplugins.PluginConfig
	InitArgs              = pkgplugins.InitArgs
	VMArgs                = pkgplugins.VMArgs
	CreateVMArgs          = pkgplugins.CreateVMArgs
	GPUConfig             = pkgplugins.GPUConfig
	Disk                  = pkgplugins.Disk
	Network               = pkgplugins.Network
	DeleteVMArgs          = pkgplugins.DeleteVMArgs

	// RPC transport (formerly plugin_rpc.go, now in pkg/plugins).
	DrydockPlugin = pkgplugins.DrydockPlugin
	RPCServer     = pkgplugins.RPCServer
	RPCClient     = pkgplugins.RPCClient

	// Alerter transport (barrelman alerting plugins, see pkg/plugins).
	Alerter       = pkgplugins.Alerter
	Alert         = pkgplugins.Alert
	AlerterPlugin = pkgplugins.AlerterPlugin
)

const (
	PowerStateOn      = pkgplugins.PowerStateOn
	PowerStateOff     = pkgplugins.PowerStateOff
	PowerStateUnknown = pkgplugins.PowerStateUnknown

	// GPU vendors recorded on GPUConfig.Vendor.
	GPUVendorNvidia = pkgplugins.GPUVendorNvidia
	GPUVendorAMD    = pkgplugins.GPUVendorAMD
	GPUVendorIntel  = pkgplugins.GPUVendorIntel
	GPUVendorOther  = pkgplugins.GPUVendorOther

	// Per-node schema targets (see pkg/plugins.PerNodeFieldSchema).
	PerNodeTargetNetwork = pkgplugins.PerNodeTargetNetwork
	PerNodeTargetDisk    = pkgplugins.PerNodeTargetDisk
	PerNodeTargetGPU     = pkgplugins.PerNodeTargetGPU

	// Disk layout/manager constants (see pkg/plugins.Disk).
	DiskLayoutDefault = pkgplugins.DiskLayoutDefault
	DiskLayoutCustom  = pkgplugins.DiskLayoutCustom
	DiskManagerLVM    = pkgplugins.DiskManagerLVM
	DiskManagerParted = pkgplugins.DiskManagerParted

	// DrydockPluginName is the go-plugin service name drydocks must register.
	DrydockPluginName = pkgplugins.DrydockPluginName

	// AlerterPluginName is the go-plugin service name barrelmen must register.
	AlerterPluginName = pkgplugins.AlerterPluginName

	// Plugin binary filename extensions (see pkg/plugins).
	DrydockBinaryExt   = pkgplugins.DrydockBinaryExt
	BarrelmanBinaryExt = pkgplugins.BarrelmanBinaryExt
)

// Handshake and PluginMap are shared with pkg/plugins (same values/maps).
var (
	Handshake        = pkgplugins.Handshake
	PluginMap        = pkgplugins.PluginMap
	AlerterPluginMap = pkgplugins.AlerterPluginMap
)
