// Package snapshot verifies local HGNC archive inputs before table interpretation.
package snapshot

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"
	"unicode/utf8"
)

const maxManifestBytes = 64 * 1024
const maxSourceBytes = 64 * 1024 * 1024

var lowerDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)
var sourceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
var generation = regexp.MustCompile(`^[0-9]{1,20}$`)

type File struct {
	Name       string `json:"file"`
	Generation string `json:"generation,omitempty"`
	Bytes      int64  `json:"bytes"`
	SHA256     string `json:"sha256"`
	MD5        string `json:"md5Base64,omitempty"`
}

type Release struct {
	Date      string `json:"date"`
	Approved  File   `json:"approved"`
	Withdrawn File   `json:"withdrawn"`
}

type Manifest struct {
	Format     string    `json:"format"`
	Provider   string    `json:"provider"`
	TaxonomyID int       `json:"taxonomyId"`
	License    string    `json:"license"`
	Archive    string    `json:"archive,omitempty"`
	LicenseURL string    `json:"licenseUrl,omitempty"`
	Snapshots  []Release `json:"snapshots"`
}

// ReadManifest requires an explicit manifest for human HGNC data. The URL
// fields are provenance metadata only. This package performs no network access.
func ReadManifest(reader io.Reader) (Manifest, string, error) {
	var manifest Manifest
	raw, err := io.ReadAll(io.LimitReader(reader, maxManifestBytes+1))
	if err != nil {
		return manifest, "", err
	}
	if len(raw) > maxManifestBytes || !utf8.Valid(raw) {
		return manifest, "", errors.New("source manifest is too large or not UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return manifest, "", fmt.Errorf("invalid source manifest: %w", err)
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return manifest, "", errors.New("expected a single source manifest JSON object")
	}
	if err := manifest.validate(); err != nil {
		return manifest, "", err
	}
	digest := sha256.Sum256(raw)
	return manifest, hex.EncodeToString(digest[:]), nil
}

func (manifest Manifest) validate() error {
	if manifest.Format != "hgnc-release-audit/sources-v1" || manifest.Provider != "HGNC" || manifest.TaxonomyID != 9606 || manifest.License != "CC0-1.0" {
		return errors.New("expected an HGNC human CC0 source manifest (hgnc-release-audit/sources-v1)")
	}
	if len(manifest.Snapshots) < 2 || len(manifest.Snapshots) > 64 {
		return errors.New("source manifest must contain 2–64 releases")
	}
	dates := make(map[string]bool)
	files := make(map[string]bool)
	for _, snapshot := range manifest.Snapshots {
		if _, err := time.Parse(time.DateOnly, snapshot.Date); err != nil || dates[snapshot.Date] {
			return fmt.Errorf("invalid or repeated release date %q", snapshot.Date)
		}
		dates[snapshot.Date] = true
		for _, file := range []File{snapshot.Approved, snapshot.Withdrawn} {
			if err := file.validate(); err != nil {
				return fmt.Errorf("release %s: %w", snapshot.Date, err)
			}
			if files[file.Name] {
				return fmt.Errorf("source filename reused: %q", file.Name)
			}
			files[file.Name] = true
		}
	}
	return nil
}

func (file File) validate() error {
	if !sourceName.MatchString(file.Name) || !filepath.IsLocal(file.Name) || file.Bytes < 1 || file.Bytes > maxSourceBytes || !lowerDigest.MatchString(file.SHA256) {
		return fmt.Errorf("invalid filename, size, or SHA-256 for %q", file.Name)
	}
	if file.Generation != "" && !generation.MatchString(file.Generation) {
		return fmt.Errorf("invalid object generation for %q", file.Name)
	}
	if file.MD5 != "" {
		decoded, err := base64.StdEncoding.DecodeString(file.MD5)
		if err != nil || len(decoded) != md5.Size || base64.StdEncoding.EncodeToString(decoded) != file.MD5 {
			return fmt.Errorf("invalid provider MD5 for %q", file.Name)
		}
	}
	return nil
}

func (manifest Manifest) Find(date string) (Release, error) {
	for _, release := range manifest.Snapshots {
		if release.Date == date {
			return release, nil
		}
	}
	return Release{}, fmt.Errorf("release %q is absent from the source manifest", date)
}

// Verified reads only within the selected source directory. SHA-256 is checked
// before the data is parsed. Optional provider MD5 is additional provenance.
func (file File) Verified(root *os.Root) ([]byte, error) {
	if err := file.validate(); err != nil {
		return nil, err
	}
	source, err := root.Open(file.Name)
	if err != nil {
		return nil, err
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() != file.Bytes {
		return nil, fmt.Errorf("file %q is not a regular file with the recorded size", file.Name)
	}
	data, err := io.ReadAll(io.LimitReader(source, file.Bytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != file.Bytes {
		return nil, fmt.Errorf("wrong byte count in %q", file.Name)
	}
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != file.SHA256 {
		return nil, fmt.Errorf("SHA-256 mismatch in %q", file.Name)
	}
	if file.MD5 != "" {
		providerDigest := md5.Sum(data)
		if base64.StdEncoding.EncodeToString(providerDigest[:]) != file.MD5 {
			return nil, fmt.Errorf("provider MD5 mismatch in %q", file.Name)
		}
	}
	return data, nil
}
