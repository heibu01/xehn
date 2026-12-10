package core

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// mihomo releases are published on GitHub as versioned per-platform zips. The
// client keeps a known-good default so a fresh install can provision the core
// without the user hunting for a binary.
const (
	releasesAPI = "https://api.github.com/repos/MetaCubeX/mihomo/releases"
	// defaultVersion must match the core pack.ps1 bundles into the release ZIP.
	// A mismatch here used to let a first-run download silently replace a
	// working bundled core with an older build whose protocol support differs.
	defaultVersion = "v1.19.33"
	// mihomo switched from geoip.dat to geoip.metadb; accept both when a
	// downloaded archive happens to carry geodata alongside the executable.
	geoIPMetaName = "geoip.metadb"
)

// BundledCoreVersion is injected by pack.ps1 via -ldflags from the core it
// actually put in the ZIP. When set it takes precedence over defaultVersion,
// so reprovisioning can never install a core older than the shipped one.
// It stays empty for plain `go build` / `go test` builds.
var BundledCoreVersion = ""

// ostuple returns the mihomo release asset fragment for this platform.
func ostuple() (osPart, archPart, exeName string) {
	archPart = runtime.GOARCH
	switch archPart {
	case "amd64", "arm64":
	default:
		archPart = "amd64"
	}
	exeName = "mihomo"
	switch runtime.GOOS {
	case "windows":
		osPart = "windows"
		exeName = "mihomo.exe"
	case "linux":
		osPart = "linux"
	case "darwin":
		osPart = "darwin"
	default:
		osPart = runtime.GOOS
	}
	return osPart, archPart, exeName
}

// ExeName returns the core binary filename for this host.
func ExeName() string {
	_, _, n := ostuple()
	return n
}

// CoreInDir returns the expected core binary path inside dir.
func CoreInDir(dir string) string {
	return filepath.Join(dir, ExeName())
}

// release is the subset of the GitHub releases API we consume.
type release struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		// Digest is GitHub's "sha256:<hex>" for the asset, when published.
		Digest string `json:"digest"`
	} `json:"assets"`
}

// EnsureBinary guarantees a working core binary in workDir. When one is
// already present it is kept; otherwise the caller may supply localPath, and
// failing that the client downloads a matching release.
func EnsureBinary(workDir, localPath string) (string, error) {
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return "", err
	}
	candidate := CoreInDir(workDir)
	if isExecutable(candidate) {
		return candidate, nil
	}
	if localPath != "" {
		if isExecutable(localPath) {
			return localPath, nil
		}
		return "", fmt.Errorf("core: %s is not an executable mihomo binary", localPath)
	}
	// An existing but unusable core (truncated, quarantined, an HTML error
	// page saved as an exe) must not block recovery. Move it aside instead of
	// deleting it, so the user can still inspect or restore it.
	if _, err := os.Stat(candidate); err == nil {
		quarantine(candidate)
	}
	// No local core: download a release.
	if err := downloadRelease(workDir); err != nil {
		return "", fmt.Errorf("core: no mihomo binary and download failed: %w", err)
	}
	if !isExecutable(candidate) {
		return "", fmt.Errorf("core: download completed but %s is unusable", candidate)
	}
	// A security product can leave a perfectly valid PE on disk that Windows
	// refuses to execute (Smart App Control, quarantine, an execution policy).
	// Prove the child actually runs before the UI claims the core is ready.
	if _, err := BinaryVersion(candidate); err != nil {
		quarantine(candidate)
		return "", fmt.Errorf("core: downloaded binary cannot be executed (check antivirus / Smart App Control): %w", err)
	}
	return candidate, nil
}

// quarantine renames an unusable core aside with a timestamp. Best effort:
// recovery should continue even if the rename fails.
func quarantine(path string) {
	dst := path + ".bad-" + time.Now().Format("20060102-150405")
	_ = os.Rename(path, dst)
}

