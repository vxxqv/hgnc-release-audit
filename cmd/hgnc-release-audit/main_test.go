package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vxxqv/hgnc-release-audit/internal/audit"
	"github.com/vxxqv/hgnc-release-audit/internal/hgnc"
	"github.com/vxxqv/hgnc-release-audit/internal/snapshot"
)

const approvedHeader = "hgnc_id\tsymbol\tstatus\tprev_symbol\talias_symbol\n"
const withdrawnHeader = "HGNC_ID\tSTATUS\tWITHDRAWN_SYMBOL\tMERGED_INTO_REPORT(S) (i.e HGNC_ID|SYMBOL|STATUS)\n"

func writeTest(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}

func mockInputs(t *testing.T) (string, []string) {
	t.Helper()
	dir := t.TempDir()
	makeSource := func(name, text string) snapshot.File {
		writeTest(t, filepath.Join(dir, name), text)
		return snapshot.File{Name: name, Bytes: int64(len(text)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(text)))}
	}
	manifest := snapshot.Manifest{
		Format: "hgnc-release-audit/sources-v1", Provider: "HGNC", TaxonomyID: 9606, License: "CC0-1.0",
		Snapshots: []snapshot.Release{
			{
				Date:      "2025-01-01",
				Approved:  makeSource("first.tsv", approvedHeader+"HGNC:70\tOLD\tApproved\t\t\nHGNC:80\tOTHER\tApproved\t\t\nHGNC:55\tSAME\tApproved\t\tALT\n"),
				Withdrawn: makeSource("first-withdrawn.tsv", withdrawnHeader),
			},
			{
				Date:      "2026-01-01",
				Approved:  makeSource("later.tsv", approvedHeader+"HGNC:70\tNEW\tApproved\tOLD\tSHARED\nHGNC:90\tSOME\tApproved\t\tSHARED\nHGNC:55\tSAME\tApproved\t\tALT\n"),
				Withdrawn: makeSource("later-withdrawn.tsv", withdrawnHeader+"HGNC:80\tEntry Withdrawn\tOTHER\t\n"),
			},
		},
	}
	jsonData, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(dir, "sources.json")
	results := filepath.Join(dir, "results.tsv")
	writeTest(t, manifestPath, string(jsonData))
	writeTest(t, results, "row_id\tkind\tidentifier\nA\tsymbol\tOLD\nA\tsymbol\tOLD\nB\thgnc_id\tHGNC:80\nC\tsymbol\tSHARED\n")
	return dir, []string{"--manifest", manifestPath, "--sources", dir, "--results", results}
}

func invoke(t *testing.T, want int, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	got := run(args, &stdout, &stderr)
	if got != want {
		t.Fatalf("want exit %d, got %d\nstdout %s\nstderr %s", want, got, stdout.String(), stderr.String())
	}
	if want == 2 {
		if stdout.Len() != 0 {
			t.Fatalf("invalid audit wrote output: %s", stdout.String())
		}
		return stderr.String()
	}
	return stdout.String()
}

func auditArgs(inputs []string, baseline, candidate string, more ...string) []string {
	args := append([]string{"audit", "--baseline", baseline, "--candidate", candidate}, inputs...)
	return append(args, more...)
}

