package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Self-update: check, download the release ZIP, pull xehn.exe out of it, and
// swap it in. The swap is a rename dance — Windows refuses to overwrite a
// running image but happily renames one — so the new binary can be put in place
// while this process is still alive, and the restart happens after it exits.
const (
	ghReleaseURL   = "https://api.github.com/repos/" + repoOwner + "/" + repoName + "/releases/latest"
	updateTimeout  = 10 * time.Minute
	updateMinBytes = 8 << 20   // a real xehn.exe is ~20 MB; anything smaller is an error page
	updateMaxZip   = 512 << 20 // refuse an archive larger than this, before it can fill the disk
	updateMaxExe   = 128 << 20 // refuse a single archive member larger than this
)

type releaseAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
	// Digest is GitHub's "sha256:<hex>" for the asset, when published.
	Digest string `json:"digest"`
}

// verifyUpdateDigest checks the downloaded archive against the digest
// GitHub published for it. Self-update replaces the running program, so a
// tampered or truncated archive must never reach the swap. An asset without a
// published digest is refused: every release uploaded by the workflow gets one,
// and silently accepting an unverified executable is the worse failure mode.
func verifyUpdateDigest(data []byte, digest string) error {
	sum := sha256.Sum256(data)
	return verifyUpdateDigestHex(hex.EncodeToString(sum[:]), digest)
}

// verifyUpdateDigestHex compares an already-computed digest with the one
// GitHub published. The download path hashes while it streams to disk, so it
// never holds the whole archive in memory.
func verifyUpdateDigestHex(got, digest string) error {
	digest = strings.TrimSpace(strings.ToLower(digest))
	if digest == "" {
		return fmt.Errorf("更新包缺少 SHA-256 校验值，已拒绝安装")
	}
	want, ok := strings.CutPrefix(digest, "sha256:")
	if !ok {
		return fmt.Errorf("更新包校验方式不支持：%s", digest)
	}
	if !strings.EqualFold(got, want) {
		return fmt.Errorf("更新包校验失败（SHA-256 不匹配），已拒绝安装")
	}
	return nil
}

type releaseInfo struct {
	Tag        string         `json:"tag_name"`
	Draft      bool           `json:"draft"`
	Prerelease bool           `json:"prerelease"`
	Assets     []releaseAsset `json:"assets"`
}

// Version is the tag without its leading v, which is what the version
// comparison speaks.
func (r *releaseInfo) Version() string { return strings.TrimPrefix(r.Tag, "v") }

// updateAllowedHosts is every host a release asset may be downloaded from. The
// API response gives us the URL; if it ever points anywhere else (a tampered
// answer, or a publisher mistake) the download is refused rather than followed.
var updateAllowedHosts = map[string]bool{
	"github.com":                    true,
	"objects.githubusercontent.com": true,
}

// updateAssetURLTrusted rejects an asset URL that is not HTTPS or that targets
// a host outside updateAllowedHosts.
func updateAssetURLTrusted(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("更新包地址无法解析：%w", err)
	}
	if u.Scheme != "https" {
		return fmt.Errorf("更新包地址不是 HTTPS：%s", u.Redacted())
	}
	if !updateAllowedHosts[strings.ToLower(u.Hostname())] {
		return fmt.Errorf("更新包地址指向未授权主机：%s", u.Hostname())
	}
	return nil
}

// validateRelease rejects anything that is not a stable published release.
// /releases/latest already filters drafts and prereleases server-side, but a
// self-update replaces the running program, so the client re-checks the flags
// rather than trusting the endpoint to keep doing so.
func validateRelease(rel *releaseInfo) error {
	if rel.Tag == "" {
		return fmt.Errorf("发布页没有返回版本号")
	}
	if rel.Draft {
		return fmt.Errorf("最新发布是草稿版本，已拒绝更新")
	}
	if rel.Prerelease {
		return fmt.Errorf("最新发布是预发布版本，已拒绝更新")
	}
	return nil
}

// fetchLatestRelease reads the release the updater would install. Unlike
// fetchLatestVersion this needs the asset list, so it asks the API directly
// rather than the cached version file.
func fetchLatestRelease(ctx context.Context) (*releaseInfo, error) {
	return fetchReleaseFromURL(ctx, ghReleaseURL)
}

// fetchReleaseFromURL is split out from fetchLatestRelease so tests can point
// it at a local server instead of the real GitHub API.
func fetchReleaseFromURL(ctx context.Context, apiURL string) (*releaseInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", appName+"/"+resolveVersion())

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("发布页返回 HTTP %d", resp.StatusCode)
	}
	var rel releaseInfo
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, err
	}
	if err := validateRelease(&rel); err != nil {
		return nil, err
	}
	return &rel, nil
}

