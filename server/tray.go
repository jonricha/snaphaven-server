package main

import (
	_ "embed"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/energye/systray"
)

//go:embed icon.ico
var trayIconBytes []byte

//go:embed tray_template.png
var macTrayTemplateBytes []byte

type TrayApp struct {
	serverMgr   *ServerManager
	setupServer *SetupServer
	updater     *UpdateManager
}

func NewTrayApp(sm *ServerManager, ss *SetupServer, um *UpdateManager) *TrayApp {
	return &TrayApp{
		serverMgr:   sm,
		setupServer: ss,
		updater:     um,
	}
}

func (t *TrayApp) Run() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Notice: System tray unavailable (%v). Running as background daemon.", r)
			if t.setupServer != nil {
				PrintTerminalQRCode(t.setupServer.GetPairingJSON(), t.setupServer.ServerURL, t.setupServer.CAFingerprint)
			}
			select {}
		}
	}()
	systray.Run(t.onReady, t.onExit)
}

func (t *TrayApp) onReady() {
	ts := GetTrayStrings()
	if runtime.GOOS == "darwin" {
		systray.SetTitle("")
	} else {
		systray.SetTitle("SnapHaven")
	}
	systray.SetTooltip("SnapHaven Server " + GetFormattedVersion())

	// Set system tray icon (monochrome template PNG on macOS; embedded icon.ico on Windows/Linux)
	if runtime.GOOS == "darwin" {
		systray.SetTemplateIcon(macTrayTemplateBytes, trayIconBytes)
	} else {
		systray.SetIcon(trayIconBytes)
	}

	mStatus := systray.AddMenuItem(ts.StatusRunning, "Server Status")
	mStatus.Disable()

	mQR := systray.AddMenuItem(ts.ShowQRCode, ts.ShowQRTooltip)
	dashTitle := ts.OpenDashboard
	dashTooltip := ts.DashTooltip
	if runtime.GOOS == "darwin" {
		dashTitle = "Open SnapHaven Window"
		dashTooltip = "Show the SnapHaven Server window"
	}
	mDashboard := systray.AddMenuItem(dashTitle, dashTooltip)
	mPhotos := systray.AddMenuItem(ts.OpenPhotosFolder, ts.PhotosFolderTooltip)
	mSettings := systray.AddMenuItem(ts.Settings, ts.SettingsTooltip)
	mLogs := systray.AddMenuItem(ts.ViewLogs, ts.LogsTooltip)
	var mCheckUpdate *systray.MenuItem
	if IsStorePackage() {
		storeName := GetStoreName()
		mStoreUpdate := systray.AddMenuItem("Updates: Managed by "+storeName, "Updates are installed automatically by the "+storeName)
		mStoreUpdate.Disable()
	} else {
		mCheckUpdate = systray.AddMenuItem(ts.CheckUpdates, ts.UpdatesTooltip)
	}
	mAbout := systray.AddMenuItem(ts.About, ts.AboutTooltip)

	systray.AddSeparator()
	mToggle := systray.AddMenuItem(ts.PauseServer, "Toggle gRPC sync server")
	mQuit := systray.AddMenuItem(ts.Quit, ts.QuitTooltip)

	// Attach the menu to NSStatusItem on macOS (no-op on Windows/Linux).
	systray.CreateMenu()

	if runtime.GOOS == "darwin" {
		InitNativeMacUI(t.serverMgr, t.setupServer, t.updater, func(running bool) {
			if running {
				mStatus.SetTitle(ts.StatusRunning)
				mToggle.SetTitle(ts.PauseServer)
			} else {
				mStatus.SetTitle(ts.StatusStopped)
				mToggle.SetTitle(ts.StartServer)
			}
		})
	}

	if t.updater != nil && mCheckUpdate != nil {
		t.updater.SetUpdateCallback(func(info *UpdateInfo) {
			mCheckUpdate.SetTitle(fmt.Sprintf(ts.InstallUpdate, info.Version))
		})
	}

	mQR.Click(func() {
		if runtime.GOOS == "darwin" {
			ShowNativeMacWindow(MacTabPairing)
			return
		}
		OpenBrowser(t.setupServer.ServerURL + "/#pairing")
	})

	mDashboard.Click(func() {
		if runtime.GOOS == "darwin" {
			ShowNativeMacWindow(MacTabStatus)
			return
		}
		OpenBrowser(t.setupServer.ServerURL + "/")
	})

	mPhotos.Click(func() {
		if t.serverMgr != nil && t.serverMgr.configMgr != nil {
			_ = OpenFolder(t.serverMgr.configMgr.Config.SyncDirectory)
		} else if t.setupServer != nil && t.setupServer.ConfigManager != nil {
			_ = OpenFolder(t.setupServer.ConfigManager.Config.SyncDirectory)
		}
	})

	mSettings.Click(func() {
		if runtime.GOOS == "darwin" {
			ShowNativeMacWindow(MacTabSettings)
			return
		}
		OpenBrowser(t.setupServer.ServerURL + "/#settings")
	})

	mLogs.Click(func() {
		if runtime.GOOS == "darwin" {
			ShowNativeMacWindow(MacTabLogs)
			return
		}
		OpenBrowser(t.setupServer.ServerURL + "/#logs")
	})

	if mCheckUpdate != nil {
		mCheckUpdate.Click(func() {
			if t.updater != nil {
				st := t.updater.GetStatus()
				if st.State == StateUpdateAvailable || st.State == StateReadyToInstall {
					LogEvent("🚀 User initiated update from System Tray menu...")
					go func() {
						if st.State == StateUpdateAvailable {
							err := t.updater.DownloadUpdate()
							if err != nil {
								return
							}
						}
						t.updater.ApplyUpdate()
					}()
					return
				}
			}

			if runtime.GOOS == "darwin" {
				ShowNativeMacWindow(MacTabStatus)
			} else if t.setupServer != nil {
				OpenBrowser(t.setupServer.ServerURL + "/#settings")
			}
			if t.updater != nil {
				go t.updater.CheckForUpdates()
			}
		})
	}

	mAbout.Click(func() {
		go ShowAboutDialog(GetVersion(), GetCommit(), GetBuildTime())
		if runtime.GOOS != "darwin" && t.setupServer != nil {
			OpenBrowser(t.setupServer.ServerURL + "/#about")
		}
	})

	mToggle.Click(func() {
		if t.serverMgr.IsRunning() {
			t.serverMgr.Stop()
			mStatus.SetTitle(ts.StatusStopped)
			mToggle.SetTitle(ts.StartServer)
		} else {
			if err := t.serverMgr.Start(); err == nil {
				mStatus.SetTitle(ts.StatusRunning)
				mToggle.SetTitle(ts.PauseServer)
			}
		}
		NotifyNativeMacUIStateChanged()
	})

	mQuit.Click(func() {
		log.Printf("Quit requested from System Tray.")
		systray.Quit()
	})
}

func (t *TrayApp) onExit() {
	if urlFile := GetActiveURLFilePath(); urlFile != "" {
		_ = os.Remove(urlFile)
		qrFile := filepath.Join(filepath.Dir(urlFile), "snaphaven.qr")
		_ = os.Remove(qrFile)
	}
	t.serverMgr.Shutdown()
	log.Printf("SnapHaven Server safely exited.")
	os.Exit(0)
}