func parseReport(t *testing.T, raw string) audit.Report {
	t.Helper()
	var got audit.Report
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestAuditPreservesDuplicateRowsAndDirection(t *testing.T) {
	_, inputs := mockInputs(t)
	original := invoke(t, 0, auditArgs(inputs, "2025-01-01", "2026-01-01")...)
	report := parseReport(t, original)
	if report.Summary != (audit.Summary{Rows: 4, Changed: 4, NeedsAttention: 4}) || len(report.Rows) != 4 {
		t.Fatalf("unexpected report summary %+v", report.Summary)
	}
	first, second := report.Rows[0], report.Rows[1]
	if first.RowID != second.RowID || first.Line != 2 || second.Line != 3 || first.Before.Matches[0].Symbol != "OLD" || first.After.Matches[0].Symbol != "NEW" {
		t.Fatalf("duplicate rows or source offsets were lost: %+v / %+v", first, second)
	}
	if report.Rows[2].After.State != hgnc.StateWithdrawn || report.Rows[3].After.State != hgnc.StateAmbiguous {
		t.Fatalf("missing withdrawal or ambiguity: %+v", report.Rows)
	}
	reversed := parseReport(t, invoke(t, 0, auditArgs(inputs, "2026-01-01", "2025-01-01")...))
	if reversed.Rows[0].Before.Matches[0].Symbol != "NEW" || reversed.Rows[2].Before.State != hgnc.StateWithdrawn {
		t.Fatalf("reversing dates did not reverse the evidence: %+v", reversed.Rows)
	}
	if repeat := invoke(t, 1, auditArgs(inputs, "2025-01-01", "2026-01-01", "--fail-on-attention")...); repeat != original {
		t.Fatal("gate changed reproducible report bytes")
	}
}

func TestVerifyRejectsTamperingAndSourceChanges(t *testing.T) {
	dir, paths := mockInputs(t)
	saved := filepath.Join(dir, "receipt.json")
	params := auditArgs(paths, "2025-01-01", "2026-01-01", "--output", saved)
	invoke(t, 0, params...)
	verify := append([]string{"verify", "--receipt", saved}, paths...)
	if got := invoke(t, 0, verify...); !strings.Contains(got, "Verified 4 result rows") {
		t.Fatalf("unexpected verification response: %s", got)
	}
	invoke(t, 2, params...) // A rerun cannot overwrite a receipt.
	data, err := os.ReadFile(saved)
	if err != nil {
		t.Fatal(err)
	}
	writeTest(t, saved, strings.Replace(string(data), `"changed": 4`, `"changed": 3`, 1))
	if got := invoke(t, 2, verify...); !strings.Contains(got, "report differs") {
		t.Fatalf("unexpected error: %s", got)
	}
	archive := filepath.Join(dir, "first.tsv")
	data, err = os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	writeTest(t, archive, strings.Replace(string(data), "OLD", "BAD", 1)) // Retain size but change digest.
	if got := invoke(t, 2, auditArgs(paths, "2025-01-01", "2026-01-01")...); !strings.Contains(got, "SHA-256 mismatch") {
		t.Fatalf("corrupted source did not get a specific error: %s", got)
	}
}

func TestTableNamespaceAndInputErrors(t *testing.T) {
	dir, paths := mockInputs(t)
	file := filepath.Join(dir, "results.tsv")
	params := auditArgs(paths, "2025-01-01", "2026-01-01", "--id-column", "gene", "--namespace", "hgnc_id")
	writeTest(t, file, "gene\tvalue\nHGNC:70\ttext\n")
	if row := parseReport(t, invoke(t, 0, params...)).Rows[0]; row.Identifier != "HGNC:70" || row.RowID != "2" {
		t.Fatalf("unexpected fixed-namespace row %+v", row)
	}
	writeTest(t, file, "gene\tgene\nHGNC:70\tHGNC:80\n")
	if got := invoke(t, 2, params...); !strings.Contains(got, "duplicate results column") {
		t.Fatalf("unexpected error: %s", got)
	}
	writeTest(t, file, "gene\n\xff\n")
	if got := invoke(t, 2, params...); !strings.Contains(got, "UTF-8 TSV") {
		t.Fatalf("unexpected error: %s", got)
	}
}

func TestMembershipPolicyAndVerification(t *testing.T) {
	dir, paths := mockInputs(t)
	results := filepath.Join(dir, "results.tsv")
	writeTest(t, results, "row_id\tkind\tidentifier\tweight\nA\tsymbol\tOLD\t1.25\nA\tsymbol\tOLD\t0.75\nC\tsymbol\tSHARED\t9\n")
	groups := filepath.Join(dir, "groups.tsv")
	writeTest(t, groups, "group_id\thgnc_id\nexample\tHGNC:70\n")
	params := auditArgs(paths, "2025-01-01", "2026-01-01", "--memberships", groups)
	strict := parseReport(t, invoke(t, 0, params...))
	strictGroup := strict.GroupImpact.Groups[0]
	if len(strictGroup.Before.Rows) != 2 || len(strictGroup.After.Rows) != 0 || *strictGroup.Before.WeightSum != "2" || *strictGroup.After.WeightSum != "0" {
		t.Fatalf("unexpected strict group %+v", strictGroup)
	}
	path := filepath.Join(dir, "group-receipt.json")
	invoke(t, 0, append(params, "--include-previous-symbols", "--output", path)...)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	loose := parseReport(t, string(raw)).GroupImpact
	if !loose.IncludePreviousSymbols || len(loose.Groups[0].After.Rows) != 2 || *loose.Groups[0].After.WeightSum != "2" {
		t.Fatalf("unexpected opted-in group audit %+v", loose)
	}
	verify := append([]string{"verify", "--receipt", path}, paths...)
	invoke(t, 2, verify...)
	invoke(t, 0, append(verify, "--memberships", groups)...)
	writeTest(t, groups, "group_id\thgnc_id\nexample\tHGNC:90\n")
	invoke(t, 2, append(verify, "--memberships", groups)...)
}
