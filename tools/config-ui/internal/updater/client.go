package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	DefaultBaseURL         = "https://gemini-acp.rectcircle.cn"
	DefaultAssetURLPrefix  = "https://github.com/rectcircle/gemini-desktop-acp/releases/download/"
	DefaultCheckTimeout    = 8 * time.Second
	DefaultDownloadTimeout = 3 * time.Minute
)

var (
	releaseMetaPathRe = regexp.MustCompile(`^/_meta/releases/[0-9]+\.[0-9]+\.[0-9]+(?:[.-][0-9A-Za-z.-]+)?\.json$`)
	proxyPrefixRe     = regexp.MustCompile(`^https://[a-zA-Z0-9.-]+/$`)
	sha256HexRe       = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type LatestPointer struct {
	SchemaVersion   int    `json:"schemaVersion"`
	Version         string `json:"version"`
	PublishedAt     string `json:"publishedAt"`
	ReleaseMetaPath string `json:"releaseMetaPath"`
}

type AssetInfo struct {
	Filename string `json:"filename"`
	URL      string `json:"url"`
	SHA256   string `json:"sha256"`
	Size     int64  `json:"size"`
}

type ReleaseChangelog struct {
	Zh []string `json:"zh"`
	En []string `json:"en"`
}

type ReleaseMeta struct {
	SchemaVersion int              `json:"schemaVersion"`
	Version       string           `json:"version"`
	Prerelease    bool             `json:"prerelease"`
	PublishedAt   string           `json:"publishedAt"`
	ReleaseURL    string           `json:"releaseUrl"`
	Changelog     ReleaseChangelog `json:"changelog"`
	Assets        struct {
		MacOSArm64Dmg AssetInfo `json:"macosArm64Dmg"`
		MacOSArm64Tar AssetInfo `json:"macosArm64Tar"`
	} `json:"assets"`
}

type ProxyEntry struct {
	Name   string `json:"name"`
	Prefix string `json:"prefix"`
}

type Client struct {
	BaseURL         string
	AssetURLPrefix  string
	CurrentVersion  string
	HTTPClient      *http.Client
	DownloadClient  *http.Client
	AllowHTTPForDev bool
	LogFn           func(format string, args ...any)
}

func (c *Client) logf(format string, args ...any) {
	if c != nil && c.LogFn != nil {
		c.LogFn(format, args...)
	}
}

func NewClient(currentVersion string) *Client {
	return &Client{
		BaseURL:        DefaultBaseURL,
		AssetURLPrefix: DefaultAssetURLPrefix,
		CurrentVersion: strings.TrimSpace(currentVersion),
		HTTPClient: &http.Client{
			Timeout: DefaultCheckTimeout,
		},
		DownloadClient: &http.Client{
			Timeout: DefaultDownloadTimeout,
		},
	}
}

func (c *Client) userAgent() string {
	v := strings.TrimSpace(c.CurrentVersion)
	if v == "" {
		v = "0.0.0"
	}
	return "GeminiACP/" + v
}

func (c *Client) getJSON(ctx context.Context, rawURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", c.userAgent())
	req.Header.Set("Accept", "application/json")
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: DefaultCheckTimeout}
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d for %s", resp.StatusCode, rawURL)
	}
	limited := io.LimitReader(resp.Body, 1<<20) // 1 MiB cap for metadata JSON
	return json.NewDecoder(limited).Decode(out)
}

func (c *Client) FetchLatest(ctx context.Context) (LatestPointer, error) {
	base := strings.TrimRight(c.BaseURL, "/")
	var lp LatestPointer
	if err := c.getJSON(ctx, base+"/_meta/latest.json", &lp); err != nil {
		return LatestPointer{}, err
	}
	if _, err := parseSemVer(lp.Version); err != nil {
		return LatestPointer{}, fmt.Errorf("invalid latest version: %w", err)
	}
	if !releaseMetaPathRe.MatchString(lp.ReleaseMetaPath) {
		return LatestPointer{}, fmt.Errorf("invalid releaseMetaPath: %q", lp.ReleaseMetaPath)
	}
	return lp, nil
}

func (c *Client) FetchRelease(ctx context.Context, releaseMetaPath string) (ReleaseMeta, error) {
	if !releaseMetaPathRe.MatchString(releaseMetaPath) {
		return ReleaseMeta{}, fmt.Errorf("invalid releaseMetaPath: %q", releaseMetaPath)
	}
	base := strings.TrimRight(c.BaseURL, "/")
	var rm ReleaseMeta
	if err := c.getJSON(ctx, base+releaseMetaPath, &rm); err != nil {
		return ReleaseMeta{}, err
	}
	if _, err := parseSemVer(rm.Version); err != nil {
		return ReleaseMeta{}, fmt.Errorf("invalid release version: %w", err)
	}
	if rm.Assets.MacOSArm64Dmg.URL != "" {
		if err := c.validateAsset(rm.Assets.MacOSArm64Dmg); err != nil {
			return ReleaseMeta{}, err
		}
	}
	return rm, nil
}

