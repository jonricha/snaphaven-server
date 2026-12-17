//go:build darwin

package main

/*
#cgo darwin CFLAGS: -fobjc-arc
#cgo darwin LDFLAGS: -framework Cocoa
#include "macos_ui_darwin.h"
#include <stdlib.h>
*/
import "C"

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"unsafe"

	"github.com/energye/systray"
	qrcode "github.com/skip2/go-qrcode"
)

const (
	MacTabPairing  = 0
	MacTabDevices  = 1
	MacTabStatus   = 2
	MacTabSettings = 3
	MacTabLogs     = 4
)

type macUIDeviceDTO struct {
	SerialNumber string `json:"serial_number"`
	Name         string `json:"name"`
	DeviceModel  string `json:"device_model"`
	PairedAt     string `json:"paired_at"`
	LastSeenAt   string `json:"last_seen_at"`
	Revoked      bool   `json:"revoked"`
}

type macUIStateDTO struct {
	Running            bool             `json:"running"`
	BoundPort          int              `json:"bound_port"`
	GRPCTarget         string           `json:"grpc_target"`
	ServerURL          string           `json:"server_url"`
	CAFingerprint      string           `json:"ca_fingerprint"`
	SyncDirectory      string           `json:"sync_directory"`
	FolderOrganization string           `json:"folder_organization"`
	PreferredPort      string           `json:"preferred_port"`
	AutoStartOnBoot    bool             `json:"auto_start_on_boot"`
	Version            string           `json:"version"`
	IsStorePackage     bool             `json:"is_store_package"`
	StoreName          string           `json:"store_name"`
	UpdateStatusText   string           `json:"update_status_text"`
	ActiveDeviceCount  int              `json:"active_device_count"`
	TotalDeviceCount   int              `json:"total_device_count"`
	Devices            []macUIDeviceDTO `json:"devices"`
}

var (
	macUIMu            sync.RWMutex
	macUIServerMgr     *ServerManager
	macUISetupServer   *SetupServer
	macUIUpdateMgr     *UpdateManager
	macUIStatusCb      func(running bool)
	macUIInitialized   bool
	macUILogStopCh     chan struct{}
)

func InitNativeMacUI(sm *ServerManager, ss *SetupServer, um *UpdateManager, onStatusChanged func(running bool)) {
	macUIMu.Lock()
	macUIServerMgr = sm
	macUISetupServer = ss
	macUIUpdateMgr = um
	macUIStatusCb = onStatusChanged
	alreadyInit := macUIInitialized
	macUIInitialized = true
	macUIMu.Unlock()

	if alreadyInit {
		ShowNativeMacWindow(MacTabPairing)
		return
	}

	C.sh_ui_init_and_show()
	pushNativeMacUIState()
	startNativeMacUILogStream()
}

func ShowNativeMacWindow(tabIndex int) {
	pushNativeMacUIState()
	C.sh_ui_show_tab(C.int(tabIndex))
}

func NotifyNativeMacUIStateChanged() {
	macUIMu.RLock()
	init := macUIInitialized
	macUIMu.RUnlock()
	if !init {
		return
	}
	go pushNativeMacUIState()
}

func ActivateExistingNativeMacInstance() bool {
	C.sh_ui_activate_existing_instance()
	return true
}

func startNativeMacUILogStream() {
	if globalLogHub == nil {
		return
	}
	history := globalLogHub.GetRecentLogs()
	var sb strings.Builder
	for _, entry := range history {
		line := strings.TrimRight(entry.Message, "\r\n")
		sb.WriteString(entry.Timestamp)
		sb.WriteString("  ")
		sb.WriteString(line)
		sb.WriteByte('\n')
	}
	if sb.Len() > 0 {
		cAll := C.CString(sb.String())
		C.sh_ui_set_logs(cAll)
		C.free(unsafe.Pointer(cAll))
	}

	ch := globalLogHub.Subscribe()
	stopCh := make(chan struct{})
	macUIMu.Lock()
	macUILogStopCh = stopCh
	macUIMu.Unlock()

	go func() {
		defer globalLogHub.Unsubscribe(ch)
		for {
			select {
			case <-stopCh:
				return
			case entry, ok := <-ch:
				if !ok {
					return
				}
				line := fmt.Sprintf("%s  %s\n", entry.Timestamp, strings.TrimRight(entry.Message, "\r\n"))
				cLine := C.CString(line)
				C.sh_ui_append_log(cLine)
				C.free(unsafe.Pointer(cLine))
			}
		}
	}()
}

