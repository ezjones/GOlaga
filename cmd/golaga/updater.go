package main

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// version is set at build time via -ldflags "-X main.version=vX.Y.Z".
var version = "dev"

const (
	releaseRepo       = "ezjones/GOlaga"
	releaseLatestURL  = "https://github.com/" + releaseRepo + "/releases/latest"
	releaseDownPrefix = "https://github.com/" + releaseRepo + "/releases/download"
)

type updatePhase uint8

const (
	updateIdle updatePhase = iota
	updateChecking
	updateAvailable
	updateUpToDate
	updateDownloading
	updateDone
	updateFailed
)

type updateSnapshot struct {
	phase   updatePhase
	latest  string
	message string
}

// Updater checks GitHub releases in the background and performs atomic self-updates.
type Updater struct {
	mu           sync.RWMutex
	phase        updatePhase
	latest       string
	message      string
	updatedExe   string
	shouldReexec bool

	// Overridable for tests
	httpClient   *http.Client
	latestURL    string
	downloadBase string
	currentVer   string
	goos         string
	goarch       string
	exePathFn    func() (string, error)
}

func NewUpdater() *Updater {
	return &Updater{
		phase:        updateIdle,
		httpClient:   &http.Client{Timeout: 8 * time.Second},
		latestURL:    releaseLatestURL,
		downloadBase: releaseDownPrefix,
		currentVer:   version,
		goos:         runtime.GOOS,
		goarch:       runtime.GOARCH,
		exePathFn:    resolveExecutablePath,
	}
}

func (u *Updater) Snapshot() updateSnapshot {
	if u == nil {
		return updateSnapshot{}
	}
	u.mu.RLock()
	defer u.mu.RUnlock()
	return updateSnapshot{
		phase:   u.phase,
		latest:  u.latest,
		message: u.message,
	}
}

// ReexecPath returns the updated binary path once a self-update completes and is ready to relaunch.
func (u *Updater) ReexecPath() (string, bool) {
	if u == nil {
		return "", false
	}
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.updatedExe, u.shouldReexec
}

// StartCheck queries the latest release tag asynchronously without blocking startup.
func (u *Updater) StartCheck() {
	if u == nil {
		return
	}
	u.mu.Lock()
	if u.phase != updateIdle {
		u.mu.Unlock()
		return
	}
	u.phase = updateChecking
	u.mu.Unlock()

	go u.checkNow()
}

func (u *Updater) checkNow() {
	client := &http.Client{Timeout: 4 * time.Second}
	if u.httpClient != nil {
		client = u.httpClient
	}
	req, err := http.NewRequest(http.MethodGet, u.latestURL, nil)
	if err != nil {
		u.setPhase(updateIdle, "", "")
		return
	}
	req.Header.Set("User-Agent", "GOlaga/"+u.currentVer)
	resp, err := client.Do(req)
	if err != nil {
		u.setPhase(updateIdle, "", "")
		return
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		u.setPhase(updateIdle, "", "")
		return
	}

	tag := extractTagFromURL(resp.Request.URL.String())
	if !isValidSemver(tag) {
		u.setPhase(updateIdle, "", "")
		return
	}

	if isNewerVersion(tag, u.currentVer) {
		u.setPhase(updateAvailable, tag, "")
	} else {
		u.setPhase(updateUpToDate, tag, "")
	}
}

// StartUpdate begins downloading, verifying, and replacing the current binary in the background.
func (u *Updater) StartUpdate() {
	if u == nil {
		return
	}
	u.mu.Lock()
	if (u.phase != updateAvailable && u.phase != updateFailed) || u.latest == "" {
		u.mu.Unlock()
		return
	}
	tag := u.latest
	u.phase = updateDownloading
	u.message = "DOWNLOADING " + tag + "..."
	u.mu.Unlock()

	go u.applyUpdate(tag)
}

