// Package plugins is the public SDK contract for HarborMaster
// plugins. It lives in pkg/ (not internal/) so third-party plugins
// in separate Go modules can import it. Two plugin families share
// this SDK:
//
//   - Drydocks (infrastructure provisioners): implement
//     PluginProvider, serve it via DrydockPlugin + Handshake
//     (see drydock.go, rpc.go) — schema.go declares their fields.
//   - Barrelmen (alerting plugins): implement Alerter, serve it via
//     AlerterPlugin + Handshake (see alerter.go).
//
// Build a standalone binary from either contract and drop it under
// <data-dir>/plugins/<family>/<os>/<arch>/<name>.hdp (drydocks) or
// <name>.hbp (barrelmen).
//
// Wire compatibility note: the net/rpc transport (see rpc.go and
// alerter.go) encodes these structs by field name, so moving types
// between files/packages does not break existing plugin binaries
// compiled against the old location as long as the handshake
// protocol version is unchanged.
package plugins

// Plugin binary filename extensions. Drydock binaries use ".hdp"
// (HarborMaster Drydock Plugin), barrelman binaries ".hbp"
// (HarborMaster Barrelman Plugin).
const (
	DrydockBinaryExt   = ".hdp"
	BarrelmanBinaryExt = ".hbp"
)