// verifyDigest checks data against a GitHub asset digest ("sha256:<hex>").
// An empty digest means the release did not publish one; that is accepted for
// compatibility, but a present digest must match exactly.
func verifyDigest(data []byte, digest string) error {
	digest = strings.TrimSpace(strings.ToLower(digest))
	if digest == "" {
		return nil
	}
	want, ok := strings.CutPrefix(digest, "sha256:")
	if !ok {
		return fmt.Errorf("core: unsupported asset digest %q", digest)
	}
	sum := sha256.Sum256(data)
	got := hex.EncodeToString(sum[:])
	if got != want {
		return fmt.Errorf("core: downloaded archive checksum mismatch (want sha256:%s, got sha256:%s); refusing to install", want, got)
	}
	return nil
}

// isExecutable rejects the shapes a broken first run leaves behind: a 0-byte
// placeholder, a truncated download, or an HTML error page saved as an exe.
// Checking size and magic bytes is cheap and stops a partial file from being
// reported as "core ready" only to fail later at `mihomo -t`.
func isExecutable(p string) bool {
	fi, err := os.Stat(p)
	if err != nil || fi.IsDir() || fi.Size() < 1<<20 {
		return false
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	var magic [2]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		return magic[0] == 'M' && magic[1] == 'Z'
	}
	return magic[0] == 0x7f && magic[1] == 'E'
}

// downloadRelease fetches the latest release (falling back to defaultVersion)
// and unpacks the archive that matches this host's OS+arch.
func downloadRelease(workDir string) error {
	client := httpClient(30 * time.Second)
	_, assetURL, digest, err := pickAsset(client)
	if err != nil {
		return err
	}
	resp, err := client.Get(assetURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("core: download %s: HTTP %d", assetURL, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		return err
	}
	if err := verifyDigest(data, digest); err != nil {
		return err
	}
	return unpackArchive(data, workDir)
}

func pickAsset(client *http.Client) (version, url, digest string, err error) {
	tag := defaultVersion
	if BundledCoreVersion != "" {
		tag = BundledCoreVersion
	}
	if v, u, d, ok := releaseFor(client, tag); ok {
		return v, u, d, nil
	}
	// Fall back to listing latest when the pinned one 404s (e.g. removed).
	req, _ := http.NewRequest(http.MethodGet, releasesAPI+"/latest", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return "", "", "", err
	}
	defer resp.Body.Close()
	var r release
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return "", "", "", err
	}
	return matchingAsset(r)
}

func releaseFor(client *http.Client, tag string) (string, string, string, bool) {
	req, _ := http.NewRequest(http.MethodGet, releasesAPI+"/tags/"+tag, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return "", "", "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", "", false
	}
	var r release
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return "", "", "", false
	}
	v, u, d, err := matchingAsset(r)
	return v, u, d, err == nil
}

// matchingAsset finds the asset for <os>-<arch> and prefers the standard
// (non-"compatible") zip. mihomo names assets like
// "mihomo-windows-amd64-v1.19.4.zip" and also publishes variants such as
// "mihomo-windows-amd64-compatible-v1.19.4.zip"; taking the first substring
// match could silently install the compatible build depending on the order
// GitHub returns assets in, so candidates are scored instead.
func matchingAsset(r release) (string, string, string, error) {
	osPart, archPart, _ := ostuple()
	prefix := "mihomo-" + osPart + "-" + archPart
	exts := []string{".zip", ".gz"}
	// Prefer the plain build, then the x86-64-v1 one, then "compatible".
	// mihomo also publishes v2/v3 (AVX2/AVX-512) and go1xx variants; those abort
	// on older CPUs with "CPU ISA level is lower than required".
	preferred := []string{
		prefix + "-" + r.TagName,
		prefix + "-v1-" + r.TagName,
		prefix + "-compatible-" + r.TagName,
	}
	for _, base := range preferred {
		for _, ext := range exts {
			for _, a := range r.Assets {
				if a.Name == base+ext {
					return r.TagName, a.BrowserDownloadURL, a.Digest, nil
				}
			}
		}
	}
	for _, a := range r.Assets {
		name := strings.ToLower(a.Name)
		// Windows ships a zip; Linux and macOS publish the binary as a .gz.
		if !strings.HasPrefix(name, prefix) ||
			(!strings.HasSuffix(name, ".zip") && !strings.HasSuffix(name, ".gz")) {
			continue
		}
		if strings.Contains(name, "-go1") || strings.Contains(name, "-v2-") || strings.Contains(name, "-v3-") {
			continue
		}
		return r.TagName, a.BrowserDownloadURL, a.Digest, nil
	}
	return "", "", "", fmt.Errorf("core: no %s asset in release %s (assets: %s)", prefix, r.TagName, assetNames(r))
}

