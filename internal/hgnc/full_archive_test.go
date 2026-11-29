package hgnc

import (
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"testing"
)

type archivePin struct {
	name        string
	bytes       int64
	sha256      string
	providerMD5 string
}

func openPinnedArchive(t *testing.T, dir string, pin archivePin) *os.File {
	t.Helper()
	file, err := os.Open(filepath.Join(dir, pin.name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	sha := sha256.New()
	provider := md5.New() // Compared to HGNC's GCS checksum, in addition to SHA-256.
	count, err := io.Copy(io.MultiWriter(sha, provider), io.LimitReader(file, pin.bytes+1))
	if err != nil {
		t.Fatal(err)
	}
	if count != pin.bytes || hex.EncodeToString(sha.Sum(nil)) != pin.sha256 || base64.StdEncoding.EncodeToString(provider.Sum(nil)) != pin.providerMD5 {
		t.Fatalf("archive %s: bytes or checksum differ from the pinned provider object", pin.name)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	return file
}

// TestFullArchives is opt-in and opens only named local HGNC archive files.
// The independent count and lookup assertions use the HGNC quarterly objects
// also captured by the pilot, with additional identifiers outside that pilot.
func TestFullArchives(t *testing.T) {
	dir := os.Getenv("HGNC_FULL_ARCHIVE_DIR")
	if dir == "" {
		t.Skip("set HGNC_FULL_ARCHIVE_DIR to the four local generation-pinned files")
	}
	for _, tc := range []struct {
		name                      string
		approved, withdrawn       archivePin
		approvedRows, withdrawals int
		additionalCase            Finding
	}{
		{
			name:         "2024-10-01",
			approved:     archivePin{"hgnc_complete_set_2024-10-01.txt", 16204004, "517a9f4e3dff5a2d5b4fe806f955a2714797a2877b43efd0a6baa0ac4f1ecb6e", "xmDUj+LCxK+ef9lpRiDDxA=="},
			withdrawn:    archivePin{"withdrawn_2024-10-01.tsv", 253407, "c31dddc1d51163bcb4df3fbcfb3f8a7107eb9e36e057e9a7cfc373205691d8a7", "euFCNWkXyVSOclRx7HnJhg=="},
			approvedRows: 43882,
			withdrawals:  5200,
			additionalCase: Finding{
				State: StateUnique, Matches: []Match{{ID: "HGNC:37627", Symbol: "FAM197Y10", MatchedBy: []string{"stable_id"}}},
			},
		},
		{
			name:         "2026-10-06",
			approved:     archivePin{"hgnc_complete_set_2026-10-06.tsv", 16973125, "8bf6f686e640dbc864a346484626953621b0500d900d26cd085a35c2782d725d", "r0P9VqZK1XwPzHLW72XlFg=="},
			withdrawn:    archivePin{"withdrawn_2026-10-06.tsv", 258994, "9328a7361ed5149bf7901cae52c6c30b832b8ec55af22146ea296081278a3140", "wH6r6/xyhMcIzAlrt4LfUQ=="},
			approvedRows: 45233,
			withdrawals:  5291,
			additionalCase: Finding{
				State: StateWithdrawn, Matches: []Match{},
				Withdrawal: &Withdrawal{ID: "HGNC:37627", Symbol: "FAM197Y10", Status: "Entry Withdrawn", Replacements: []Replacement{}},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			release, err := Load(openPinnedArchive(t, dir, tc.approved), openPinnedArchive(t, dir, tc.withdrawn))
			if err != nil {
				t.Fatal(err)
			}
			if release.ApprovedCount() != tc.approvedRows || release.WithdrawnCount() != tc.withdrawals {
				t.Errorf("loaded %d approved and %d withdrawn, want %d and %d", release.ApprovedCount(), release.WithdrawnCount(), tc.approvedRows, tc.withdrawals)
			}
			requireFinding(t, release, KindHGNCID, "HGNC:11998", Finding{
				State: StateUnique, Matches: []Match{{ID: "HGNC:11998", Symbol: "TP53", MatchedBy: []string{"stable_id"}}},
			})
			requireFinding(t, release, KindHGNCID, "HGNC:37627", tc.additionalCase)
			requireFinding(t, release, KindSymbol, "ASIP", Finding{
				State: StateAmbiguous, Matches: []Match{
					{ID: "HGNC:16051", Symbol: "PARD3", MatchedBy: []string{"alias"}},
					{ID: "HGNC:745", Symbol: "ASIP", MatchedBy: []string{"approved_symbol"}},
				},
			})
		})
	}
}
