package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type PairingPayload struct {
	IP            string `json:"ip"`
	Port          int    `json:"port"`
	Token         string `json:"token"`
	CAFingerprint string `json:"ca_fingerprint"`
}

type PairRequest struct {
	Token         string `json:"token"`
	CSR           string `json:"csr"`
	DeviceName    string `json:"device_name,omitempty"`
	DeviceModel   string `json:"device_model,omitempty"`
	ClientVersion string `json:"client_version,omitempty"`
}

type PairResponse struct {
	Success     bool   `json:"success"`
	Certificate string `json:"certificate,omitempty"`
	CACert      string `json:"ca_cert,omitempty"`
	Error       string `json:"error,omitempty"`
}

func GenerateToken() (string, error) {
	b := make([]byte, 16)
	_, err := rand.Read(b)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func GetLocalIPs() []string {
	var homeLANIPs []string
	var physicalIPs []string
	var fallbackIPs []string

	ifaces, err := net.Interfaces()
	if err != nil {
		return physicalIPs
	}

	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}

		nameLower := strings.ToLower(iface.Name)
		isVirtualOrVPN := iface.Flags&net.FlagPointToPoint != 0 ||
			strings.Contains(nameLower, "vpn") ||
			strings.Contains(nameLower, "tun") ||
			strings.Contains(nameLower, "tap") ||
			strings.Contains(nameLower, "wireguard") ||
			strings.Contains(nameLower, "wg") ||
			strings.Contains(nameLower, "tailscale") ||
			strings.Contains(nameLower, "zerotier") ||
			strings.Contains(nameLower, "cisco") ||
			strings.Contains(nameLower, "globalprotect") ||
			strings.Contains(nameLower, "vbox") ||
			strings.Contains(nameLower, "vmnet") ||
			strings.Contains(nameLower, "hyper-v") ||
			strings.Contains(nameLower, "vethernet") ||
			strings.Contains(nameLower, "wsl") ||
			strings.Contains(nameLower, "virtual") ||
			strings.Contains(nameLower, "pseudo") ||
			strings.Contains(nameLower, "bridge") ||
			strings.Contains(nameLower, "forti") ||
			strings.Contains(nameLower, "pulse") ||
			strings.Contains(nameLower, "secu") ||
			strings.Contains(nameLower, "openvpn")

		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}

		for _, addr := range addrs {
			if ipnet, ok := addr.(*net.IPNet); ok && !ipnet.IP.IsLoopback() {
				if ipnet.IP.To4() != nil {
					ipStr := ipnet.IP.String()
					if isVirtualOrVPN {
						fallbackIPs = append(fallbackIPs, ipStr)
					} else if strings.HasPrefix(ipStr, "192.168.") {
						homeLANIPs = append(homeLANIPs, ipStr)
					} else {
						physicalIPs = append(physicalIPs, ipStr)
					}
				}
			}
		}
	}

	result := append(homeLANIPs, physicalIPs...)
	return append(result, fallbackIPs...)
}

func GetPrimarySubnet() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}

	var fallbackSubnet string

	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}

		nameLower := strings.ToLower(iface.Name)
		isVirtualOrVPN := iface.Flags&net.FlagPointToPoint != 0 ||
			strings.Contains(nameLower, "vpn") ||
			strings.Contains(nameLower, "tun") ||
			strings.Contains(nameLower, "tap") ||
			strings.Contains(nameLower, "wireguard") ||
			strings.Contains(nameLower, "wg") ||
			strings.Contains(nameLower, "tailscale") ||
			strings.Contains(nameLower, "zerotier") ||
			strings.Contains(nameLower, "cisco") ||
			strings.Contains(nameLower, "globalprotect") ||
			strings.Contains(nameLower, "vbox") ||
			strings.Contains(nameLower, "vmnet") ||
			strings.Contains(nameLower, "hyper-v") ||
			strings.Contains(nameLower, "wsl")

		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}

		for _, addr := range addrs {
			if ipnet, ok := addr.(*net.IPNet); ok && !ipnet.IP.IsLoopback() {
				if ipnet.IP.To4() != nil {
					mask := ipnet.Mask
					netIP := ipnet.IP.Mask(mask)
					ones, _ := mask.Size()
					cidr := fmt.Sprintf("%s/%d", netIP.String(), ones)

					if !isVirtualOrVPN {
						return cidr
					} else if fallbackSubnet == "" {
						fallbackSubnet = cidr
					}
				}
			}
		}
	}

	return fallbackSubnet
}

type SetupServer struct {
	PairingToken  string
	GRPCAddress   string
	CAFingerprint string
	CertManager   *CertManager
	DeviceManager *DeviceManager
	ConfigManager *ConfigManager
	ServerManager *ServerManager
	UpdateManager *UpdateManager
	HTTPListener  net.Listener
	ServerURL     string
	UnifiedPort   int

	mu            sync.Mutex
	httpServer    *http.Server
	pairedDevices map[string]bool
}

func NewSetupServer(listener net.Listener, boundPort int, cm *CertManager, dm *DeviceManager, cfgMgr *ConfigManager, srvMgr *ServerManager, um *UpdateManager) (*SetupServer, error) {
	token, err := GenerateToken()
	if err != nil {
		return nil, fmt.Errorf("failed to generate pairing token: %w", err)
	}

	if listener == nil {
		var err error
		listener, err = net.Listen("tcp", "0.0.0.0:0")
		if err != nil {
			return nil, fmt.Errorf("failed to start web setup listener: %w", err)
		}
		boundPort = listener.Addr().(*net.TCPAddr).Port
	}

	s := &SetupServer{
		PairingToken:  token,
		GRPCAddress:   fmt.Sprintf(":%d", boundPort),
		CAFingerprint: cm.CAFingerprint,
		CertManager:   cm,
		DeviceManager: dm,
		ConfigManager: cfgMgr,
		ServerManager: srvMgr,
		UpdateManager: um,
		HTTPListener:  listener,
		UnifiedPort:   boundPort,
		pairedDevices: make(map[string]bool),
	}

	localIPs := GetLocalIPs()
	hostIP := "localhost"
	if len(localIPs) > 0 {
		hostIP = localIPs[0]
	}
	s.ServerURL = fmt.Sprintf("http://%s:%d", hostIP, boundPort)

	return s, nil
}

func (s *SetupServer) RefreshNetwork() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	localIPs := GetLocalIPs()
	hostIP := "localhost"
	if len(localIPs) > 0 {
		hostIP = localIPs[0]
	}
	s.ServerURL = fmt.Sprintf("http://%s:%d", hostIP, s.UnifiedPort)

	if urlFile := GetActiveURLFilePath(); urlFile != "" {
		_ = os.WriteFile(urlFile, []byte(s.ServerURL), 0644)
		qrFile := filepath.Join(filepath.Dir(urlFile), "snaphaven.qr")
		_ = os.WriteFile(qrFile, []byte(s.GetPairingJSON()), 0644)
	}
}