// unpackGzip installs the single executable from a .gz release asset (the
// shape Linux and macOS mihomo releases use). The write is atomic for the same
// reason as the zip path: a half-written binary must never be reported ready.
func unpackGzip(data []byte, workDir string) error {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("core: gzip: %w", err)
	}
	defer zr.Close()
	dst := CoreInDir(workDir)
	tmp := dst + ".part"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, io.LimitReader(zr, 512<<20)); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func assetNames(r release) string {
	names := make([]string, 0, len(r.Assets))
	for _, a := range r.Assets {
		names = append(names, a.Name)
	}
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// unpackArchive writes each file atomically. The old O_TRUNC write straight to
// the destination left a half-written mihomo.exe behind when the download was
// interrupted; isExecutable used to accept that file, and the next launch
// failed at `mihomo -t` with a misleading "core cannot parse this protocol".
func unpackArchive(data []byte, workDir string) error {
	// Linux/macOS releases are a single gzipped executable, not a zip.
	if len(data) > 2 && data[0] == 0x1f && data[1] == 0x8b {
		return unpackGzip(data, workDir)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	foundExe := false
	for _, f := range zr.File {
		name := filepath.Base(f.Name)
		// Keep the exe plus the geodata mihomo needs for rule-based routing.
		if name != ExeName() && name != geoSiteName && name != geoIPName && name != geoIPMetaName {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		dst := filepath.Join(workDir, name)
		tmp := dst + ".part"
		out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			rc.Close()
			return err
		}
		if name == ExeName() {
			foundExe = true
		}
		_, copyErr := io.Copy(out, io.LimitReader(rc, 512<<20))
		if copyErr == nil {
			copyErr = out.Sync()
		}
		out.Close()
		rc.Close()
		if copyErr != nil {
			_ = os.Remove(tmp)
			return copyErr
		}
		if err := os.Rename(tmp, dst); err != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	if !foundExe {
		return fmt.Errorf("core: downloaded archive does not contain %s", ExeName())
	}
	return nil
}

// upgradeProbeConfig exercises the features the client actually renders: TUN,
// DNS, and the rule engine. It deliberately avoids GEOSITE/GEOIP so the probe
// does not depend on the geodata files, and avoids real proxy credentials.
const upgradeProbeConfig = `mixed-port: 0
mode: rule
log-level: silent
ipv6: false
tun:
  enable: true
  stack: gvisor
  mtu: 1280
  auto-route: false
  auto-detect-interface: true
dns:
  enable: true
  listen: 127.0.0.1:15353
  nameserver:
    - 223.5.5.5
rules:
  - IP-CIDR,192.168.0.0/16,DIRECT,no-resolve
  - MATCH,DIRECT
`

// LatestRelease returns the newest mihomo tag and this host's asset URL.
// Repair (EnsureBinary) stays pinned to defaultVersion/BundledCoreVersion; this
// is the only path that asks GitHub for "latest".
func LatestRelease(ctx context.Context) (tag, url string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releasesAPI+"/latest", nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := httpClient(30 * time.Second).Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("core: latest release: HTTP %d", resp.StatusCode)
	}
	var r release
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return "", "", err
	}
	v, u, _, err := matchingAsset(r)
	if err != nil {
		return "", "", err
	}
	return v, u, nil
}

// UpgradeBinary replaces workDir/mihomo.exe with the newest release when it is
// newer than the binary on disk. The new binary is executed and asked to parse
// a representative config before it is swapped in; the old binary is kept as
// mihomo.exe.bak so a bad release can be rolled back by hand.
//
// The caller must stop the running core first: Windows will not let us replace
// an exe that is still mapped.
func UpgradeBinary(ctx context.Context, workDir string, logf func(string)) (oldVer, newVer string, err error) {
	if logf == nil {
		logf = func(string) {}
	}
	dst := CoreInDir(workDir)
	oldVer, _ = BinaryVersion(dst)
	tag, url, err := LatestRelease(ctx)
	if err != nil {
		// No core at all and GitHub is unreachable: fall back to the pinned
		// repair path so a fresh install can still get a working binary.
		if oldVer == "" {
			if _, derr := EnsureBinary(workDir, ""); derr != nil {
				return oldVer, "", err
			}
			v, _ := BinaryVersion(dst)
			return oldVer, v, nil
		}
		return oldVer, "", err
	}
	if oldVer != "" && compareVersions(tag, oldVer) <= 0 {
		return oldVer, oldVer, nil
	}
	logf(fmt.Sprintf("发现新内核 %s（当前 %s），开始下载…", tag, orUnknownVersion(oldVer)))
	if err := UpgradeBinaryTo(ctx, workDir, tag, url, logf); err != nil {
		return oldVer, "", err
	}
	newVer, err = BinaryVersion(dst)
	if err != nil {
		return oldVer, "", fmt.Errorf("内核已替换但无法执行: %w", err)
	}
	return oldVer, newVer, nil
}

// UpgradeBinaryTo is UpgradeBinary with the release already resolved. Kept
// separate so tests can drive the swap path without hitting GitHub.
func UpgradeBinaryTo(ctx context.Context, workDir, tag, assetURL string, logf func(string)) error {
	if logf == nil {
		logf = func(string) {}
	}
	dst := CoreInDir(workDir)
	stage, err := os.MkdirTemp(workDir, ".core-upgrade-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)

	logf(fmt.Sprintf("下载 %s…", tag))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "xehn")
	resp, err := httpClient(5 * time.Minute).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("core: download %s: HTTP %d", tag, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		return err
	}
	if err := unpackArchive(data, stage); err != nil {
		return err
	}
	newBin := filepath.Join(stage, ExeName())
	if _, err := BinaryVersion(newBin); err != nil {
		return fmt.Errorf("新内核无法运行: %w", err)
	}
	if err := TestConfig(newBin, workDir, []byte(upgradeProbeConfig)); err != nil {
		return fmt.Errorf("新内核不接受当前配置: %w", err)
	}

	backup := dst + ".bak"
	if _, err := os.Stat(dst); err == nil {
		_ = os.Remove(backup)
		if err := os.Rename(dst, backup); err != nil {
			return fmt.Errorf("备份旧内核失败（请先断开连接）: %w", err)
		}
	}
	if err := os.Rename(newBin, dst); err != nil {
		_ = os.Rename(backup, dst)
		return fmt.Errorf("替换内核失败: %w", err)
	}
	if _, err := os.Stat(backup); err == nil {
		logf(fmt.Sprintf("内核已升级到 %s（旧版备份在 %s）", tag, filepath.Base(backup)))
	} else {
		logf(fmt.Sprintf("内核已安装：%s", tag))
	}
	return nil
}

// compareVersions compares dotted versions, ignoring a leading "v" and any
// non-numeric suffix. It returns -1, 0, or 1.
func compareVersions(a, b string) int {
	pa, pb := versionParts(a), versionParts(b)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func versionParts(s string) []int {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	out := make([]int, 0, 3)
	for _, part := range strings.Split(s, ".") {
		n := 0
		for _, r := range part {
			if r < '0' || r > '9' {
				break
			}
			n = n*10 + int(r-'0')
		}
		out = append(out, n)
	}
	return out
}

func orUnknownVersion(v string) string {
	if v == "" {
		return "未知"
	}
	return v
}