func pushNativeMacUIState() {
	macUIMu.RLock()
	sm := macUIServerMgr
	ss := macUISetupServer
	um := macUIUpdateMgr
	macUIMu.RUnlock()

	if sm == nil {
		return
	}

	state := macUIStateDTO{
		Running:        sm.IsRunning(),
		BoundPort:      sm.BoundPort(),
		Version:        GetFormattedVersion(),
		IsStorePackage: IsStorePackage(),
		StoreName:      GetStoreName(),
		Devices:        []macUIDeviceDTO{},
	}

	if sm.configMgr != nil {
		sm.configMgr.mu.RLock()
		cfg := sm.configMgr.Config
		sm.configMgr.mu.RUnlock()
		state.SyncDirectory = cfg.SyncDirectory
		state.FolderOrganization = NormalizeFolderOrganization(cfg.FolderOrganization)
		state.PreferredPort = cfg.GRPCPort
		state.AutoStartOnBoot = cfg.AutoStartOnBoot
	}

	var pairingJSON string
	if ss != nil {
		ss.mu.Lock()
		state.ServerURL = ss.ServerURL
		state.CAFingerprint = ss.CAFingerprint
		ss.mu.Unlock()
		pairingJSON = ss.GetPairingJSON()

		localIPs := GetLocalIPs()
		hostIP := "127.0.0.1"
		if len(localIPs) > 0 {
			hostIP = localIPs[0]
		}
		state.GRPCTarget = fmt.Sprintf("%s:%d", hostIP, sm.BoundPort())
	}

	if sm.deviceMgr != nil {
		devs := sm.deviceMgr.GetAllDevices()
		state.TotalDeviceCount = len(devs)
		for _, d := range devs {
			if !d.Revoked {
				state.ActiveDeviceCount++
			}
			pairedStr := ""
			if !d.PairedAt.IsZero() {
				pairedStr = d.PairedAt.Local().Format("2006-01-02 15:04")
			}
			lastSeenStr := ""
			if !d.LastSeenAt.IsZero() {
				lastSeenStr = d.LastSeenAt.Local().Format("2006-01-02 15:04")
			}
			model := d.DeviceModel
			if model == "" {
				model = "Mobile Device"
			}
			state.Devices = append(state.Devices, macUIDeviceDTO{
				SerialNumber: d.SerialNumber,
				Name:         d.Name,
				DeviceModel:  model,
				PairedAt:     pairedStr,
				LastSeenAt:   lastSeenStr,
				Revoked:      d.Revoked,
			})
		}
	}

	if state.IsStorePackage {
		state.UpdateStatusText = "Managed by " + state.StoreName
	} else if um != nil {
		st := um.GetStatus()
		if st.LatestVer != "" && (st.State == StateUpdateAvailable || st.State == StateReadyToInstall) {
			state.UpdateStatusText = fmt.Sprintf("Update available: %s", st.LatestVer)
		} else {
			state.UpdateStatusText = "Up to date"
		}
	}

	stateBytes, err := json.Marshal(state)
	if err != nil {
		log.Printf("Warning: failed to marshal macOS UI state: %v", err)
		return
	}

	var qrPNG []byte
	if pairingJSON != "" {
		qrPNG, _ = qrcode.Encode(pairingJSON, qrcode.Medium, 512)
	}

	cJSON := C.CString(string(stateBytes))
	defer C.free(unsafe.Pointer(cJSON))

	var qrPtr unsafe.Pointer
	qrLen := C.int(len(qrPNG))
	if len(qrPNG) > 0 {
		qrPtr = C.CBytes(qrPNG)
		defer C.free(qrPtr)
	}

	C.sh_ui_refresh_state(cJSON, qrPtr, qrLen)
}

