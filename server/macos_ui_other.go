//go:build !darwin

package main

const (
	MacTabPairing  = 0
	MacTabDevices  = 1
	MacTabStatus   = 2
	MacTabSettings = 3
	MacTabLogs     = 4
)

func InitNativeMacUI(sm *ServerManager, ss *SetupServer, um *UpdateManager, onStatusChanged func(running bool)) {
	// No-op on non-macOS platforms
}

func ShowNativeMacWindow(tabIndex int) {
	// No-op on non-macOS platforms
}

func NotifyNativeMacUIStateChanged() {
	// No-op on non-macOS platforms
}

func ActivateExistingNativeMacInstance() bool {
	return false
}
