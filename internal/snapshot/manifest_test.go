package snapshot

import (
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixtureManifest() Manifest {
	digest := strings.Repeat("a", 64)
	return Manifest{
		Format: "hgnc-release-audit/sources-v1", Provider: "HGNC", TaxonomyID: 9606, License: "CC0-1.0",
		Snapshots: []Release{
			{Date: "2025-01-01", Approved: File{Name: "alpha.tsv", Bytes: 9, SHA256: digest}, Withdrawn: File{Name: "alpha-history.tsv", Bytes: 10, SHA256: digest}},
			{Date: "2026-01-01", Approved: File{Name: "beta.tsv", Bytes: 9, SHA256: digest}, Withdrawn: File{Name: "beta-history.tsv", Bytes: 10, SHA256: digest}},
		},
	}
}

func TestManifestSelectsExplicitReleaseAndHashesExactBytes(t *testing.T) {
	input, err := json.Marshal(fixtureManifest())
	if err != nil {
		t.Fatal(err)
	}
	manifest, digest, err := ReadManifest(strings.NewReader(string(input) + "\n"))
	if err != nil || digest != fmt.Sprintf("%x", sha256.Sum256(append(input, '\n'))) {
		t.Fatalf("manifest byte binding failed: %s %v", digest, err)
	}
	release, err := manifest.Find("2026-01-01")
	if err != nil || release.Approved.Name != "beta.tsv" {
		t.Fatalf("wrong release %+v: %v", release, err)
	}
	if _, err := manifest.Find("2026-01-02"); err == nil {
		t.Fatal("accepted an unlisted release")
	}
}

func TestManifestRejectsMismatchedProvenance(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*Manifest)
	}{
		{"other taxonomy", func(m *Manifest) { m.TaxonomyID = 10090 }},
		{"unrecorded license", func(m *Manifest) { m.License = "" }},
		{"repeat date", func(m *Manifest) { m.Snapshots[1].Date = m.Snapshots[0].Date }},
		{"repeat path", func(m *Manifest) { m.Snapshots[1].Approved.Name = m.Snapshots[0].Approved.Name }},
		{"traversal", func(m *Manifest) { m.Snapshots[0].Approved.Name = "../outside.tsv" }},
		{"wrong digest", func(m *Manifest) { m.Snapshots[1].Withdrawn.SHA256 = "NOT_A_DIGEST" }},
		{"wrong md5 length", func(m *Manifest) { m.Snapshots[0].Approved.MD5 = "AAAA" }},
		{"wrong generation", func(m *Manifest) { m.Snapshots[0].Approved.Generation = "latest" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			m := fixtureManifest()
			test.change(&m)
			data, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := ReadManifest(strings.NewReader(string(data))); err == nil {
				t.Fatal("invalid manifest passed")
			}
		})
	}
}

func TestFileVerifiedChecksHashesAndBounds(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "archive.tsv")
	data := []byte("archive\tcontent\n")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	digest := md5.Sum(data)
	file := File{Name: "archive.tsv", Bytes: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), MD5: base64.StdEncoding.EncodeToString(digest[:])}
	if got, err := file.Verified(root); err != nil || string(got) != string(data) {
		t.Fatalf("valid archive failed: %s %v", got, err)
	}
	file.MD5 = base64.StdEncoding.EncodeToString(make([]byte, md5.Size))
	if _, err := file.Verified(root); err == nil || !strings.Contains(err.Error(), "MD5 mismatch") {
		t.Fatalf("expected provider digest error: %v", err)
	}
	file.Bytes++
	if _, err := file.Verified(root); err == nil || !strings.Contains(err.Error(), "recorded size") {
		t.Fatalf("expected size error: %v", err)
	}
}