func (c *Client) FetchProxies(ctx context.Context) ([]ProxyEntry, error) {
	base := strings.TrimRight(c.BaseURL, "/")
	var raw []ProxyEntry
	if err := c.getJSON(ctx, base+"/_meta/proxies.json", &raw); err != nil {
		return nil, err
	}
	valid := make([]ProxyEntry, 0, len(raw))
	for _, p := range raw {
		p.Name = strings.TrimSpace(p.Name)
		p.Prefix = strings.TrimSpace(p.Prefix)
		if p.Name == "" {
			continue
		}
		if c.AllowHTTPForDev {
			if !strings.HasPrefix(p.Prefix, "http://") && !strings.HasPrefix(p.Prefix, "https://") {
				continue
			}
			if !strings.HasSuffix(p.Prefix, "/") {
				continue
			}
		} else if !proxyPrefixRe.MatchString(p.Prefix) {
			continue
		}
		valid = append(valid, p)
	}
	return valid, nil
}

func (c *Client) validateAsset(a AssetInfo) error {
	prefix := c.AssetURLPrefix
	if prefix == "" {
		prefix = DefaultAssetURLPrefix
	}
	if !strings.HasPrefix(a.URL, prefix) {
		return fmt.Errorf("asset URL outside allowed prefix: %q", a.URL)
	}
	if strings.TrimSpace(a.Filename) == "" || strings.Contains(a.Filename, "/") || strings.Contains(a.Filename, "..") {
		return fmt.Errorf("invalid asset filename: %q", a.Filename)
	}
	if !sha256HexRe.MatchString(strings.ToLower(strings.TrimSpace(a.SHA256))) {
		return fmt.Errorf("invalid asset sha256: %q", a.SHA256)
	}
	return nil
}

type DownloadProgress struct {
	DownloadedBytes int64  `json:"downloaded_bytes"`
	TotalBytes      int64  `json:"total_bytes"`
	SourceName      string `json:"source_name"`
}

// DownloadAndVerify downloads asset into destDir via proxies (falling back to direct URL),
// verifies SHA-256 against asset.SHA256, and atomically renames from .part on success.
func (c *Client) DownloadAndVerify(
	ctx context.Context,
	asset AssetInfo,
	proxies []ProxyEntry,
	destDir string,
	onProgress func(DownloadProgress),
) (string, string, error) {
	if err := c.validateAsset(asset); err != nil {
		return "", "", err
	}
	expectedSHA := strings.ToLower(strings.TrimSpace(asset.SHA256))
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", "", err
	}
	finalPath := filepath.Join(destDir, asset.Filename)
	// Reuse existing file if SHA-256 already matches.
	if ok, _ := VerifyFileSHA256(finalPath, expectedSHA); ok {
		return finalPath, "cached", nil
	}

	type candidate struct {
		name string
		url  string
	}
	candidates := make([]candidate, 0, len(proxies)+1)
	for _, p := range proxies {
		candidates = append(candidates, candidate{
			name: p.Name,
			url:  p.Prefix + asset.URL,
		})
	}
	candidates = append(candidates, candidate{
		name: "GitHub",
		url:  asset.URL,
	})

	dlClient := c.DownloadClient
	if dlClient == nil {
		dlClient = &http.Client{Timeout: DefaultDownloadTimeout}
	}

	var errs []string
	partPath := finalPath + ".part"
	for _, cand := range candidates {
		if ctx.Err() != nil {
			_ = os.Remove(partPath)
			return "", "", ctx.Err()
		}
		err := c.downloadSingle(ctx, dlClient, cand.name, cand.url, partPath, expectedSHA, asset.Size, onProgress)
		if err == nil {
			if renameErr := os.Rename(partPath, finalPath); renameErr != nil {
				_ = os.Remove(partPath)
				return "", "", renameErr
			}
			return finalPath, cand.name, nil
		}
		_ = os.Remove(partPath)
		c.logf("download candidate failed source=%s err=%v", cand.name, err)
		errs = append(errs, fmt.Sprintf("%s: %v", cand.name, err))
	}
	return "", "", errors.New("all download sources failed: " + strings.Join(errs, "; "))
}

func (c *Client) downloadSingle(
	ctx context.Context,
	dlClient *http.Client,
	sourceName string,
	rawURL string,
	partPath string,
	expectedSHA string,
	expectedSize int64,
	onProgress func(DownloadProgress),
) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", c.userAgent())
	resp, err := dlClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	total := resp.ContentLength
	if total <= 0 {
		total = expectedSize
	}
	hasher := sha256.New()
	buf := make([]byte, 32*1024)
	var written int64
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if _, wErr := f.Write(chunk); wErr != nil {
				return wErr
			}
			_, _ = hasher.Write(chunk)
			written += int64(n)
			if onProgress != nil {
				onProgress(DownloadProgress{
					DownloadedBytes: written,
					TotalBytes:      total,
					SourceName:      sourceName,
				})
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if actualSHA != expectedSHA {
		return fmt.Errorf("sha256 mismatch: expected %s, got %s", expectedSHA, actualSHA)
	}
	return nil
}

func VerifyFileSHA256(path string, expectedHex string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, err
	}
	return hex.EncodeToString(h.Sum(nil)) == strings.ToLower(strings.TrimSpace(expectedHex)), nil
}
