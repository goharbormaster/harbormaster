# ssh

`github.com/goharbormaster/harbormaster/internal/ssh`

SSH client primitives for provisioning: connection config (user/password/key, per-cluster insecure-hostkey override), remote command execution with tail-capped, secret-redacted output, and host-key handling — trust-on-first-use recording into a real `known_hosts` (0700 dir / 0600 file) with fail-closed verification afterwards.

## Exported API

**Types:** `SSHConfig`

**Functions:** `SetInsecureHostKey`, `WaitForSSH`, `RunSSH`, `RunSSHContext`

**Methods:** `Write`, `Len`, `String`, `LogValue`

## Notes

- Used by the provisioner and bare-metal join/clean flows; never logs credentials.
