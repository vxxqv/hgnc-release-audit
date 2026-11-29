package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vxxqv/hgnc-release-audit/internal/audit"
	"github.com/vxxqv/hgnc-release-audit/internal/hgnc"
)

func TestCheckPairsPreservesIndependentEvidence(t *testing.T) {
	dir, inputs := mockInputs(t)
	pairs := filepath.Join(dir, "pairs.tsv")
	paths := append(inputs[:4:4], "--pairs", pairs)
	args := append([]string{"check-pairs", "--baseline", "2025-01-01", "--candidate", "2026-01-01"}, paths...)
	const rows = "row_id\tsymbol\thgnc_id\texcluded\n" +
		"A\tSAME\tHGNC:55\tunused\n" +
		"A\tOLD\tHGNC:70\tunused\n" +
		"B\tALT\tHGNC:55\tunused\n" +
		"C\tSHARED\tHGNC:70\tunused\n" +
		"D\tOLD\tHGNC:55\tunused\n" +
		"E\tSHARED\tHGNC:55\tunused\n" +
		"F\tOTHER\tHGNC:80\tunused\n" +
		"G\tSAME\tHGNC:0\tunused\n"
	writeTest(t, pairs, rows)
	raw := invoke(t, 1, args...)
	if strings.Contains(raw, "unused") {
		t.Fatal("unrelated input column leaked into the report")
	}
	var report audit.PairReport
	if err := json.Unmarshal([]byte(raw), &report); err != nil {
		t.Fatal(err)
	}
	if report.Format != audit.PairsFormat || report.PairsSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(rows))) ||
		report.Summary != (audit.PairSummary{Rows: 8, NeedsAttention: 7}) || len(report.Rows) != 8 {
		t.Fatalf("unexpected report metadata: %+v", report)
	}
	wants := [][2]audit.PairState{
		{audit.PairApproved, audit.PairApproved},
		{audit.PairApproved, audit.PairPrevious},
		{audit.PairAlias, audit.PairAlias},
		{audit.PairUnresolved, audit.PairAmbiguousSupported},
		{audit.PairMismatch, audit.PairMismatch},
		{audit.PairUnresolved, audit.PairMismatch},
		{audit.PairApproved, audit.PairUnresolved},
		{audit.PairUnresolved, audit.PairUnresolved},
	}
	for i, row := range report.Rows {
		if row.Line != i+2 || row.Before.State != wants[i][0] || row.After.State != wants[i][1] || row.NeedsAttention != (i != 0) {
			t.Errorf("line %d: unexpected states or review flag: %+v", i+2, row)
		}
	}
	if report.Rows[0].RowID != report.Rows[1].RowID {
		t.Fatal("repeated row label was rewritten")
	}
	ambiguous := report.Rows[3].After
	if ambiguous.Symbol.State != hgnc.StateAmbiguous || len(ambiguous.Symbol.Matches) != 2 || ambiguous.Accession.Matches[0].ID != "HGNC:70" {
		t.Fatalf("supplied accession erased competing symbol evidence: %+v", ambiguous)
	}
	withdrawn := report.Rows[6].After.Accession
	if withdrawn.State != hgnc.StateWithdrawn || withdrawn.Withdrawal.ID != "HGNC:80" {
		t.Fatalf("withdrawn accession evidence missing: %+v", withdrawn)
	}
	const clean = "hgnc_id\tsymbol\nHGNC:55\tSAME\n"
	writeTest(t, pairs, clean)
	var cleanReport audit.PairReport
	if err := json.Unmarshal([]byte(invoke(t, 0, args...)), &cleanReport); err != nil || cleanReport.Rows[0].RowID != "2" {
		t.Fatalf("pair report with no explicit row_id failed: %+v, %v", cleanReport, err)
	}
}

func TestCheckPairsVerificationAndInvalidInputs(t *testing.T) {
	dir, inputs := mockInputs(t)
	pairs := filepath.Join(dir, "pairs.tsv")
	receipt := filepath.Join(dir, "pairs.json")
	paths := append(inputs[:4:4], "--pairs", pairs)
	args := append([]string{"check-pairs", "--baseline", "2025-01-01", "--candidate", "2026-01-01"}, paths...)
	const okay = "symbol\thgnc_id\nOLD\tHGNC:55\n"
	writeTest(t, pairs, okay)
	output := append(args, "--output", receipt)
	if got := invoke(t, 1, output...); got != "" {
		t.Fatalf("writing the receipt emitted JSON to stdout: %s", got)
	}
	verify := append([]string{"verify", "--receipt", receipt}, paths...)
	if got := invoke(t, 0, verify...); !strings.Contains(got, "Verified all identifier pairs in the 1-row table") {
		t.Fatalf("unexpected verification response: %s", got)
	}
	if got := invoke(t, 2, append(verify, "--results", inputs[5])...); !strings.Contains(got, "without --results") {
		t.Fatalf("verify with ambiguous inputs was accepted: %s", got)
	}
	invoke(t, 2, output...) // An existing receipt must stay intact.
	for _, sample := range []struct{ content, diagnostic string }{
		{"symbol\thgnc_id\trow_id\trow_id\n", "duplicate pairs column"},
		{"identifier\thgnc_id\nOLD\tHGNC:55\n", "symbol and hgnc_id"},
		{"symbol\thgnc_id\nOLD\t55\n", "invalid HGNC accession"},
		{"symbol\thgnc_id\n\tHGNC:55\n", "invalid literal HGNC symbol"},
		{"symbol\thgnc_id\nOLD\t", "invalid HGNC accession"},
		{"symbol\thgnc_id\nOLD\tHGNC:" + strings.Repeat("1", 128), "at most 128 bytes"},
		{"symbol\thgnc_id\n\xff\tHGNC:55", "UTF-8 TSV"},
	} {
		writeTest(t, pairs, sample.content)
		if got := invoke(t, 2, args...); !strings.Contains(got, sample.diagnostic) {
			t.Errorf("unexpected input error: %s", got)
		}
	}
	writeTest(t, pairs, okay+"\n")
	if got := invoke(t, 2, verify...); !strings.Contains(got, "report differs") {
		t.Fatalf("input byte changes were lost: %s", got)
	}
	writeTest(t, pairs, okay)
	raw, err := os.ReadFile(receipt)
	if err != nil {
		t.Fatal(err)
	}
	writeTest(t, receipt, strings.Replace(string(raw), `"state": "mismatch"`, `"state": "approved"`, 1))
	if got := invoke(t, 2, verify...); !strings.Contains(got, "report differs") {
		t.Fatalf("a changed state was accepted: %s", got)
	}
}