func (u *Updater) applyUpdate(tag string) {
	exePath, err := u.exePathFn()
	if err != nil {
		u.setPhase(updateFailed, tag, "cannot locate binary")
		return
	}

	ext := ".tar.gz"
	binName := "golaga"
	if u.goos == "windows" {
		ext = ".zip"
		binName = "golaga.exe"
	}
	archiveName := fmt.Sprintf("golaga_%s_%s_%s%s", tag, u.goos, u.goarch, ext)
	base := strings.TrimRight(u.downloadBase, "/") + "/" + tag

	archiveBytes, err := u.downloadBytes(base + "/" + archiveName)
	if err != nil {
		u.setPhase(updateFailed, tag, "download failed")
		return
	}

	u.setPhase(updateDownloading, tag, "VERIFYING CHECKSUM...")
	checksumBytes, err := u.downloadBytes(base + "/checksums.txt")
	if err != nil {
		u.setPhase(updateFailed, tag, "checksum fetch failed")
		return
	}
	expectedHash := lookupChecksum(checksumBytes, archiveName)
	if expectedHash == "" {
		u.setPhase(updateFailed, tag, "checksum missing")
		return
	}
	sum := sha256.Sum256(archiveBytes)
	actualHash := hex.EncodeToString(sum[:])
	if !strings.EqualFold(actualHash, expectedHash) {
		u.setPhase(updateFailed, tag, "checksum mismatch")
		return
	}

	u.setPhase(updateDownloading, tag, "INSTALLING "+tag+"...")
	var binData []byte
	if ext == ".zip" {
		binData, err = extractFromZip(archiveBytes, binName)
	} else {
		binData, err = extractFromTarGz(archiveBytes, binName)
	}
	if err != nil {
		u.setPhase(updateFailed, tag, "extract failed")
		return
	}

	if err := replaceExecutable(exePath, binData, u.goos == "windows"); err != nil {
		u.setPhase(updateFailed, tag, err.Error())
		return
	}

	u.mu.Lock()
	u.phase = updateDone
	u.latest = tag
	u.updatedExe = exePath
	if supportsReexec() {
		u.message = "UPDATED TO " + tag + "! RESTARTING..."
		u.shouldReexec = true
	} else {
		u.message = "UPDATED TO " + tag + "! PRESS Q & RELAUNCH"
	}
	u.mu.Unlock()
}

func (u *Updater) setPhase(p updatePhase, latest, msg string) {
	u.mu.Lock()
	u.phase = p
	if latest != "" {
		u.latest = latest
	}
	u.message = msg
	u.mu.Unlock()
}

func (u *Updater) downloadBytes(url string) ([]byte, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	if u.httpClient != nil {
		client = u.httpClient
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "GOlaga/"+u.currentVer)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("http %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 32<<20))
}

func resolveExecutablePath() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	if realPath, err := filepath.EvalSymlinks(p); err == nil {
		return realPath, nil
	}
	return p, nil
}

func replaceExecutable(exePath string, binData []byte, isWindows bool) error {
	dir := filepath.Dir(exePath)
	tmpFile, err := os.CreateTemp(dir, ".golaga-update-*")
	if err != nil {
		return fmt.Errorf("no write access to %s", dir)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(binData); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write failed")
	}
	if err := tmpFile.Chmod(0o755); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("chmod failed")
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close failed")
	}

	if isWindows {
		oldPath := exePath + ".old"
		_ = os.Remove(oldPath)
		if err := os.Rename(exePath, oldPath); err != nil {
			return fmt.Errorf("swap failed")
		}
		if err := os.Rename(tmpPath, exePath); err != nil {
			_ = os.Rename(oldPath, exePath)
			return fmt.Errorf("replace failed")
		}
		cleanup = false
		return nil
	}

	if err := os.Rename(tmpPath, exePath); err != nil {
		return fmt.Errorf("replace failed")
	}
	cleanup = false
	return nil
}

func extractFromTarGz(data []byte, targetName string) ([]byte, error) {
	gr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if filepath.Base(hdr.Name) == targetName && hdr.Typeflag == tar.TypeReg {
			return io.ReadAll(io.LimitReader(tr, 32<<20))
		}
	}
	return nil, fmt.Errorf("%s not found in archive", targetName)
}

func extractFromZip(data []byte, targetName string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if filepath.Base(f.Name) == targetName && !f.FileInfo().IsDir() {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(io.LimitReader(rc, 32<<20))
		}
	}
	return nil, fmt.Errorf("%s not found in zip", targetName)
}

func lookupChecksum(checksumFile []byte, filename string) string {
	sc := bufio.NewScanner(bytes.NewReader(checksumFile))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && fields[1] == filename {
			return fields[0]
		}
	}
	return ""
}

func extractTagFromURL(rawURL string) string {
	trimmed := strings.TrimRight(rawURL, "/")
	idx := strings.LastIndex(trimmed, "/")
	if idx < 0 {
		return ""
	}
	return trimmed[idx+1:]
}

func parseSemver(v string) (major, minor, patch int, ok bool) {
	v = strings.TrimSpace(strings.TrimPrefix(v, "v"))
	if dash := strings.IndexByte(v, '-'); dash >= 0 {
		v = v[:dash]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return 0, 0, 0, false
	}
	a, err1 := strconv.Atoi(parts[0])
	b, err2 := strconv.Atoi(parts[1])
	c, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || a < 0 || b < 0 || c < 0 {
		return 0, 0, 0, false
	}
	return a, b, c, true
}

func isValidSemver(v string) bool {
	_, _, _, ok := parseSemver(v)
	return ok
}

// isNewerVersion reports whether candidate is strictly newer than current.
// A local "dev" build is always treated as older than any valid release tag.
func isNewerVersion(candidate, current string) bool {
	cmaj, cmin, cpat, ok := parseSemver(candidate)
	if !ok {
		return false
	}
	maj, min, pat, curOK := parseSemver(current)
	if !curOK {
		return true
	}
	if cmaj != maj {
		return cmaj > maj
	}
	if cmin != min {
		return cmin > min
	}
	return cpat > pat
}
