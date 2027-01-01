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
	"sync"
	"sync/atomic"
	"time"
)

const (
	DefaultBaseURL            = "https://gemini-acp.rectcircle.cn"
	DefaultAssetURLPrefix     = "https://github.com/rectcircle/gemini-desktop-acp/releases/download/"
	DefaultCheckTimeout       = 8 * time.Second
	DefaultDownloadTimeout    = 3 * time.Minute
	DefaultDownloadRaceWindow = 3 * time.Second
)

var (
	releaseMetaPathRe = regexp.MustCompile(`^/_meta/releases/[0-9]+\.[0-9]+\.[0-9]+(?:[.-][0-9A-Za-z.-]+)?\.json$`)
	proxyPrefixRe     = regexp.MustCompile(`^https://[a-zA-Z0-9.-]+/$`)
	sha256HexRe       = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type LatestPointer struct {
	SchemaVersion   int    `json:"schemaVersion"`
	Version         string `json:"version"`
	Build           string `json:"build,omitempty"`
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
	Build         string           `json:"build,omitempty"`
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
	RaceWindow      time.Duration
	AllowHTTPForDev bool
	LogFn           func(format string, args ...any)
}

func (c *Client) raceWindow() time.Duration {
	if c != nil && c.RaceWindow > 0 {
		return c.RaceWindow
	}
	return DefaultDownloadRaceWindow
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

type downloadCandidate struct {
	name string
	url  string
}

type raceResult struct {
	idx      int
	partPath string
	err      error
}

// DownloadAndVerify downloads asset into destDir by racing all candidate sources
// (proxies + direct GitHub URL) concurrently. After a short racing window (default 3s),
// the fastest active stream (most bytes downloaded) is kept and all slower streams are
// cancelled immediately with their independent temp .part files cleaned up. If the winning
// stream later fails or fails SHA-256 verification, it cleans up and falls back to remaining
// candidates. Only a SHA-256-verified temp file is atomically renamed to the final path.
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

	candidates := make([]downloadCandidate, 0, len(proxies)+1)
	seenURLs := make(map[string]struct{}, len(proxies)+1)
	for _, p := range proxies {
		u := p.Prefix + asset.URL
		if _, dup := seenURLs[u]; dup {
			continue
		}
		seenURLs[u] = struct{}{}
		candidates = append(candidates, downloadCandidate{
			name: p.Name,
			url:  u,
		})
	}
	if _, dup := seenURLs[asset.URL]; !dup {
		candidates = append(candidates, downloadCandidate{
			name: "GitHub",
			url:  asset.URL,
		})
	}

	dlClient := c.DownloadClient
	if dlClient == nil {
		dlClient = &http.Client{Timeout: DefaultDownloadTimeout}
	}

	var errs []string
	pool := candidates
	for len(pool) > 0 {
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		winPartPath, winName, fallbackPool, batchErrs, ctxErr := c.runRaceBatch(
			ctx, dlClient, pool, destDir, asset, expectedSHA, onProgress,
		)
		if ctxErr != nil {
			return "", "", ctxErr
		}
		if winPartPath != "" {
			if renameErr := os.Rename(winPartPath, finalPath); renameErr != nil {
				_ = os.Remove(winPartPath)
				return "", "", renameErr
			}
			return finalPath, winName, nil
		}
		errs = append(errs, batchErrs...)
		pool = fallbackPool
	}
	return "", "", errors.New("all download sources failed: " + strings.Join(errs, "; "))
}

func (c *Client) runRaceBatch(
	ctx context.Context,
	dlClient *http.Client,
	batch []downloadCandidate,
	destDir string,
	asset AssetInfo,
	expectedSHA string,
	onProgress func(DownloadProgress),
) (winPartPath string, winName string, fallbackPool []downloadCandidate, batchErrs []string, ctxErr error) {
	n := len(batch)
	cancels := make([]context.CancelFunc, n)
	downloaded := make([]atomic.Int64, n)
	active := make([]bool, n)
	failed := make([]error, n)
	cancelledByRace := make([]bool, n)

	doneCh := make(chan raceResult, n)
	firstByteCh := make(chan int, n)

	var progMu sync.Mutex
	winnerIdx := -1
	var lastReported int64

	for i, cand := range batch {
		candCtx, candCancel := context.WithCancel(ctx)
		cancels[i] = candCancel
		active[i] = true

		idx := i
		candidate := cand
		go func() {
			defer candCancel()
			partPath, err := c.downloadSingleToTemp(
				candCtx,
				dlClient,
				candidate.name,
				candidate.url,
				destDir,
				asset.Filename,
				expectedSHA,
				asset.Size,
				func(p DownloadProgress) {
					prev := downloaded[idx].Swap(p.DownloadedBytes)
					if prev == 0 && p.DownloadedBytes > 0 {
						select {
						case firstByteCh <- idx:
						default:
						}
					}
					if onProgress == nil {
						return
					}
					progMu.Lock()
					shouldEmit := false
					if winnerIdx == -1 {
						if p.DownloadedBytes > lastReported {
							lastReported = p.DownloadedBytes
							shouldEmit = true
						}
					} else if winnerIdx == idx {
						lastReported = p.DownloadedBytes
						shouldEmit = true
					}
					progMu.Unlock()
					if shouldEmit {
						onProgress(p)
					}
				},
			)
			doneCh <- raceResult{idx: idx, partPath: partPath, err: err}
		}()
	}

	var timer *time.Timer
	var timerC <-chan time.Time
	if n > 1 {
		timer = time.NewTimer(c.raceWindow())
		defer timer.Stop()
		timerC = timer.C
	}

	cancelOthers := func(keepIdx int, markRaceCancelled bool) {
		for j := 0; j < n; j++ {
			if j == keepIdx || !active[j] {
				continue
			}
			if markRaceCancelled {
				cancelledByRace[j] = true
			}
			cancels[j]()
		}
	}

	winnerSelected := false
	waitingForFirstByte := false
	selectWinner := func(idx int) {
		winnerSelected = true
		waitingForFirstByte = false
		progMu.Lock()
		winnerIdx = idx
		progMu.Unlock()
		cancelOthers(idx, true)
		c.logf("download race winner selected source=%s bytes=%d", batch[idx].name, downloaded[idx].Load())
	}

	remaining := n
	ctxDoneCh := ctx.Done()
	for remaining > 0 {
		select {
		case res := <-doneCh:
			remaining--
			active[res.idx] = false
			if res.err == nil {
				if winPartPath == "" {
					winPartPath = res.partPath
					winName = batch[res.idx].name
					if timer != nil {
						timer.Stop()
						timerC = nil
					}
					cancelOthers(res.idx, false)
				} else if res.partPath != "" {
					_ = os.Remove(res.partPath)
				}
			} else {
				if !cancelledByRace[res.idx] {
					failed[res.idx] = res.err
					c.logf("download candidate failed source=%s err=%v", batch[res.idx].name, res.err)
				}
			}

		case <-timerC:
			timerC = nil
			if winPartPath == "" && !winnerSelected {
				bestIdx := -1
				var bestBytes int64
				for j := 0; j < n; j++ {
					if !active[j] {
						continue
					}
					b := downloaded[j].Load()
					if b > bestBytes {
						bestBytes = b
						bestIdx = j
					}
				}
				if bestIdx >= 0 && bestBytes > 0 {
					selectWinner(bestIdx)
				} else {
					waitingForFirstByte = true
				}
			}

		case idx := <-firstByteCh:
			if waitingForFirstByte && winPartPath == "" && !winnerSelected && active[idx] {
				selectWinner(idx)
			}

		case <-ctxDoneCh:
			ctxDoneCh = nil
			if timer != nil {
				timer.Stop()
				timerC = nil
			}
			for j := 0; j < n; j++ {
				cancels[j]()
			}
		}
	}

	if ctx.Err() != nil {
		if winPartPath != "" {
			_ = os.Remove(winPartPath)
		}
		return "", "", nil, nil, ctx.Err()
	}
	if winPartPath != "" {
		return winPartPath, winName, nil, nil, nil
	}

	for j := 0; j < n; j++ {
		if cancelledByRace[j] {
			fallbackPool = append(fallbackPool, batch[j])
		} else if failed[j] != nil {
			batchErrs = append(batchErrs, fmt.Sprintf("%s: %v", batch[j].name, failed[j]))
		}
	}
	return "", "", fallbackPool, batchErrs, nil
}

func (c *Client) downloadSingleToTemp(
	ctx context.Context,
	dlClient *http.Client,
	sourceName string,
	rawURL string,
	destDir string,
	filename string,
	expectedSHA string,
	expectedSize int64,
	onProgress func(DownloadProgress),
) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", c.userAgent())
	resp, err := dlClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	f, err := os.CreateTemp(destDir, "."+filename+"-race-*.part")
	if err != nil {
		return "", err
	}
	partPath := f.Name()
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(partPath)
	}
	_ = f.Chmod(0o644)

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
				cleanup()
				return "", wErr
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
			cleanup()
			return "", readErr
		}
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(partPath)
		return "", err
	}
	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if actualSHA != expectedSHA {
		_ = os.Remove(partPath)
		return "", fmt.Errorf("sha256 mismatch: expected %s, got %s", expectedSHA, actualSHA)
	}
	return partPath, nil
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
