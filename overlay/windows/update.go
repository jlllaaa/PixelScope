//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var appVersion = "2026.12.18"

const (
	updateRepo        = "jlllaaa/PixelScope"
	latestManifestURL = "https://github.com/" + updateRepo + "/releases/latest/download/latest.json"
	releasesPageURL   = "https://github.com/" + updateRepo + "/releases/latest"
)

var (
	shellExecute = shell32.NewProc("ShellExecuteW")
	updateBusy   int32
)

type releaseManifest struct {
	Version string `json:"version"`
	Notes   string `json:"notes"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
}

func (h *hud) backgroundUpdateCheck() {
	time.Sleep(5 * time.Second)
	if h.hwnd == 0 {
		return
	}
	h.checkForUpdates(false)
}

func (h *hud) checkForUpdates(manual bool) {
	if !atomic.CompareAndSwapInt32(&updateBusy, 0, 1) {
		if manual {
			showUpdateInfo("正在检查或下载更新，请稍候。")
		}
		return
	}
	defer atomic.StoreInt32(&updateBusy, 0)

	manifest, err := fetchLatestManifest()
	if err != nil {
		if manual {
			msg := fmt.Sprintf("检查更新失败：\n%v\n\n是否打开 GitHub 发布页手动查看？", err)
			if askUpdateYesNo(msg) {
				openURL(releasesPageURL)
			}
		}
		return
	}

	if compareVersion(manifest.Version, appVersion) <= 0 {
		if manual {
			showUpdateInfo(fmt.Sprintf("当前已是最新版本（v%s）。", appVersion))
		}
		return
	}

	notes := strings.TrimSpace(manifest.Notes)
	if notes == "" {
		notes = "常规功能改进与问题修复。"
	}
	prompt := fmt.Sprintf("发现新版本 v%s（当前 v%s）\n\n更新内容：\n%s\n\n是否立即下载并安装更新？", manifest.Version, appVersion, notes)
	if !askUpdateYesNo(prompt) {
		return
	}

	installerPath, err := downloadInstaller(manifest)
	if err != nil {
		msg := fmt.Sprintf("下载更新失败：\n%v\n\n是否打开 GitHub 发布页手动下载？", err)
		if askUpdateYesNo(msg) {
			openURL(releasesPageURL)
		}
		return
	}

	cmd := exec.Command(installerPath, "/SILENT", "/CLOSEAPPLICATIONS")
	if err := cmd.Start(); err != nil {
		msg := fmt.Sprintf("无法启动安装程序：\n%v\n\n安装包已保存至：\n%s", err, installerPath)
		showUpdateInfo(msg)
		return
	}
	if h.hwnd != 0 {
		postMessage.Call(h.hwnd, wmClose, 0, 0)
	}
}

func updateHTTPClient(timeout time.Duration) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = resolveProxy
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}
}

func resolveProxy(req *http.Request) (*url.URL, error) {
	if u, err := http.ProxyFromEnvironment(req); err == nil && u != nil {
		return u, nil
	}
	server := readWindowsSystemProxy(req.URL.Scheme)
	if server == "" {
		return nil, nil
	}
	if !strings.Contains(server, "://") {
		server = "http://" + server
	}
	return url.Parse(server)
}

func readWindowsSystemProxy(scheme string) string {
	var key uintptr
	status, _, _ := regOpenKeyEx.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(wide(`Software\Microsoft\Windows\CurrentVersion\Internet Settings`))),
		0,
		keyQueryValue,
		uintptr(unsafe.Pointer(&key)),
	)
	if status != 0 {
		return ""
	}
	defer regCloseKey.Call(key)

	var enabled uint32
	var dataType, size uint32 = 0, 4
	status, _, _ = regQueryValueEx.Call(
		key,
		uintptr(unsafe.Pointer(wide("ProxyEnable"))),
		0,
		uintptr(unsafe.Pointer(&dataType)),
		uintptr(unsafe.Pointer(&enabled)),
		uintptr(unsafe.Pointer(&size)),
	)
	if status != 0 || enabled == 0 {
		return ""
	}

	size = 0
	status, _, _ = regQueryValueEx.Call(
		key,
		uintptr(unsafe.Pointer(wide("ProxyServer"))),
		0,
		uintptr(unsafe.Pointer(&dataType)),
		0,
		uintptr(unsafe.Pointer(&size)),
	)
	if status != 0 || size < 2 {
		return ""
	}
	buf := make([]uint16, size/2)
	status, _, _ = regQueryValueEx.Call(
		key,
		uintptr(unsafe.Pointer(wide("ProxyServer"))),
		0,
		uintptr(unsafe.Pointer(&dataType)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	if status != 0 {
		return ""
	}
	raw := strings.TrimSpace(syscall.UTF16ToString(buf))
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "=") {
		return raw
	}
	scheme = strings.ToLower(scheme)
	fallback := ""
	for _, entry := range strings.Split(raw, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(entry), "=")
		if !ok {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		if k == scheme {
			return v
		}
		if fallback == "" && (k == "http" || k == "https") {
			fallback = v
		}
	}
	return fallback
}

func fetchLatestManifest() (releaseManifest, error) {
	client := updateHTTPClient(20 * time.Second)
	req, err := http.NewRequest(http.MethodGet, latestManifestURL, nil)
	if err != nil {
		return releaseManifest{}, err
	}
	req.Header.Set("User-Agent", "PixelScope/"+appVersion)
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := client.Do(req)
	if err != nil {
		return releaseManifest{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return releaseManifest{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var m releaseManifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&m); err != nil {
		return releaseManifest{}, err
	}
	if strings.TrimSpace(m.Version) == "" || strings.TrimSpace(m.URL) == "" {
		return releaseManifest{}, fmt.Errorf("更新清单内容不完整")
	}
	return m, nil
}

func downloadInstaller(m releaseManifest) (string, error) {
	client := updateHTTPClient(5 * time.Minute)
	req, err := http.NewRequest(http.MethodGet, m.URL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "PixelScope/"+appVersion)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	safeVersion := strings.NewReplacer("/", "_", "\\", "_", ":", "_").Replace(m.Version)
	dest := filepath.Join(os.TempDir(), fmt.Sprintf("PixelScope-Setup-%s.exe", safeVersion))
	part := dest + ".part"
	out, err := os.Create(part)
	if err != nil {
		return "", err
	}
	hasher := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(out, hasher), resp.Body)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(part)
		return "", copyErr
	}
	if closeErr != nil {
		_ = os.Remove(part)
		return "", closeErr
	}

	if expected := strings.ToLower(strings.TrimSpace(m.SHA256)); expected != "" {
		actual := hex.EncodeToString(hasher.Sum(nil))
		if actual != expected {
			_ = os.Remove(part)
			return "", fmt.Errorf("安装包校验失败（SHA256 不匹配）")
		}
	}

	_ = os.Remove(dest)
	if err := os.Rename(part, dest); err != nil {
		_ = os.Remove(part)
		return "", err
	}
	return dest, nil
}

func compareVersion(a, b string) int {
	pa := parseVersionParts(a)
	pb := parseVersionParts(b)
	n := max(len(pa), len(pb))
	for i := 0; i < n; i++ {
		va, vb := 0, 0
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va < vb {
			return -1
		}
		if va > vb {
			return 1
		}
	}
	return 0
}

func parseVersionParts(v string) []int {
	v = strings.TrimSpace(strings.TrimLeft(v, "vV"))
	if v == "" {
		return nil
	}
	raw := strings.Split(v, ".")
	parts := make([]int, len(raw))
	for i, s := range raw {
		n, _ := strconv.Atoi(strings.TrimSpace(s))
		parts[i] = n
	}
	return parts
}

func showUpdateInfo(text string) {
	// MB_OK | MB_ICONINFORMATION | MB_SETFOREGROUND | MB_TOPMOST
	messageBox.Call(0, uintptr(unsafe.Pointer(wide(text))), uintptr(unsafe.Pointer(wide("PixelScope 更新"))), 0x00050040)
}

func askUpdateYesNo(text string) bool {
	// MB_YESNO | MB_ICONINFORMATION | MB_SETFOREGROUND | MB_TOPMOST
	res, _, _ := messageBox.Call(0, uintptr(unsafe.Pointer(wide(text))), uintptr(unsafe.Pointer(wide("PixelScope 更新"))), 0x00050044)
	return res == 6 // IDYES
}

func openURL(target string) {
	shellExecute.Call(0, uintptr(unsafe.Pointer(wide("open"))), uintptr(unsafe.Pointer(wide(target))), 0, 0, 1)
}
