package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestIsNewerVersion(t *testing.T) {
	cases := []struct {
		cand, cur string
		want      bool
	}{
		{"v0.2.2", "v0.2.1", true},
		{"v0.10.0", "v0.2.1", true},
		{"v1.0.0", "v0.9.9", true},
		{"v0.2.1", "dev", true},
		{"v0.2.1", "v0.2.1", false},
		{"v0.2.0", "v0.2.1", false},
		{"latest", "v0.2.1", false},
		{"", "v0.2.1", false},
	}
	for _, tc := range cases {
		if got := isNewerVersion(tc.cand, tc.cur); got != tc.want {
			t.Errorf("isNewerVersion(%q, %q) = %v, want %v", tc.cand, tc.cur, got, tc.want)
		}
	}
}

func TestKeyUpdateParsing(t *testing.T) {
	evs, rem := parseKeys([]byte("gG\x1b[103;1:1u\x1b[71;34;71;1;0;1_"))
	if len(rem) != 0 || len(evs) != 4 {
		t.Fatalf("expected 4 KeyUpdate events, got %d (%+v) rem=%q", len(evs), evs, rem)
	}
	for i, ev := range evs {
		if ev.Kind != KeyUpdate {
			t.Errorf("event[%d].Kind = %v, want KeyUpdate", i, ev.Kind)
		}
	}
}

func TestUpdaterCheckAndApplyTarGz(t *testing.T) {
	newBin := []byte("#!/bin/sh\necho golaga-v9.9.9\n")
	var tarBuf bytes.Buffer
	gz := gzip.NewWriter(&tarBuf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{
		Name: "golaga",
		Mode: 0o755,
		Size: int64(len(newBin)),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(newBin); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	archiveData := tarBuf.Bytes()
	sum := sha256.Sum256(archiveData)
	archiveName := "golaga_v9.9.9_linux_amd64.tar.gz"
	checksumTxt := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), archiveName)

	mux := http.NewServeMux()
	mux.HandleFunc("/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/releases/tag/v9.9.9", http.StatusFound)
	})
	mux.HandleFunc("/releases/tag/v9.9.9", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/releases/download/v9.9.9/"+archiveName, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archiveData)
	})
	mux.HandleFunc("/releases/download/v9.9.9/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(checksumTxt))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmpDir := t.TempDir()
	fakeExe := filepath.Join(tmpDir, "golaga")
	if err := os.WriteFile(fakeExe, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	u := &Updater{
		httpClient:   srv.Client(),
		latestURL:    srv.URL + "/releases/latest",
		downloadBase: srv.URL + "/releases/download",
		currentVer:   "v0.2.1",
		goos:         "linux",
		goarch:       "amd64",
		exePathFn:    func() (string, error) { return fakeExe, nil },
	}

	u.checkNow()
	snap := u.Snapshot()
	if snap.phase != updateAvailable || snap.latest != "v9.9.9" {
		t.Fatalf("expected updateAvailable v9.9.9, got %+v", snap)
	}

	u.applyUpdate("v9.9.9")
	snap = u.Snapshot()
	if snap.phase != updateDone {
		t.Fatalf("expected updateDone, got %+v", snap)
	}

	gotBytes, err := os.ReadFile(fakeExe)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotBytes, newBin) {
		t.Fatalf("binary was not replaced: got %q, want %q", gotBytes, newBin)
	}
}