// updateAsset picks the portable ZIP out of a release. Prefer the current
// XEHN-<version>.zip name; older releases used XEHN.<version>.zip. Any other
// .zip (symbols, sources, a future extra asset) must not be mistaken for the
// program.
func updateAsset(rel *releaseInfo) (releaseAsset, bool) {
	for _, a := range rel.Assets {
		name := strings.ToLower(a.Name)
		if strings.HasPrefix(name, "xehn-") && strings.HasSuffix(name, ".zip") {
			return a, true
		}
	}
	for _, a := range rel.Assets {
		name := strings.ToLower(a.Name)
		if strings.HasPrefix(name, "xehn") && strings.HasSuffix(name, ".zip") {
			return a, true
		}
	}
	return releaseAsset{}, false
}

// downloadUpdate fetches the release archive and leaves the new program next to
// the running one as <exe>.new. Nothing is replaced yet: the caller swaps the
// files once the transfer is proven good. The archive is streamed to a temp
// file while it is hashed, so a 512 MB limit does not mean a 512 MB allocation.
func downloadUpdate(ctx context.Context, rel *releaseInfo, logf func(string)) (string, error) {
	if logf == nil {
		logf = func(string) {}
	}
	asset, ok := updateAsset(rel)
	if !ok {
		return "", fmt.Errorf("该版本没有可下载的 zip")
	}
	if strings.TrimSpace(asset.Digest) == "" {
		return "", fmt.Errorf("该版本的更新包没有 SHA-256 校验值，已拒绝安装")
	}
	// The download URL comes from the API response; refuse it before issuing a
	// single byte if it is not HTTPS from a GitHub host.
	if err := updateAssetURLTrusted(asset.URL); err != nil {
		return "", err
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exe, err = filepath.Abs(exe)
	if err != nil {
		return "", err
	}
	staged := exe + ".new"
	zipPath := staged + ".zip.part"
	defer os.Remove(zipPath)

	logf(fmt.Sprintf("下载 %s（%.1f MB）…", asset.Name, float64(asset.Size)/(1<<20)))
	size, gotDigest, err := fetchUpdateZipToFile(ctx, asset.URL, zipPath)
	if err != nil {
		return "", err
	}
	if err := verifyUpdateDigestHex(gotDigest, asset.Digest); err != nil {
		return "", err
	}
	// Cross-check against two independent sources: the SHA256SUMS manifest
	// published as a separate asset (fetched from a different host than the API
	// response), and the size GitHub declared. A tampered answer would have to
	// rewrite the inline digest, the manifest and the declared size together.
	manifest, err := fetchSha256SumsManifest(ctx, rel)
	if err != nil {
		return "", err
	}
	want, ok := manifest[asset.Name]
	if !ok {
		return "", fmt.Errorf("SHA256SUMS 清单里没有 %s，已拒绝安装", asset.Name)
	}
	if !strings.EqualFold(want, gotDigest) {
		return "", fmt.Errorf("SHA256SUMS 清单与下载内容不一致，已拒绝安装")
	}
	if asset.Size > 0 && size != asset.Size {
		return "", fmt.Errorf("更新包大小与发布声明不一致（声明 %d，实际 %d）", asset.Size, size)
	}
	logf(fmt.Sprintf("下载完成（%.1f MB），校验通过", float64(size)/(1<<20)))

	if err := extractExeToFile(zipPath, staged); err != nil {
		return "", err
	}
	st, err := os.Stat(staged)
	if err != nil {
		os.Remove(staged)
		return "", err
	}
	if st.Size() < updateMinBytes {
		os.Remove(staged)
		return "", fmt.Errorf("更新包里的程序大小异常（%d 字节）", st.Size())
	}
	// A PE image starts with "MZ"; anything else means we grabbed an error page
	// or the archive layout changed, and installing it would brick the client.
	if err := checkPEMagic(staged); err != nil {
		os.Remove(staged)
		return "", err
	}
	logf(fmt.Sprintf("已就绪：%s", filepath.Base(staged)))
	return staged, nil
}

// fetchUpdateZipToFile streams the archive to dst and returns its size and
// SHA-256. The limit is enforced while copying, so an oversized response cannot
// fill the disk.
func fetchUpdateZipToFile(ctx context.Context, url, dst string) (int64, string, error) {
	ctx, cancel := context.WithTimeout(ctx, updateTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("User-Agent", appName+"/"+resolveVersion())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, "", fmt.Errorf("下载失败：HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(dst)
	if err != nil {
		return 0, "", err
	}
	hasher := sha256.New()
	n, copyErr := io.Copy(f, io.TeeReader(io.LimitReader(resp.Body, updateMaxZip+1), hasher))
	closeErr := f.Close()
	if copyErr != nil {
		os.Remove(dst)
		return 0, "", copyErr
	}
	if closeErr != nil {
		os.Remove(dst)
		return 0, "", closeErr
	}
	if n > updateMaxZip {
		os.Remove(dst)
		return 0, "", fmt.Errorf("更新包超过 %d MB", updateMaxZip>>20)
	}
	if n == 0 {
		os.Remove(dst)
		return 0, "", fmt.Errorf("更新包为空")
	}
	return n, hex.EncodeToString(hasher.Sum(nil)), nil
}

// sha256SumsMax bounds the manifest download; SHA256SUMS.txt is a small text
// file, so anything past this is a broken or tampered mirror.
const sha256SumsMax = 1 << 20

// findSha256SumsAsset locates the published SHA256SUMS manifest in a release.
func findSha256SumsAsset(rel *releaseInfo) (releaseAsset, bool) {
	for _, a := range rel.Assets {
		switch strings.ToLower(a.Name) {
		case "sha256sums.txt", "sha256sums":
			return a, true
		}
	}
	return releaseAsset{}, false
}

// fetchSha256SumsManifest downloads and parses the release's SHA256SUMS file,
// returning a map of filename -> lowercase hex SHA-256. The manifest is a
// separate asset served from objects.githubusercontent.com, so cross-checking
// it with the API's inline digest catches a tampered API response that rewrote
// only one of the two.
func fetchSha256SumsManifest(ctx context.Context, rel *releaseInfo) (map[string]string, error) {
	asset, ok := findSha256SumsAsset(rel)
	if !ok {
		return nil, fmt.Errorf("发布缺少 SHA256SUMS 清单，已拒绝安装")
	}
	if err := updateAssetURLTrusted(asset.URL); err != nil {
		return nil, err
	}
	data, err := fetchReleaseText(ctx, asset.URL, sha256SumsMax)
	if err != nil {
		return nil, err
	}
	return parseSha256Sums(data), nil
}

// fetchReleaseText downloads a small release text asset with a size cap.
func fetchReleaseText(ctx context.Context, rawURL string, max int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", appName+"/"+resolveVersion())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("下载 SHA256SUMS 失败：HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("SHA256SUMS 超过 %d 字节", max)
	}
	return data, nil
}

// parseSha256Sums parses sha256sum output: "<hex>  <filename>" lines. Blank
// lines and '#' comments are ignored; a leading '*' (binary mode) on the
// filename is stripped. Only lines with a 64-hex-digit hash are kept.
func parseSha256Sums(data []byte) map[string]string {
	out := make(map[string]string)
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		hash := strings.ToLower(fields[0])
		if len(hash) != 64 {
			continue
		}
		name := strings.TrimPrefix(strings.Join(fields[1:], " "), "*")
		out[name] = hash
	}
	return out
}

// extractExeToFile pulls xehn.exe out of the release archive into dst, wherever
// the packaging put it (today: XEHN/xehn.exe).
func extractExeToFile(zipPath, dst string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("更新包无法解析：%w", err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if !strings.EqualFold(filepath.Base(f.Name), "xehn.exe") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			rc.Close()
			return err
		}
		n, copyErr := io.Copy(out, io.LimitReader(rc, updateMaxExe+1))
		rcErr := rc.Close()
		closeErr := out.Close()
		if copyErr != nil {
			os.Remove(dst)
			return copyErr
		}
		if rcErr != nil {
			os.Remove(dst)
			return rcErr
		}
		if closeErr != nil {
			os.Remove(dst)
			return closeErr
		}
		if n > updateMaxExe {
			os.Remove(dst)
			return fmt.Errorf("更新包里的程序过大（%d 字节）", n)
		}
		return nil
	}
	return fmt.Errorf("更新包里没有 xehn.exe")
}

func checkPEMagic(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var magic [2]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return err
	}
	if magic[0] != 'M' || magic[1] != 'Z' {
		return fmt.Errorf("更新包里的程序不是有效的 exe")
	}
	return nil
}

// applyUpdate swaps the staged program in. The running image is renamed first
// (allowed), then the staged file takes its place; a failure rolls the rename
// back so the install never ends up with no program at all.
func applyUpdate(exe string) error {
	backup := exe + ".old"
	_ = os.Remove(backup)
	if err := os.Rename(exe, backup); err != nil {
		return fmt.Errorf("无法替换程序（可能被其它实例占用）：%w", err)
	}
	if err := os.Rename(exe+".new", exe); err != nil {
		_ = os.Rename(backup, exe)
		return fmt.Errorf("无法写入新程序：%w", err)
	}
	return nil
}

// cleanupUpdateLeftovers runs at startup: a staged file means an earlier update
// never completed, and a backup means the swap succeeded — the new binary is
// running, so the old one can go.
func cleanupUpdateLeftovers(exe string) {
	_ = os.Remove(exe + ".new")
	_ = os.Remove(exe + ".old")
}