func (s *SetupServer) GetPairingJSON() string {
	localIPs := GetLocalIPs()
	ip := "127.0.0.1"
	if len(localIPs) > 0 {
		ip = localIPs[0]
	}

	payload := struct {
		IP            string   `json:"ip"`
		IPs           []string `json:"ips"`
		Port          int      `json:"port"`
		SetupPort     int      `json:"sport"`
		Token         string   `json:"token"`
		CAFingerprint string   `json:"fp"`
		ServerID      string   `json:"server_id"`
		Subnet        string   `json:"subnet"`
	}{
		IP:            ip,
		IPs:           localIPs,
		Port:          s.UnifiedPort,
		SetupPort:     s.UnifiedPort,
		Token:         s.PairingToken,
		CAFingerprint: s.CAFingerprint,
		ServerID:      s.ConfigManager.Config.ServerID,
		Subnet:        GetPrimarySubnet(),
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	return string(data)
}

const dashboardHTMLTemplate = `<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>SnapHaven Dashboard</title>
    <script src="https://cdn.jsdelivr.net/npm/qrcodejs@1.0.0/qrcode.min.js"></script>
    <style>
        :root {
            --bg-primary: #0f172a;
            --bg-card: #1e293b;
            --border-color: #334155;
            --accent-color: #0284c7;
            --accent-hover: #0369a1;
            --text-main: #f8fafc;
            --text-muted: #94a3b8;
            --success: #10b981;
            --danger: #ef4444;
        }

        body {
            font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Helvetica, Arial, sans-serif;
            background: var(--bg-primary);
            color: var(--text-main);
            margin: 0;
            padding: 0;
            box-sizing: border-box;
            min-height: 100vh;
        }

        .navbar {
            background: var(--bg-card);
            border-bottom: 1px solid var(--border-color);
            padding: 16px 24px;
            display: flex;
            align-items: center;
            justify-content: space-between;
        }

        .brand {
            font-size: 1.25rem;
            font-weight: bold;
            color: #38bdf8;
            display: flex;
            align-items: center;
            gap: 10px;
        }

        .nav-links {
            display: flex;
            gap: 12px;
        }

        .nav-btn {
            background: transparent;
            border: 1px solid transparent;
            color: var(--text-muted);
            padding: 8px 16px;
            border-radius: 8px;
            cursor: pointer;
            font-weight: 500;
            transition: all 0.2s;
        }

        .nav-btn:hover {
            color: var(--text-main);
            background: rgba(255,255,255,0.05);
        }

        .nav-btn.active {
            color: white;
            background: var(--accent-color);
        }

        .container {
            max-width: 900px;
            margin: 32px auto;
            padding: 0 20px;
        }

        .card {
            background: var(--bg-card);
            border-radius: 16px;
            padding: 28px;
            box-shadow: 0 10px 25px rgba(0,0,0,0.4);
            border: 1px solid var(--border-color);
            margin-bottom: 24px;
        }

        .tab-content {
            display: none;
        }

        .tab-content.active {
            display: block;
        }

        .status-badge {
            display: inline-flex;
            align-items: center;
            gap: 6px;
            font-size: 0.85rem;
            padding: 6px 12px;
            border-radius: 9999px;
            font-weight: 600;
        }

        .status-running {
            background: rgba(16, 185, 129, 0.15);
            color: var(--success);
            border: 1px solid var(--success);
        }

        .status-stopped {
            background: rgba(239, 68, 68, 0.15);
            color: var(--danger);
            border: 1px solid var(--danger);
        }

        #qrcode {
            background: #ffffff;
            padding: 16px;
            border-radius: 12px;
            display: inline-block;
            margin: 20px 0;
        }

        .playstore-box {
            margin: 8px 0 18px 0;
            display: flex;
            flex-direction: column;
            align-items: center;
            gap: 10px;
        }

        .playstore-link {
            display: inline-flex;
            align-items: center;
            gap: 10px;
            padding: 8px 16px;
            border-radius: 8px;
            background: #000000;
            border: 1px solid #64748b;
            color: #ffffff;
            text-decoration: none;
            transition: background 0.15s ease, border-color 0.15s ease, transform 0.15s ease;
        }

        .playstore-link:hover {
            background: #0f172a;
            border-color: #94a3b8;
            transform: translateY(-1px);
        }

        .playstore-text {
            display: flex;
            flex-direction: column;
            align-items: flex-start;
            line-height: 1.15;
            text-align: left;
        }

        .playstore-sub {
            font-size: 0.62rem;
            letter-spacing: 0.06em;
            text-transform: uppercase;
            color: #cbd5e1;
            font-weight: 500;
        }

        .playstore-main {
            font-size: 1.05rem;
            font-weight: 600;
            color: #ffffff;
            letter-spacing: -0.01em;
        }

        #playstore-qrcode {
            display: inline-block;
            background: #ffffff;
            padding: 12px;
            border-radius: 10px;
        }

        .info-box {
            background: var(--bg-primary);
            border: 1px solid var(--border-color);
            border-radius: 8px;
            padding: 14px;
            font-family: monospace;
            font-size: 0.85rem;
            word-break: break-all;
            margin-top: 16px;
        }

        .banner-notice {
            background: rgba(2, 132, 199, 0.15);
            border: 1px solid var(--accent-color);
            border-radius: 12px;
            padding: 16px;
            margin-bottom: 24px;
            display: flex;
            align-items: center;
            gap: 12px;
        }

        .form-group {
            margin-bottom: 20px;
        }

        label {
            display: block;
            margin-bottom: 8px;
            font-weight: 500;
            color: var(--text-muted);
        }

        input[type="text"], select {
            width: 100%;
            padding: 10px 14px;
            background: var(--bg-primary);
            border: 1px solid var(--border-color);
            border-radius: 8px;
            color: white;
            box-sizing: border-box;
            font-size: 0.95rem;
        }

        .btn {
            background: var(--accent-color);
            color: white;
            border: none;
            padding: 10px 20px;
            border-radius: 8px;
            font-weight: bold;
            cursor: pointer;
            transition: background 0.2s;
        }

        .btn:hover {
            background: var(--accent-hover);
        }

        .btn-danger {
            background: var(--danger);
        }

        .btn-danger:hover {
            background: #dc2626;
        }

        #logViewer {
            background: #090d16;
            border: 1px solid var(--border-color);
            border-radius: 8px;
            padding: 16px;
            font-family: 'Courier New', Courier, monospace;
            font-size: 0.85rem;
            height: 400px;
            overflow-y: auto;
            white-space: pre-wrap;
            color: #38bdf8;
        }

        .modal-overlay {
            position: fixed;
            top: 0; left: 0; right: 0; bottom: 0;
            background: rgba(0, 0, 0, 0.75);
            backdrop-filter: blur(4px);
            display: flex;
            align-items: center;
            justify-content: center;
            z-index: 1000;
        }

        .modal-card {
            background: var(--bg-card);
            border: 1px solid var(--border-color);
            border-radius: 16px;
            padding: 24px;
            max-width: 480px;
            width: 90%;
            box-shadow: 0 20px 40px rgba(0,0,0,0.6);
        }

        .release-notes-box {
            background: var(--bg-primary);
            border: 1px solid var(--border-color);
            border-radius: 8px;
            padding: 12px;
            font-size: 0.85rem;
            max-height: 160px;
            overflow-y: auto;
            white-space: pre-wrap;
            margin: 12px 0;
            color: var(--text-muted);
        }

        .progress-bar-bg {
            background: var(--border-color);
            border-radius: 9999px;
            height: 10px;
            overflow: hidden;
            width: 100%;
        }

        .progress-bar-fill {
            background: var(--accent-color);
            height: 100%;
            width: 0%;
            transition: width 0.3s ease;
        }

        .version-badge {
            font-size: 0.75rem;
            background: rgba(56, 189, 248, 0.15);
            color: #38bdf8;
            border: 1px solid rgba(56, 189, 248, 0.3);
            padding: 2px 8px;
            border-radius: 12px;
            font-weight: normal;
        }
    </style>
</head>
<body>

    <div class="navbar">
        <div class="brand">
            🛡️ SnapHaven Server <span class="version-badge" id="navVersionBadge">{{.FormattedVersion}}</span>
        </div>
        <div class="nav-links">
            <button id="btn-pairing" class="nav-btn active" onclick="showTab('pairing')">📱 Pairing QR Code</button>
            <button id="btn-devices" class="nav-btn" onclick="showTab('devices')">📱 Paired Devices</button>
            <button id="btn-status" class="nav-btn" onclick="showTab('status')">📊 Server Status</button>
            <button id="btn-settings" class="nav-btn" onclick="showTab('settings')">⚙️ Settings</button>
            <button id="btn-logs" class="nav-btn" onclick="showTab('logs')">📋 Live Logs</button>
            <button id="btn-about" class="nav-btn" onclick="showTab('about')">ℹ️ About</button>
            {{if .CanOpenFolder}}
            <button id="btn-open-photos-nav" class="nav-btn" style="border: 1px solid var(--border-color); color: #38bdf8;" onclick="openPhotosFolder(this)" title="Open synced photos directory in file explorer">📁 Open Photos</button>
            {{end}}
        </div>
    </div>

    <div class="container">
        {{if .IsFirstRun}}
        <div class="banner-notice">
            <div style="font-size: 1.5rem;">💡</div>
            <div>
                <strong>Welcome to SnapHaven!</strong><br>
                SnapHaven is now running in your <strong>system tray</strong>. You can right-click the tray icon anytime to view status, pause the server, or open this dashboard.
            </div>
        </div>
        {{end}}

        <!-- Pairing Tab -->
        <div id="pairing" class="tab-content active">
            <div class="card" style="text-align: center;">
                <h2>Pair Mobile Device</h2>
                <p style="color: var(--text-muted);">Scan this QR code with the <strong>SnapHaven Mobile App</strong> (Android &amp; iOS) to pair privately over your home Wi-Fi.</p>

                <div id="qrcode"></div>

                <div class="playstore-box">
                    <a class="playstore-link" href="https://play.google.com/store/apps/details?id=app.snaphaven" target="_blank" rel="noopener noreferrer">
                        ▶ Get Android App on Google Play
                    </a>
                </div>

                <div class="info-box" style="text-align: left;">
                    <div><strong>gRPC Target:</strong> {{.IP}}:{{.Port}}</div>
                    <div style="margin-top: 6px;"><strong>CA Fingerprint:</strong> {{.CAFingerprint}}</div>
                </div>

                {{if eq .OS "windows"}}
                <div style="margin-top: 20px; background: rgba(56, 189, 248, 0.08); border: 1px solid rgba(56, 189, 248, 0.3); border-radius: 8px; padding: 14px; text-align: left; font-size: 0.85rem; color: var(--text-muted);">
                    <strong style="color: #38bdf8;">🛡️ Windows Connection & Firewall Note:</strong>
                    <ul style="margin: 6px 0 0 18px; padding: 0; line-height: 1.5;">
                        <li>Windows Defender Firewall automatically prompts on launch to allow local network connections.</li>
                        <li>If pairing fails, open <strong>Windows Security > Firewall & network protection > Allow an app through firewall</strong> and ensure <code>SnapHaven Server</code> is allowed on <strong>Private networks</strong>.</li>
                    </ul>
                </div>
                {{end}}

                {{if eq .OS "darwin"}}
                <div style="margin-top: 20px; background: rgba(56, 189, 248, 0.08); border: 1px solid rgba(56, 189, 248, 0.3); border-radius: 8px; padding: 14px; text-align: left; font-size: 0.85rem; color: var(--text-muted);">
                    <strong style="color: #38bdf8;">🍏 macOS Connection & Firewall Note:</strong>
                    <ul style="margin: 6px 0 0 18px; padding: 0; line-height: 1.5;">
                        <li>If pairing fails, check <strong>System Settings > Network > Firewall</strong> and ensure <code>SnapHaven</code> is set to <strong>Allow incoming connections</strong>.</li>
                        <li>On macOS 15 (Sequoia)+, verify <strong>System Settings > Privacy & Security > Local Network</strong> is enabled for SnapHaven.</li>
                    </ul>
                </div>
                {{end}}
            </div>
        </div>

        <!-- Devices Tab -->
        <div id="devices" class="tab-content">
            <div class="card">
                <div style="display: flex; align-items: center; justify-content: space-between; margin-bottom: 20px;">
                    <div>
                        <h2 style="margin: 0;">Connected & Paired Devices</h2>
                        <p style="color: var(--text-muted); margin: 4px 0 0 0; font-size: 0.9rem;">
                            Manage mobile devices authorized to sync with this server via mutual TLS.
                        </p>
                    </div>
                    <button class="btn" onclick="fetchDevices()" style="padding: 8px 14px; font-size: 0.85rem;">🔄 Refresh</button>
                </div>

                <div id="devicesLoading" style="text-align: center; padding: 30px; color: var(--text-muted);">Loading paired devices...</div>
                <div id="devicesEmpty" style="display: none; text-align: center; padding: 30px; color: var(--text-muted);">
                    <div style="font-size: 2rem; margin-bottom: 8px;">📱</div>
                    No mobile devices have paired yet.<br>Scan the QR code under the <strong>Pairing QR Code</strong> tab using the SnapHaven mobile app.
                    <div style="margin-top: 14px;">
                        <a class="playstore-link" href="https://play.google.com/store/apps/details?id=app.snaphaven" target="_blank" rel="noopener noreferrer">
                            ▶ Get Android App on Google Play
                        </a>
                    </div>
                </div>

                <div id="devicesTableContainer" style="display: none; overflow-x: auto;">
                    <table style="width: 100%; border-collapse: collapse; text-align: left; font-size: 0.9rem;">
                        <thead>
                            <tr style="border-bottom: 1px solid var(--border-color); color: var(--text-muted);">
                                <th style="padding: 10px 12px;">Device</th>
                                <th style="padding: 10px 12px;">Status</th>
                                <th style="padding: 10px 12px;">Paired At</th>
                                <th style="padding: 10px 12px;">Last Active</th>
                                <th style="padding: 10px 12px; text-align: right;">Actions</th>
                            </tr>
                        </thead>
                        <tbody id="devicesTableBody"></tbody>
                    </table>
                </div>
            </div>
        </div>

        <!-- Status Tab -->
        <div id="status" class="tab-content">
            <div class="card">
                <h2>Server Control & Status</h2>
                <div style="display: flex; align-items: center; justify-content: space-between; margin: 20px 0;">
                    <div>
                        <div style="font-size: 0.9rem; color: var(--text-muted);">gRPC Service Status</div>
                        <div id="statusBadgeContainer" style="margin-top: 6px;">
                            <span class="status-badge status-running">🟢 Server Running</span>
                        </div>
                    </div>
                    <div>
                        <button id="toggleServerBtn" class="btn btn-danger" onclick="toggleServer()">Stop Server</button>
                    </div>
                </div>
                <hr style="border: 0; border-top: 1px solid var(--border-color); margin: 20px 0;">
                <div class="info-box">
                    <div style="display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap;">
                        <div><strong>Active Sync Directory:</strong> <span id="currentSyncDir">{{.Config.SyncDirectory}}</span></div>
                        {{if .CanOpenFolder}}
                        <button type="button" class="btn" style="padding: 6px 12px; font-size: 0.8rem; font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif; white-space: nowrap;" onclick="openPhotosFolder(this)">📁 Open Photos Folder</button>
                        {{end}}
                    </div>
                    <div style="margin-top: 6px;"><strong>gRPC Port:</strong> <span id="currentPort">{{.Config.GRPCPort}}</span></div>
                </div>
            </div>
        </div>

        <!-- Settings Tab -->
        <div id="settings" class="tab-content">
            <div class="card">
                <h2>Server Preferences</h2>
                <form id="settingsForm" onsubmit="saveSettings(event)">
                    <div class="form-group">
                        <label for="syncDir">Sync Storage Folder Path</label>
                        <div style="display: flex; gap: 10px; align-items: center;">
                            <input type="text" id="syncDir" value="{{.Config.SyncDirectory}}" {{if and .IsStorePackage (eq .OS "darwin")}}readonly title="Use Choose Folder... to select a sync folder"{{end}}>
                            {{if .CanPickFolder}}
                            <button type="button" class="btn" style="white-space: nowrap;" onclick="pickSyncFolder(this)" title="Choose sync folder">📂 Choose Folder...</button>
                            {{end}}
                            {{if .CanOpenFolder}}
                            <button type="button" class="btn" style="white-space: nowrap; background: transparent; border: 1px solid var(--border-color);" onclick="openPhotosFolder(this)" title="Open current sync folder in file explorer">📁 Open Folder</button>
                            {{end}}
                        </div>
                    </div>
                    <div class="form-group">
                        <label for="folderOrg">Photo Folder Organization</label>
                        <select id="folderOrg">
                            <option value="device" {{if or (eq .Config.FolderOrganization "") (eq .Config.FolderOrganization "device")}}selected{{end}}>Original Device Folders — e.g. phone/DCIM/Camera/IMG_001.jpg (Default)</option>
                            <option value="year_month" {{if eq .Config.FolderOrganization "year_month"}}selected{{end}}>Year / Month — e.g. phone/2026/2026-11/IMG_001.jpg (Great for Explorer, Lightroom, Plex &amp; Immich)</option>
                            <option value="year_month_day" {{if eq .Config.FolderOrganization "year_month_day"}}selected{{end}}>Year / Month / Day — e.g. phone/2026/11/24/IMG_001.jpg</option>
                        </select>
                        <div style="font-size: 0.78rem; color: var(--text-muted); margin-top: 6px;">
                            Switching layouts affects newly uploaded photos and never re-uploads or duplicates already backed-up files.
                        </div>
                    </div>
                    <div class="form-group">
                        <label for="grpcPort">Server Listen Port</label>
                        <input type="text" id="grpcPort" value="{{.Config.GRPCPort}}">
                    </div>
                    {{if ne .OS "windows"}}
                    <div class="form-group" style="display: flex; align-items: center; gap: 10px;">
                        <input type="checkbox" id="autoStart" {{if .Config.AutoStartOnBoot}}checked{{end}}>
                        <label for="autoStart" style="margin: 0;">Launch SnapHaven automatically on system startup</label>
                    </div>
                    {{end}}
                    <button type="submit" class="btn">💾 Save & Restart Server</button>
                    <div id="settingsStatus" style="margin-top: 10px; font-size: 0.85rem;"></div>
                </form>
            </div>

            <div class="card">
                <h2>Software Updates & Version</h2>
                <div style="display: flex; align-items: center; justify-content: space-between; margin-top: 12px;">
                    <div>
                        <div style="font-size: 0.9rem; color: var(--text-muted);">Installed Server Version</div>
                        <div style="font-size: 1.1rem; font-weight: bold; margin-top: 4px;" id="settingsVersionText">{{.FormattedVersion}}</div>
                        <div id="updateStatusSubtext" style="font-size: 0.85rem; color: var(--text-muted); margin-top: 4px;">{{if .IsStorePackage}}📦 Updates are managed automatically by the {{.StoreName}}.{{end}}</div>
                    </div>
                    {{if not .IsStorePackage}}
                    <button type="button" class="btn" id="checkUpdatesBtn" onclick="checkUpdates(true)">🔄 Check for Updates</button>
                    {{end}}
                </div>
            </div>
        </div>

        <!-- Logs Tab -->
        <div id="logs" class="tab-content">
            <div class="card">
                <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 16px;">
                    <h2 style="margin: 0;">Live System Logs</h2>
                    <div style="display: flex; gap: 8px;">
                        <button class="btn" style="padding: 6px 12px; font-size: 0.8rem;" onclick="copyLogs()">📋 Copy Logs</button>
                        <button class="btn" style="padding: 6px 12px; font-size: 0.8rem;" onclick="clearLogViewer()">Clear View</button>
                    </div>
                </div>
                <div id="logViewer">Listening for live logs...</div>
                <div id="copyStatus" style="font-size: 0.8rem; color: var(--text-muted); margin-top: 8px;"></div>
            </div>
        </div>

        <!-- About Tab -->
        <div id="about" class="tab-content">
            <div class="card">
                <div style="display: flex; align-items: center; gap: 16px; margin-bottom: 20px;">
                    <div style="font-size: 2.5rem;">🛡️</div>
                    <div>
                        <h2 style="margin: 0; color: #38bdf8;">SnapHaven Server</h2>
                        <div style="color: var(--text-muted); font-size: 0.9rem;">Secure mTLS Photo & File Synchronization Engine</div>
                    </div>
                </div>

                <div class="info-box" style="margin-bottom: 20px;">
                    <div><strong>Version:</strong> <span id="aboutVersionStr">{{.Version}}</span></div>
                    <div style="margin-top: 6px;"><strong>Git Commit:</strong> <span id="aboutCommitStr">{{.Commit}}</span></div>
                    <div style="margin-top: 6px;"><strong>Build Timestamp:</strong> <span id="aboutBuildTimeStr">{{.BuildTime}}</span></div>
                    <div style="margin-top: 6px;"><strong>Author:</strong> Jonathan Richardson</div>
                    <div style="margin-top: 6px;"><strong>License:</strong> MIT License</div>
                    <div style="margin-top: 6px;"><strong>GitHub Repository:</strong> <a href="https://github.com/jonricha/snaphaven-server" target="_blank" style="color: #38bdf8; text-decoration: none;">https://github.com/jonricha/snaphaven-server</a></div>
                </div>

                    {{if not .IsStorePackage}}
                    <button class="btn" onclick="checkUpdates(true)">🔄 Check for Updates</button>
                    {{end}}
                    <a href="https://github.com/jonricha/snaphaven-server" target="_blank" class="btn" style="background: transparent; border: 1px solid var(--border-color); text-decoration: none; display: inline-block;">🌐 View Source on GitHub</a>
                    <a href="/licenses" target="_blank" class="btn" style="background: transparent; border: 1px solid var(--border-color); text-decoration: none; display: inline-block;">📜 Open Source Licenses</a>
                </div>

            <div class="card" style="margin-top: 20px; text-align: center;">
                <h2 style="margin-top: 0;">📱 Mobile Companion App</h2>
                <p style="color: var(--text-muted); font-size: 0.9rem; margin-bottom: 18px;">
                    Scan with your phone camera to install <strong>SnapHaven</strong> on Android, then use the <strong>Pairing QR Code</strong> tab to connect.
                </p>
                <div id="playstore-qrcode" title="Scan with your phone camera to open Google Play"></div>
                <div style="margin-top: 14px;">
                    <a class="playstore-link" href="https://play.google.com/store/apps/details?id=app.snaphaven" target="_blank" rel="noopener noreferrer">
                        ▶ Get Android App on Google Play
                    </a>
                </div>
            </div>
        </div>

    </div>

    <!-- Update Prompt Modal -->
    <div id="updateModal" class="modal-overlay" style="display: none;">
        <div class="modal-card">
            <h3 id="updateModalTitle" style="margin-top: 0;">✨ SnapHaven Update Available!</h3>
            <div id="updateModalVersion" style="font-weight: bold; color: #38bdf8; font-size: 1rem; margin-bottom: 8px;"></div>
            <div id="updateModalNotes" class="release-notes-box">Checking for release notes...</div>
            <div id="updateProgressContainer" style="display: none; margin-top: 16px;">
                <div class="progress-bar-bg"><div id="updateProgressBar" class="progress-bar-fill"></div></div>
                <div id="updateProgressText" style="font-size: 0.8rem; color: var(--text-muted); margin-top: 6px; text-align: center;">Downloading update package...</div>
            </div>
            <div id="updateModalActions" class="modal-actions" style="margin-top: 20px; display: flex; gap: 10px; justify-content: flex-end;">
                <button id="updateLaterBtn" class="btn" style="background: transparent; border: 1px solid var(--border-color); color: var(--text-muted);" onclick="closeUpdateModal()">Later</button>
                <button id="updateNowBtn" class="btn" onclick="performUpdate()">🚀 Update Now</button>
            </div>
        </div>
    </div>

    <script>
        let currentUpdateInfo = null;

        function fetchVersionInfo() {
            fetch("/api/version")
                .then(r => r.json())
                .then(data => {
                    const ver = data.formatted || data.version || "v0.0.0";
                    document.getElementById("navVersionBadge").innerText = ver;
                    document.getElementById("settingsVersionText").innerText = ver;
                    if (document.getElementById("aboutVersionStr")) document.getElementById("aboutVersionStr").innerText = data.version || "v0.0.0-dev";
                    if (document.getElementById("aboutCommitStr")) document.getElementById("aboutCommitStr").innerText = data.commit || "none";
                    if (document.getElementById("aboutBuildTimeStr")) document.getElementById("aboutBuildTimeStr").innerText = data.build_time || "unknown";

                    if (data.is_store_package) {
                        const sub = document.getElementById("updateStatusSubtext");
                        if (sub) {
                            sub.innerText = "📦 Updates are managed automatically by the Microsoft Store.";
                            sub.style.color = "var(--text-muted)";
                        }
                        const btn = document.getElementById("checkUpdatesBtn");
                        if (btn) {
                            btn.style.display = "none";
                        }
                        return;
                    }

                    if (data.update_status) {
                        const st = data.update_status;
                        const sub = document.getElementById("updateStatusSubtext");

                        if (st.state === "update_available") {
                            currentUpdateInfo = st.update_info;
                            sub.innerText = "✨ New version available: " + st.latest_version;
                            sub.style.color = "#38bdf8";

                            if (!sessionStorage.getItem("update_prompted")) {
                                showUpdateModal(st.update_info);
                            }
                        } else if (st.state === "no_update") {
                            sub.innerText = "✅ Server is running the latest version.";
                            sub.style.color = "var(--success)";
                        } else if (st.state === "downloading") {
                            sub.innerText = "📥 Downloading update... (" + (st.progress || 0) + "%)";
                        } else if (st.state === "ready_to_install") {
                            sub.innerText = "Ready to install update (" + st.latest_version + ")";
                        }
                    }
                })
                .catch(err => {
                    console.error("Error fetching version:", err);
                    if (document.getElementById("settingsVersionText")) {
                        document.getElementById("settingsVersionText").innerText = "Offline / Server Restarting";
                    }
                });
        }
        fetchVersionInfo();

        function checkUpdates(manual = false) {
            const btn = document.getElementById("checkUpdatesBtn");
            if (btn) btn.innerText = "Checking...";
            const sub = document.getElementById("updateStatusSubtext");
            if (sub) sub.innerText = "Querying latest release from GitHub...";

            fetch("/api/check-update", { method: "POST" })
                .then(r => r.json())
                .then(data => {
                    if (btn) btn.innerText = "🔄 Check for Updates";
                    if (data.has_update && data.info) {
                        showUpdateModal(data.info);
                    } else if (manual) {
                        alert("You are running the latest version of SnapHaven Server (" + (data.current_version || "up-to-date") + ").");
                    }
                    fetchVersionInfo();
                })
                .catch(err => {
                    if (btn) btn.innerText = "🔄 Check for Updates";
                    if (manual) alert("Failed to check for updates: " + err);
                });
        }

        function showUpdateModal(info) {
            currentUpdateInfo = info;
            sessionStorage.setItem("update_prompted", "true");
            document.getElementById("updateModalVersion").innerText = "Version " + (info ? info.version : "");
            document.getElementById("updateModalNotes").innerText = (info && info.release_notes) ? info.release_notes : "No release notes available.";
            document.getElementById("updateModal").style.display = "flex";
            document.getElementById("updateProgressContainer").style.display = "none";
            document.getElementById("updateModalActions").style.display = "flex";
        }

        function closeUpdateModal() {
            document.getElementById("updateModal").style.display = "none";
        }

        function performUpdate() {
            document.getElementById("updateModalActions").style.display = "none";
            document.getElementById("updateProgressContainer").style.display = "block";
            document.getElementById("updateProgressText").innerText = "Starting update download...";

            fetch("/api/perform-update", { method: "POST" })
                .then(r => r.json())
                .then(data => {
                    if (!data.success) {
                        alert("Update failed: " + (data.error || "Unknown error"));
                        closeUpdateModal();
                        return;
                    }
                    pollUpdateProgress();
                })
                .catch(err => {
                    alert("Error initiating update: " + err);
                    closeUpdateModal();
                });
        }

        function pollUpdateProgress() {
            const interval = setInterval(() => {
                fetch("/api/version")
                    .then(r => r.json())
                    .then(data => {
                        const st = data.update_status;
                        if (!st) return;

                        if (st.state === "downloading") {
                            const prog = st.progress || 0;
                            document.getElementById("updateProgressBar").style.width = prog + "%";
                            document.getElementById("updateProgressText").innerText = "Downloading update package... (" + prog + "%)";
                        } else if (st.state === "ready_to_install") {
                            clearInterval(interval);
                            document.getElementById("updateProgressBar").style.width = "100%";
                            document.getElementById("updateProgressText").innerText = "Update ready! Installer launched. Server is restarting...";
                            setTimeout(() => {
                                closeUpdateModal();
                                location.reload();
                            }, 5000);
                        } else if (st.state === "error") {
                            clearInterval(interval);
                            alert("Update failed: " + st.error_message);
                            closeUpdateModal();
                        }
                    });
            }, 1000);
        }

        const pairingData = {{.JSONData}};
        new QRCode(document.getElementById("qrcode"), {
            text: JSON.stringify(pairingData),
            width: 220,
            height: 220,
            colorDark : "#0f172a",
            colorLight : "#ffffff",
            correctLevel : QRCode.CorrectLevel.M
        });

        new QRCode(document.getElementById("playstore-qrcode"), {
            text: "https://play.google.com/store/apps/details?id=app.snaphaven",
            width: 150,
            height: 150,
            colorDark : "#0f172a",
            colorLight : "#ffffff",
            correctLevel : QRCode.CorrectLevel.M
        });

        const playBadgeHTML =
            '<svg width="24" height="24" viewBox="0 0 24 24" aria-hidden="true">' +
                '<path fill="#2196F3" d="M3,2.5 L13.5,12 L3,21.5 C2.6,21.1 2.4,20.5 2.4,19.8 L2.4,4.2 C2.4,3.5 2.6,2.9 3,2.5 Z"/>' +
                '<path fill="#34A853" d="M17,8.8 L13.5,12 L3,2.5 C3.4,2.1 4.1,2.1 4.8,2.5 L17,8.8 Z"/>' +
                '<path fill="#EA4335" d="M13.5,12 L17,15.2 L4.8,21.5 C4.1,21.9 3.4,21.9 3,21.5 L13.5,12 Z"/>' +
                '<path fill="#FBBC05" d="M20.6,10.8 C21.5,11.3 21.5,12.7 20.6,13.2 L17,15.2 L13.5,12 L17,8.8 L20.6,10.8 Z"/>' +
            '</svg>' +
            '<span class="playstore-text">' +
                '<span class="playstore-sub">GET IT ON</span>' +
                '<span class="playstore-main">Google Play</span>' +
            '</span>';
        document.querySelectorAll(".playstore-link").forEach(el => {
            el.innerHTML = playBadgeHTML;
        });

        function showTab(tabId) {
            const targetTab = document.getElementById(tabId);
            if (!targetTab) return;
            document.querySelectorAll('.tab-content').forEach(el => el.classList.remove('active'));
            document.querySelectorAll('.nav-btn').forEach(el => el.classList.remove('active'));
            targetTab.classList.add('active');
            const navBtn = document.getElementById('btn-' + tabId);
            if (navBtn) navBtn.classList.add('active');
            window.location.hash = tabId;

            if (tabId === 'devices') {
                fetchDevices();
            }
        }

        function formatRelativeTime(dateStr) {
            if (!dateStr || dateStr.startsWith("0001")) return "Never";
            const date = new Date(dateStr);
            if (isNaN(date.getTime())) return "Never";
            const diffSec = Math.floor((Date.now() - date.getTime()) / 1000);
            if (diffSec < 60) return "Just now";
            if (diffSec < 3600) return Math.floor(diffSec / 60) + "m ago";
            if (diffSec < 86400) return Math.floor(diffSec / 3600) + "h ago";
            return date.toLocaleDateString() + " " + date.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
        }

        function fetchDevices() {
            const loading = document.getElementById("devicesLoading");
            const empty = document.getElementById("devicesEmpty");
            const table = document.getElementById("devicesTableContainer");
            const tbody = document.getElementById("devicesTableBody");

            fetch("/api/devices")
                .then(r => r.json())
                .then(devices => {
                    loading.style.display = "none";
                    if (!devices || devices.length === 0) {
                        empty.style.display = "block";
                        table.style.display = "none";
                        return;
                    }
                    empty.style.display = "none";
                    table.style.display = "block";
                    tbody.innerHTML = "";

                    devices.forEach(dev => {
                        const tr = document.createElement("tr");
                        tr.style.borderBottom = "1px solid var(--border-color)";

                        const statusBadge = dev.revoked 
                            ? '<span class="status-badge status-stopped" style="font-size: 0.75rem;">⛔ Revoked</span>'
                            : '<span class="status-badge status-running" style="font-size: 0.75rem;">🟢 Active</span>';

                        const modelSubtext = dev.device_model ? '<div style="font-size: 0.75rem; color: var(--text-muted);">' + escapeHtml(dev.device_model) + '</div>' : '';
                        const serialShort = dev.serial_number ? dev.serial_number.substring(0, 12) + '...' : '';

                        const actionBtn = dev.revoked
                            ? '<button class="btn" style="padding: 6px 12px; font-size: 0.8rem; margin-right: 6px;" onclick="unrevokeDevice(\'' + escapeHtml(dev.serial_number) + '\')">🟢 Restore</button>'
                            : '<button class="btn btn-danger" style="padding: 6px 12px; font-size: 0.8rem; margin-right: 6px;" onclick="revokeDevice(\'' + escapeHtml(dev.serial_number) + '\', \'' + escapeHtml(dev.name) + '\')">⛔ Revoke</button>';

                        tr.innerHTML = 
                            '<td style="padding: 12px;">' +
                                '<div style="font-weight: 600; display: flex; align-items: center; gap: 6px;">' +
                                    '<span>' + escapeHtml(dev.name || "Device") + '</span>' +
                                    '<button title="Rename" style="background: none; border: none; cursor: pointer; color: var(--text-muted); font-size: 0.85rem;" onclick="renameDevice(\'' + escapeHtml(dev.serial_number) + '\', \'' + escapeHtml(dev.name) + '\')">✏️</button>' +
                                '</div>' +
                                modelSubtext +
                                '<div style="font-size: 0.7rem; color: var(--text-muted); font-family: monospace;">Cert ID: ' + escapeHtml(serialShort) + '</div>' +
                            '</td>' +
                            '<td style="padding: 12px;">' + statusBadge + '</td>' +
                            '<td style="padding: 12px; font-size: 0.85rem; color: var(--text-muted);">' + formatRelativeTime(dev.paired_at) + '</td>' +
                            '<td style="padding: 12px; font-size: 0.85rem; color: var(--text-muted);">' + formatRelativeTime(dev.last_seen_at) + '</td>' +
                            '<td style="padding: 12px; text-align: right; white-space: nowrap;">' +
                                actionBtn +
                                '<button class="btn" style="background: rgba(255,255,255,0.08); padding: 6px 10px; font-size: 0.8rem;" onclick="deleteDevice(\'' + escapeHtml(dev.serial_number) + '\', \'' + escapeHtml(dev.name) + '\')">🗑️</button>' +
                            '</td>';
                        tbody.appendChild(tr);
                    });
                })
                .catch(err => {
                    loading.innerText = "Failed to load devices: " + err;
                });
        }

        function escapeHtml(text) {
            if (!text) return "";
            return String(text).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#039;');
        }

        function revokeDevice(serial, name) {
            if (!confirm("Are you sure you want to revoke access for '" + name + "'?\n\nThis device will be disconnected immediately and prevented from syncing until restored.")) {
                return;
            }
            fetch("/api/devices/revoke", {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ serial_number: serial })
            })
            .then(r => r.json())
            .then(data => {
                if (data.success) {
                    fetchDevices();
                } else {
                    alert("Error: " + (data.error || "Failed to revoke"));
                }
            });
        }

        function unrevokeDevice(serial) {
            fetch("/api/devices/unrevoke", {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ serial_number: serial })
            })
            .then(r => r.json())
            .then(data => {
                if (data.success) {
                    fetchDevices();
                } else {
                    alert("Error: " + (data.error || "Failed to restore"));
                }
            });
        }

        function renameDevice(serial, currentName) {
            const newName = prompt("Enter new friendly name for this device:", currentName);
            if (!newName || newName.trim() === "" || newName === currentName) return;
            fetch("/api/devices/rename", {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ serial_number: serial, name: newName.trim() })
            })
            .then(r => r.json())
            .then(data => {
                if (data.success) {
                    fetchDevices();
                } else {
                    alert("Error: " + (data.error || "Failed to rename"));
                }
            });
        }

        function deleteDevice(serial, name) {
            if (!confirm("Remove device record for '" + name + "' from the server?\n\nNote: If this device is still running and not revoked, it may reappear when it connects.")) {
                return;
            }
            fetch("/api/devices/delete", {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ serial_number: serial })
            })
            .then(r => r.json())
            .then(data => {
                if (data.success) {
                    fetchDevices();
                } else {
                    alert("Error: " + (data.error || "Failed to delete"));
                }
            });
        }

        function handleHashRouting() {
            let hash = window.location.hash.replace('#', '');
            if (!hash || !document.getElementById(hash)) {
                hash = 'pairing';
            }
            showTab(hash);
        }

        window.addEventListener('load', handleHashRouting);
        window.addEventListener('hashchange', handleHashRouting);


        function updateStatusUI() {
            fetch("/api/status")
                .then(r => r.json())
                .then(data => {
                    const badgeContainer = document.getElementById("statusBadgeContainer");
                    const toggleBtn = document.getElementById("toggleServerBtn");
                    if (data.running) {
                        badgeContainer.innerHTML = '<span class="status-badge status-running">🟢 Server Running</span>';
                        toggleBtn.innerText = "Stop Server";
                        toggleBtn.className = "btn btn-danger";
                    } else {
                        badgeContainer.innerHTML = '<span class="status-badge status-stopped">🔴 Server Stopped</span>';
                        toggleBtn.innerText = "Start Server";
                        toggleBtn.className = "btn";
                    }
                    document.getElementById("currentSyncDir").innerText = data.sync_directory;
                    document.getElementById("currentPort").innerText = data.grpc_port;
                });
        }
        setInterval(updateStatusUI, 3000);
        updateStatusUI();

        function toggleServer() {
            fetch("/api/server/toggle", { method: "POST" })
                .then(r => r.json())
                .then(() => updateStatusUI());
        }

        function pickSyncFolder(btn) {
            const origText = btn ? btn.innerText : "";
            const statusEl = document.getElementById("settingsStatus");
            if (btn) {
                btn.disabled = true;
                btn.innerText = "📂 Choosing...";
            }
            fetch("/api/pick-folder", { method: "POST" })
                .then(r => r.json())
                .then(data => {
                    if (btn) {
                        btn.innerText = origText;
                        btn.disabled = false;
                    }
                    if (data.cancelled) {
                        return;
                    }
                    if (data.success && data.sync_directory) {
                        document.getElementById("syncDir").value = data.sync_directory;
                        document.getElementById("currentSyncDir").innerText = data.sync_directory;
                        if (statusEl) {
                            statusEl.innerText = "✅ Sync folder updated!";
                        }
                        updateStatusUI();
                    } else {
                        alert("Could not select folder: " + (data.error || "Unknown error"));
                    }
                })
                .catch(err => {
                    if (btn) {
                        btn.innerText = origText;
                        btn.disabled = false;
                    }
                    alert("Error selecting folder: " + err);
                });
        }

        function openPhotosFolder(btn) {
            const origText = btn ? btn.innerText : "";
            if (btn) {
                btn.disabled = true;
                btn.innerText = "📂 Opening...";
            }
            fetch("/api/open-folder", { method: "POST" })
                .then(r => r.json())
                .then(data => {
                    if (btn) {
                        btn.innerText = data.success ? "✅ Opened!" : origText;
                        setTimeout(() => {
                            btn.innerText = origText;
                            btn.disabled = false;
                        }, 1500);
                    }
                    if (!data.success) {
                        alert("Could not open photos folder: " + (data.error || "Unknown error"));
                    }
                })
                .catch(err => {
                    if (btn) {
                        btn.innerText = origText;
                        btn.disabled = false;
                    }
                    alert("Error opening photos folder: " + err);
                });
        }

        function saveSettings(e) {
            e.preventDefault();
            const statusEl = document.getElementById("settingsStatus");
            statusEl.innerText = "Saving settings...";
            const autoStartEl = document.getElementById("autoStart");
            const folderOrgEl = document.getElementById("folderOrg");
            fetch("/api/config", {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({
                    sync_directory: document.getElementById("syncDir").value,
                    folder_organization: folderOrgEl ? folderOrgEl.value : "device",
                    grpc_port: document.getElementById("grpcPort").value,
                    auto_start_on_boot: autoStartEl ? autoStartEl.checked : true
                })
            })
            .then(r => r.json())
            .then(data => {
                if (data.success) {
                    statusEl.innerText = "✅ Settings saved successfully!";
                    updateStatusUI();
                } else {
                    statusEl.innerText = "❌ Error: " + data.error;
                }
            });
        }

        // Live Log Buffer & Polling Handler
        const logViewer = document.getElementById("logViewer");
        let firstLog = true;
        let logLines = [];
        const MAX_LOG_LINES = 1000;

        function renderLogs() {
            logViewer.innerText = logLines.join("\n");
            logViewer.scrollTop = logViewer.scrollHeight;
        }

        function appendLog(timestamp, message) {
            let msg = message.trim();
            logLines.push("[" + timestamp + "] " + msg);
            if (logLines.length > MAX_LOG_LINES) {
                logLines = logLines.slice(-MAX_LOG_LINES);
            }
            renderLogs();
        }

        function fetchRecentLogs() {
            fetch("/api/logs/history")
                .then(r => r.json())
                .then(logs => {
                    if (Array.isArray(logs) && logs.length > 0) {
                        logLines = logs.map(item => "[" + item.timestamp + "] " + item.message.trim());
                        if (logLines.length > MAX_LOG_LINES) {
                            logLines = logLines.slice(-MAX_LOG_LINES);
                        }
                        renderLogs();
                    }
                })
                .catch(err => console.log("Log history fetch error:", err));
        }

        fetchRecentLogs();
        setInterval(fetchRecentLogs, 3000);

        function copyLogs() {
            const text = logViewer.innerText;
            const onCopied = () => {
                const status = document.getElementById("copyStatus");
                status.innerText = "✅ Logs copied to clipboard!";
                setTimeout(() => { status.innerText = ""; }, 3000);
            };
            const fallbackCopy = () => {
                const ta = document.createElement("textarea");
                ta.value = text;
                ta.style.position = "fixed";
                ta.style.opacity = "0";
                document.body.appendChild(ta);
                ta.focus();
                ta.select();
                try {
                    if (document.execCommand("copy")) {
                        onCopied();
                    } else {
                        alert("Failed to copy logs to clipboard.");
                    }
                } catch (e) {
                    alert("Failed to copy logs: " + e);
                } finally {
                    document.body.removeChild(ta);
                }
            };
            if (navigator.clipboard && window.isSecureContext) {
                navigator.clipboard.writeText(text).then(onCopied).catch(fallbackCopy);
            } else {
                fallbackCopy();
            }
        }

        function clearLogViewer() {
            logLines = [];
            logViewer.innerText = "";
        }
    </script>
</body>
</html>`

func (s *SetupServer) Start() {
	s.start(true)
}

// RestartWithListener rebinds the HTTP setup server to a new listener/port after a ServerManager restart.
func (s *SetupServer) RestartWithListener(listener net.Listener, boundPort int) {
	if s == nil || listener == nil {
		return
	}
	s.mu.Lock()
	if s.httpServer != nil {
		_ = s.httpServer.Close()
		s.httpServer = nil
	}
	s.HTTPListener = listener
	s.UnifiedPort = boundPort
	s.GRPCAddress = fmt.Sprintf(":%d", boundPort)
	localIPs := GetLocalIPs()
	hostIP := "localhost"
	if len(localIPs) > 0 {
		hostIP = localIPs[0]
	}
	s.ServerURL = fmt.Sprintf("http://%s:%d", hostIP, boundPort)
	s.mu.Unlock()

	s.start(false)
}

func (s *SetupServer) start(allowBrowserLaunch bool) {
	mux := http.NewServeMux()

	infoHandler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		hostname, _ := os.Hostname()

		json.NewEncoder(w).Encode(map[string]interface{}{
			"server_id":   s.ConfigManager.Config.ServerID,
			"server_name": hostname,
			"version":     GetVersion(),
			"port":        s.UnifiedPort,
			"setup_port":  s.UnifiedPort,
			"subnet":      GetPrimarySubnet(),
		})
	}
	mux.HandleFunc("/api/v1/info", infoHandler)
	mux.HandleFunc("/api/info", infoHandler)

	mux.HandleFunc("/api/pair/payload", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"payload":        s.GetPairingJSON(),
			"url":            s.ServerURL,
			"ca_fingerprint": s.CAFingerprint,
		})
	})

	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var status UpdateStatus
		if s.UpdateManager != nil {
			status = s.UpdateManager.GetStatus()
		} else {
			status = UpdateStatus{State: StateIdle, CurrentVer: GetVersion()}
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"version":          GetVersion(),
			"commit":           GetCommit(),
			"build_time":       GetBuildTime(),
			"formatted":        GetFormattedVersion(),
			"update_status":    status,
			"is_store_package": IsStorePackage(),
		})
	})

	mux.HandleFunc("/api/check-update", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if IsStorePackage() {
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success":         true,
				"has_update":      false,
				"is_store":        true,
				"message":         "Updates are managed automatically by the Microsoft Store.",
				"current_version": GetVersion(),
			})
			return
		}
		if s.UpdateManager == nil {
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Update manager unavailable"})
			return
		}
		info, hasUpdate, err := s.UpdateManager.CheckForUpdates()
		if err != nil {
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": false,
				"error":   err.Error(),
			})
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success":         true,
			"has_update":      hasUpdate,
			"info":            info,
			"current_version": GetVersion(),
		})
	})

	mux.HandleFunc("/api/perform-update", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if IsStorePackage() {
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": false,
				"error":   "Updates are managed automatically by the Microsoft Store.",
			})
			return
		}
		if s.UpdateManager == nil {
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Update manager unavailable"})
			return
		}
		go func() {
			err := s.UpdateManager.DownloadUpdate()
			if err != nil {
				return
			}
			s.UpdateManager.ApplyUpdate()
		}()
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true,
			"message": "Update download and installation started.",
		})
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		localIPs := GetLocalIPs()
		ip := "127.0.0.1"
		if len(localIPs) > 0 {
			ip = localIPs[0]
		}

		jsonData := s.GetPairingJSON()

		tmpl, err := template.New("dashboard").Parse(dashboardHTMLTemplate)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}

		data := struct {
			IP               string
			Port             int
			CAFingerprint    string
			JSONData         string
			Config           Config
			IsFirstRun       bool
			OS               string
			IsStorePackage   bool
			StoreName        string
			CanOpenFolder    bool
			CanPickFolder    bool
			FormattedVersion string
			Version          string
			Commit           string
			BuildTime        string
		}{
			IP:               ip,
			Port:             s.UnifiedPort,
			CAFingerprint:    s.CAFingerprint,
			JSONData:         jsonData,
			Config:           s.ConfigManager.Config,
			IsFirstRun:       s.ConfigManager.IsFirstRun(),
			OS:               runtime.GOOS,
			IsStorePackage:   IsStorePackage(),
			StoreName:        GetStoreName(),
			CanOpenFolder:    !IsHeadless() && IsLocalMachineRequest(r),
			CanPickFolder:    !IsHeadless() && IsLocalMachineRequest(r),
			FormattedVersion: GetFormattedVersion(),
			Version:          GetVersion(),
			Commit:           GetCommit(),
			BuildTime:        GetBuildTime(),
		}

		w.Header().Set("Content-Type", "text/html")
		tmpl.Execute(w, data)
	})

	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"running":         s.ServerManager.IsRunning(),
			"sync_directory":  s.ConfigManager.Config.SyncDirectory,
			"grpc_port":       s.ConfigManager.Config.GRPCPort,
			"can_open_folder": !IsHeadless() && IsLocalMachineRequest(r),
		})
	})

	mux.HandleFunc("/api/open-folder", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if IsHeadless() {
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": false,
				"error":   "Cannot open file explorer in headless mode.",
			})
			return
		}
		if !IsLocalMachineRequest(r) {
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": false,
				"error":   "Opening the file explorer is only allowed from the local host machine.",
			})
			return
		}
		if err := OpenFolder(s.ConfigManager.Config.SyncDirectory); err != nil {
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": false,
				"error":   err.Error(),
			})
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
	})

	mux.HandleFunc("/api/pick-folder", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if IsHeadless() || !IsLocalMachineRequest(r) {
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": false,
				"error":   "Folder picker is only available from the local host machine.",
			})
			return
		}
		selectedPath, bookmarkB64, cancelled, err := PickFolderPlatform(s.ConfigManager.Config.SyncDirectory)
		if err != nil {
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": false,
				"error":   err.Error(),
			})
			return
		}
		if cancelled {
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success":   true,
				"cancelled": true,
			})
			return
		}
		cfg := s.ConfigManager.Config
		cfg.SyncDirectory = selectedPath
		cfg.SyncDirectoryBookmark = bookmarkB64
		if err := s.ConfigManager.Update(cfg); err != nil {
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": false,
				"error":   err.Error(),
			})
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success":        true,
			"sync_directory": selectedPath,
		})
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		go func() {
			time.Sleep(200 * time.Millisecond)
			s.ServerManager.Restart()
		}()
	})

	mux.HandleFunc("/api/server/toggle", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if s.ServerManager.IsRunning() {
			s.ServerManager.Stop()
		} else {
			s.ServerManager.Start()
		}
		json.NewEncoder(w).Encode(map[string]interface{}{"running": s.ServerManager.IsRunning()})
	})

	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			var newCfg Config
			if err := json.NewDecoder(r.Body).Decode(&newCfg); err != nil {
				json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": err.Error()})
				return
			}
			newCfg.ServerID = s.ConfigManager.Config.ServerID
			newCfg.CertDirectory = s.ConfigManager.Config.CertDirectory
			newCfg.FolderOrganization = NormalizeFolderOrganization(newCfg.FolderOrganization)
			if newCfg.SyncDirectory == s.ConfigManager.Config.SyncDirectory {
				newCfg.SyncDirectoryBookmark = s.ConfigManager.Config.SyncDirectoryBookmark
			}
			if err := s.ConfigManager.Update(newCfg); err != nil {
				json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": err.Error()})
				return
			}
			if err := SetAutoStartConfig(newCfg.AutoStartOnBoot); err != nil {
				log.Printf("⚠️ Failed to set autostart config: %v", err)
			}
			s.ServerManager.Restart()
			json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
			return
		}
		json.NewEncoder(w).Encode(s.ConfigManager.Config)
	})

	mux.HandleFunc("/api/logs/history", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if globalLogHub == nil {
			json.NewEncoder(w).Encode([]LogEntry{})
			return
		}
		json.NewEncoder(w).Encode(globalLogHub.GetRecentLogs())
	})

	mux.HandleFunc("/api/logs/stream", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")

		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "Streaming unsupported!", http.StatusInternalServerError)
			return
		}

		if globalLogHub == nil {
			return
		}

		ch := globalLogHub.Subscribe()
		defer globalLogHub.Unsubscribe(ch)

		recent := globalLogHub.GetRecentLogs()
		for _, entry := range recent {
			data, _ := json.Marshal(entry)
			fmt.Fprintf(w, "data: %s\n\n", data)
		}
		flusher.Flush()

		for {
			select {
			case entry, ok := <-ch:
				if !ok {
					return
				}
				data, _ := json.Marshal(entry)
				fmt.Fprintf(w, "data: %s\n\n", data)
				flusher.Flush()
			case <-r.Context().Done():
				return
			}
		}
	})

	mux.HandleFunc("/licenses", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		notices, err := os.ReadFile("THIRD_PARTY_NOTICES.txt")
		if err != nil {
			http.Error(w, "SnapHaven Server - Open Source Licenses (Apache 2.0, BSD, MIT)", http.StatusOK)
			return
		}
		w.Write(notices)
	})

	mux.HandleFunc("/api/pair", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var req PairRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Token != s.PairingToken {
			json.NewEncoder(w).Encode(PairResponse{Success: false, Error: "Invalid pairing token"})
			return
		}

		certBundle, issuedCert, err := s.CertManager.SignClientCSR([]byte(req.CSR))
		if err != nil {
			json.NewEncoder(w).Encode(PairResponse{Success: false, Error: err.Error()})
			return
		}

		if s.DeviceManager != nil && issuedCert != nil {
			serialHex := NormalizeSerial(issuedCert.SerialNumber)
			h := sha256.Sum256(issuedCert.Raw)
			fp := hex.EncodeToString(h[:])
			s.DeviceManager.RegisterDevice(serialHex, fp, req.DeviceName, req.DeviceModel)
			LogEvent(fmt.Sprintf("📱 New device paired: %s (Model: %s, Serial: %s)", req.DeviceName, req.DeviceModel, serialHex))
			NotifyNativeMacUIStateChanged()
		}

		json.NewEncoder(w).Encode(PairResponse{Success: true, Certificate: string(certBundle)})
	})

	// Device Management Endpoints
	mux.HandleFunc("/api/devices", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if s.DeviceManager == nil {
			json.NewEncoder(w).Encode([]interface{}{})
			return
		}
		json.NewEncoder(w).Encode(s.DeviceManager.GetAllDevices())
	})

	mux.HandleFunc("/api/devices/revoke", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			SerialNumber string `json:"serial_number"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.SerialNumber == "" {
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Invalid serial number"})
			return
		}
		if s.DeviceManager == nil {
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Device manager unavailable"})
			return
		}
		ok := s.DeviceManager.RevokeDevice(req.SerialNumber)
		LogEvent(fmt.Sprintf("🚫 Revoked access for device certificate %s", req.SerialNumber))
		json.NewEncoder(w).Encode(map[string]interface{}{"success": ok})
	})

	mux.HandleFunc("/api/devices/unrevoke", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			SerialNumber string `json:"serial_number"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.SerialNumber == "" {
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Invalid serial number"})
			return
		}
		if s.DeviceManager == nil {
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Device manager unavailable"})
			return
		}
		ok := s.DeviceManager.UnrevokeDevice(req.SerialNumber)
		LogEvent(fmt.Sprintf("🟢 Restored access for device certificate %s", req.SerialNumber))
		json.NewEncoder(w).Encode(map[string]interface{}{"success": ok})
	})

	mux.HandleFunc("/api/devices/rename", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			SerialNumber string `json:"serial_number"`
			Name         string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.SerialNumber == "" || req.Name == "" {
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Invalid request"})
			return
		}
		if s.DeviceManager == nil {
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Device manager unavailable"})
			return
		}
		ok := s.DeviceManager.RenameDevice(req.SerialNumber, req.Name)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": ok})
	})

	mux.HandleFunc("/api/devices/delete", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			SerialNumber string `json:"serial_number"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.SerialNumber == "" {
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Invalid serial number"})
			return
		}
		if s.DeviceManager == nil {
			json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Device manager unavailable"})
			return
		}
		ok := s.DeviceManager.DeleteDevice(req.SerialNumber)
		LogEvent(fmt.Sprintf("🗑️ Removed device record %s", req.SerialNumber))
		json.NewEncoder(w).Encode(map[string]interface{}{"success": ok})
	})


	s.mu.Lock()
	server := &http.Server{Handler: mux}
	s.httpServer = server
	listener := s.HTTPListener
	serverURL := s.ServerURL
	pairingJSON := s.GetPairingJSON()
	s.mu.Unlock()

	go func() {
		log.Printf("Setup Web Interface running at: %s", serverURL)

		// Persist active URL and pairing payload to file for CLI and single-instance detection
		if urlFile := GetActiveURLFilePath(); urlFile != "" {
			_ = os.WriteFile(urlFile, []byte(serverURL), 0644)
			qrFile := filepath.Join(filepath.Dir(urlFile), "snaphaven.qr")
			_ = os.WriteFile(qrFile, []byte(pairingJSON), 0644)
		}

		if runtime.GOOS != "darwin" && allowBrowserLaunch && (s.ConfigManager.Config.OpenBrowserOnLaunch || s.ConfigManager.IsFirstRun() || IsStorePackage()) && !IsHeadless() {
			OpenBrowser(serverURL)
		}
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			log.Printf("Setup web server error: %v", err)
		}
	}()
}

func IsHeadless() bool {
	return os.Getenv("HEADLESS") == "true" || os.Getenv("SNAP_HEADLESS") == "true"
}

// IsLocalMachineRequest returns true if the HTTP request originated from the host machine itself
// (either loopback 127.0.0.1/::1 or one of the host's own network interface addresses).
func IsLocalMachineRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	reqIP := net.ParseIP(host)
	if reqIP == nil {
		return false
	}
	if reqIP.IsLoopback() {
		return true
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, addr := range addrs {
		var ifaceIP net.IP
		switch v := addr.(type) {
		case *net.IPNet:
			ifaceIP = v.IP
		case *net.IPAddr:
			ifaceIP = v.IP
		}
		if ifaceIP != nil && ifaceIP.Equal(reqIP) {
			return true
		}
	}
	return false
}

func OpenBrowser(url string) {
	var err error
	switch runtime.GOOS {
	case "windows":
		err = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		err = OpenURLPlatform(url)
	default:
		err = exec.Command("xdg-open", url).Start()
	}
	if err != nil {
		log.Printf("Notice: Could not automatically open browser: %v. Please open %s manually.", err, url)
	}
}

// OpenFolder ensures the target directory exists and opens it in the OS native file explorer.
func OpenFolder(path string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("sync directory path is empty")
	}
	absPath, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return fmt.Errorf("invalid folder path: %w", err)
	}
	if err := os.MkdirAll(absPath, 0755); err != nil {
		return fmt.Errorf("failed to create or access folder: %w", err)
	}

	switch runtime.GOOS {
	case "windows":
		err = exec.Command("explorer", absPath).Start()
	case "darwin":
		err = OpenFolderPlatform(absPath)
	default:
		err = exec.Command("xdg-open", absPath).Start()
	}
	if err != nil {
		log.Printf("Notice: Could not open file explorer for %s: %v", absPath, err)
		return err
	}
	return nil
}
