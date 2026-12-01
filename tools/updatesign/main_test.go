package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aead.dev/minisign"
	"motty/internal/update"
	"motty/internal/updatesign"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSignVerifyAndManifestRoundTrip(t *testing.T) {
	dir := t.TempDir()
	keyDir := t.TempDir()
	keyPath := filepath.Join(keyDir, "updater.key")
	pubPath := filepath.Join(keyDir, "updater.pub")

	publicKey, privateKey, err := minisign.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	privateText, err := privateKey.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	publicText, err := publicKey.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, privateText, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pubPath, publicText, 0o644); err != nil {
		t.Fatal(err)
	}

	setupName := "motty-1.2.3-windows-amd64-setup.exe"
	zipName := "motty-1.2.3-windows-amd64.zip"
	setupBody := []byte("fake windows installer bytes")
	zipBody := []byte("fake windows portable zip bytes")
	if err := os.WriteFile(filepath.Join(dir, setupName), setupBody, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, zipName), zipBody, 0o644); err != nil {
		t.Fatal(err)
	}
	notesPath := filepath.Join(keyDir, "1.2.3.md")
	if err := os.WriteFile(notesPath, []byte("## Notes\r\n\r\n- Online update\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := sign([]string{"-key", keyPath, "-version", "1.2.3", "-dir", dir}); err != nil {
		t.Fatalf("sign: %v", err)
	}
	if err := verify([]string{"-version", "1.2.3", "-dir", dir, "-pubkey", pubPath}); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := manifest([]string{"-version", "1.2.3", "-dir", dir, "-repo", "zhaoshihang/motty", "-notes", notesPath, "-pubkey", pubPath}); err != nil {
		t.Fatalf("manifest: %v", err)
	}

	rawManifest, err := os.ReadFile(filepath.Join(dir, "latest.json"))
	if err != nil {
		t.Fatal(err)
	}

	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://github.com/zhaoshihang/motty/releases/latest/download/latest.json" {
			t.Fatalf("unexpected request: %s", r.URL)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Body:       io.NopCloser(strings.NewReader(string(rawManifest))),
		}, nil
	})}

	release, err := update.CheckPackageFrom(context.Background(), client, "windows", "amd64", update.PackageArchive, update.SourceCustom, update.DefaultCustomAddress)
	if err != nil {
		t.Fatalf("CheckPackageFrom setup: %v", err)
	}
	if release.Version != "1.2.3" || release.Notes != "## Notes\n\n- Online update" ||
		release.Asset.Name != setupName ||
		release.Asset.URL != "https://github.com/zhaoshihang/motty/releases/download/v1.2.3/"+setupName ||
		release.Asset.Size != int64(len(setupBody)) || !release.Asset.Signed() {
		t.Fatalf("unexpected setup release: %+v", release)
	}
	if err := updatesign.VerifyFile(publicKey, filepath.Join(dir, setupName), release.Asset.Signature, release.Version, release.Asset.Name); err != nil {
		t.Fatalf("VerifyFile setup: %v", err)
	}

	portable, err := update.CheckPackageFrom(context.Background(), client, "windows", "amd64", update.PackagePortable, update.SourceCustom, update.DefaultCustomAddress)
	if err != nil {
		t.Fatalf("CheckPackageFrom portable: %v", err)
	}
	if portable.Asset.Name != zipName ||
		portable.Asset.URL != "https://github.com/zhaoshihang/motty/releases/download/v1.2.3/"+zipName ||
		portable.Asset.Size != int64(len(zipBody)) || !portable.Asset.Signed() {
		t.Fatalf("unexpected portable release: %+v", portable)
	}
	if err := updatesign.VerifyFile(publicKey, filepath.Join(dir, zipName), portable.Asset.Signature, portable.Version, portable.Asset.Name); err != nil {
		t.Fatalf("VerifyFile portable: %v", err)
	}
}