func sendSettingsFeedback(msg string, isErr bool) {
	cMsg := C.CString(msg)
	defer C.free(unsafe.Pointer(cMsg))
	flag := C.int(0)
	if isErr {
		flag = 1
	}
	C.sh_ui_show_settings_feedback(cMsg, flag)
}

//export go_sh_request_refresh
func go_sh_request_refresh() {
	go pushNativeMacUIState()
}

//export go_sh_refresh_network
func go_sh_refresh_network() {
	go func() {
		macUIMu.RLock()
		ss := macUISetupServer
		macUIMu.RUnlock()
		if ss != nil {
			ss.RefreshNetwork()
		}
		pushNativeMacUIState()
	}()
}

//export go_sh_toggle_server
func go_sh_toggle_server() {
	go func() {
		macUIMu.RLock()
		sm := macUIServerMgr
		cb := macUIStatusCb
		macUIMu.RUnlock()
		if sm == nil {
			return
		}
		if sm.IsRunning() {
			sm.Stop()
		} else {
			_ = sm.Start()
		}
		if cb != nil {
			cb(sm.IsRunning())
		}
		pushNativeMacUIState()
	}()
}

//export go_sh_restart_server
func go_sh_restart_server() {
	go func() {
		macUIMu.RLock()
		sm := macUIServerMgr
		cb := macUIStatusCb
		macUIMu.RUnlock()
		if sm == nil {
			return
		}
		if err := sm.Restart(); err != nil {
			log.Printf("Error restarting server: %v", err)
		}
		if cb != nil {
			cb(sm.IsRunning())
		}
		pushNativeMacUIState()
	}()
}

//export go_sh_open_photos_folder
func go_sh_open_photos_folder() {
	go func() {
		macUIMu.RLock()
		sm := macUIServerMgr
		macUIMu.RUnlock()
		if sm != nil && sm.configMgr != nil {
			sm.configMgr.mu.RLock()
			dir := sm.configMgr.Config.SyncDirectory
			sm.configMgr.mu.RUnlock()
			_ = OpenFolder(dir)
		}
	}()
}

//export go_sh_pick_sync_folder
func go_sh_pick_sync_folder() {
	go func() {
		macUIMu.RLock()
		sm := macUIServerMgr
		macUIMu.RUnlock()
		if sm == nil || sm.configMgr == nil {
			return
		}
		sm.configMgr.mu.RLock()
		currentDir := sm.configMgr.Config.SyncDirectory
		sm.configMgr.mu.RUnlock()

		selectedPath, bookmarkB64, cancelled, err := PickFolderPlatform(currentDir)
		if err != nil {
			sendSettingsFeedback("Failed to select folder: "+err.Error(), true)
			return
		}
		if cancelled || selectedPath == "" {
			return
		}

		sm.configMgr.mu.RLock()
		newCfg := sm.configMgr.Config
		sm.configMgr.mu.RUnlock()
		newCfg.SyncDirectory = selectedPath
		newCfg.SyncDirectoryBookmark = bookmarkB64

		if err := sm.configMgr.Update(newCfg); err != nil {
			sendSettingsFeedback("Failed to save folder: "+err.Error(), true)
			return
		}
		if err := sm.Restart(); err != nil {
			sendSettingsFeedback("Folder saved, but restart failed: "+err.Error(), true)
		} else {
			sendSettingsFeedback("Sync folder updated and server restarted.", false)
		}
		pushNativeMacUIState()
	}()
}

//export go_sh_save_settings
func go_sh_save_settings(folderOrg *C.char, grpcPort *C.char, autoStart C.int) {
	orgStr := C.GoString(folderOrg)
	portStr := strings.TrimSpace(C.GoString(grpcPort))
	autoBool := autoStart != 0

	go func() {
		macUIMu.RLock()
		sm := macUIServerMgr
		macUIMu.RUnlock()
		if sm == nil || sm.configMgr == nil {
			return
		}

		if portStr == "" {
			portStr = ":50005"
		} else if !strings.HasPrefix(portStr, ":") {
			portStr = ":" + portStr
		}

		sm.configMgr.mu.RLock()
		newCfg := sm.configMgr.Config
		oldPort := newCfg.GRPCPort
		oldOrg := newCfg.FolderOrganization
		sm.configMgr.mu.RUnlock()

		newCfg.FolderOrganization = NormalizeFolderOrganization(orgStr)
		newCfg.GRPCPort = portStr
		newCfg.AutoStartOnBoot = autoBool

		if err := sm.configMgr.Update(newCfg); err != nil {
			sendSettingsFeedback("Failed to save settings: "+err.Error(), true)
			return
		}
		if err := SetAutoStartConfig(newCfg.AutoStartOnBoot); err != nil {
			log.Printf("⚠️ Failed to set autostart config: %v", err)
			sendSettingsFeedback("Saved, but Launch at Login returned: "+err.Error(), true)
			pushNativeMacUIState()
			return
		}

		if oldPort != newCfg.GRPCPort || oldOrg != newCfg.FolderOrganization {
			if err := sm.Restart(); err != nil {
				sendSettingsFeedback("Saved, but server restart failed: "+err.Error(), true)
				pushNativeMacUIState()
				return
			}
			sendSettingsFeedback("Settings saved and server restarted.", false)
		} else {
			sendSettingsFeedback("Settings saved.", false)
		}
		pushNativeMacUIState()
	}()
}

//export go_sh_rename_device
func go_sh_rename_device(serial *C.char, newName *C.char) {
	s := C.GoString(serial)
	n := strings.TrimSpace(C.GoString(newName))
	if s == "" || n == "" {
		return
	}
	go func() {
		macUIMu.RLock()
		sm := macUIServerMgr
		macUIMu.RUnlock()
		if sm != nil && sm.deviceMgr != nil {
			sm.deviceMgr.RenameDevice(s, n)
			LogEvent(fmt.Sprintf("✏️ Renamed device %s to %s", s, n))
		}
		pushNativeMacUIState()
	}()
}

//export go_sh_toggle_revoke_device
func go_sh_toggle_revoke_device(serial *C.char, revoke C.int) {
	s := C.GoString(serial)
	rev := revoke != 0
	if s == "" {
		return
	}
	go func() {
		macUIMu.RLock()
		sm := macUIServerMgr
		macUIMu.RUnlock()
		if sm != nil && sm.deviceMgr != nil {
			if rev {
				sm.deviceMgr.RevokeDevice(s)
				LogEvent(fmt.Sprintf("⛔ Revoked access for device %s", s))
			} else {
				sm.deviceMgr.UnrevokeDevice(s)
				LogEvent(fmt.Sprintf("✅ Restored access for device %s", s))
			}
		}
		pushNativeMacUIState()
	}()
}

//export go_sh_delete_device
func go_sh_delete_device(serial *C.char) {
	s := C.GoString(serial)
	if s == "" {
		return
	}
	go func() {
		macUIMu.RLock()
		sm := macUIServerMgr
		macUIMu.RUnlock()
		if sm != nil && sm.deviceMgr != nil {
			sm.deviceMgr.DeleteDevice(s)
			LogEvent(fmt.Sprintf("🗑️ Removed device record %s", s))
		}
		pushNativeMacUIState()
	}()
}

//export go_sh_show_about
func go_sh_show_about() {
	go ShowAboutDialog(GetVersion(), GetCommit(), GetBuildTime())
}

//export go_sh_quit_app
func go_sh_quit_app() {
	go func() {
		log.Printf("Quit requested from macOS menu.")
		systray.Quit()
	}()
}
