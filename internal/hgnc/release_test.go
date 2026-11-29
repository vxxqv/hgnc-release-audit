package hgnc

import (
	"reflect"
	"strings"
	"testing"
)

const approvedHeader = "hgnc_id\tsymbol\tstatus\tprev_symbol\talias_symbol\n"
const withdrawnHeader = "HGNC_ID\tSTATUS\tWITHDRAWN_SYMBOL\t" + replacementField + "\n"

func loadForTest(t *testing.T, approved, withdrawn string) *Release {
	t.Helper()
	r, err := Load(strings.NewReader(approved), strings.NewReader(withdrawn))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func requireFinding(t *testing.T, r *Release, kind Kind, identifier string, want Finding) {
	t.Helper()
	got, err := r.Lookup(kind, identifier)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("lookup %q: got %#v, want %#v", identifier, got, want)
	}
}

func TestHGNCReleaseExcerpt(t *testing.T) {
	// Selected identifier columns for the cases verified in the HGNC pilot.
	before := loadForTest(t, approvedHeader+
		"HGNC:16021\tN6AMT1\tApproved\t\t\n"+
		"HGNC:10458\tRSC1A1\tApproved\t\t\n"+
		"HGNC:37464\tFAM197Y1\tApproved\t\t\n", withdrawnHeader)
	after := loadForTest(t, approvedHeader+
		"HGNC:8816\tPDPK1\tApproved\t\tPDK1\n"+
		"HGNC:8809\tPDK1\tApproved\t\t\n"+
		"HGNC:16021\tHEMK2\tApproved\tN6AMT1|C21orf127\t\n", withdrawnHeader+
		"HGNC:10458\tMerged/Split\tRSC1A1\tHGNC:24578|DDI2|Approved\n"+
		"HGNC:37464\tEntry Withdrawn\tFAM197Y1\t\n")

	if got := after.ApprovedCount(); got != 3 {
		t.Errorf("approved count = %d, want 3", got)
	}
	if got := after.WithdrawnCount(); got != 2 {
		t.Errorf("withdrawn count = %d, want 2", got)
	}
	requireFinding(t, before, KindHGNCID, "HGNC:16021", Finding{
		State: StateUnique, Matches: []Match{{ID: "HGNC:16021", Symbol: "N6AMT1", MatchedBy: []string{"stable_id"}}},
	})
	requireFinding(t, after, KindHGNCID, "HGNC:16021", Finding{
		State: StateUnique, Matches: []Match{{ID: "HGNC:16021", Symbol: "HEMK2", MatchedBy: []string{"stable_id"}}},
	})
	requireFinding(t, after, KindSymbol, "N6AMT1", Finding{
		State: StateUnique, Matches: []Match{{ID: "HGNC:16021", Symbol: "HEMK2", MatchedBy: []string{"previous_symbol"}}},
	})
	requireFinding(t, after, KindSymbol, "PDK1", Finding{
		State: StateAmbiguous, Matches: []Match{
			{ID: "HGNC:8809", Symbol: "PDK1", MatchedBy: []string{"approved_symbol"}},
			{ID: "HGNC:8816", Symbol: "PDPK1", MatchedBy: []string{"alias"}},
		},
	})
	requireFinding(t, after, KindHGNCID, "HGNC:10458", Finding{
		State:   StateMergedOrSplit,
		Matches: []Match{},
		Withdrawal: &Withdrawal{ID: "HGNC:10458", Symbol: "RSC1A1", Status: "Merged/Split", Replacements: []Replacement{
			{ID: "HGNC:24578", Symbol: "DDI2", Status: "Approved"},
		}},
	})
	requireFinding(t, after, KindHGNCID, "HGNC:37464", Finding{
		State:      StateWithdrawn,
		Matches:    []Match{},
		Withdrawal: &Withdrawal{ID: "HGNC:37464", Symbol: "FAM197Y1", Status: "Entry Withdrawn", Replacements: []Replacement{}},
	})
	for _, identifier := range []string{"HGNC:0", "HGNC:24578"} {
		requireFinding(t, after, KindHGNCID, identifier, Finding{State: StateNotSeen, Matches: []Match{}})
	}
	for _, identifier := range []string{"RSC1A1", "pdk1"} {
		requireFinding(t, after, KindSymbol, identifier, Finding{State: StateNotSeen, Matches: []Match{}})
	}
}

func TestLookupKeepsAllDistinctEvidence(t *testing.T) {
	approved := "\ufeffstatus\talias_symbol\tsymbol\tname\thgnc_id\tprev_symbol\r\n" +
		"Approved\tMARK\tY\t\"neutral\tdescription\"\tHGNC:9\t\r\n" +
		"Approved\tMARK|MARK||\tMARK\tneutral description\tHGNC:2\tMARK\r\n" +
		"Approved\tLEGACY@\tOTHER\tneutral description\tHGNC:7\t\r\n"
	r := loadForTest(t, approved, withdrawnHeader)
	requireFinding(t, r, KindSymbol, "MARK", Finding{
		State: StateAmbiguous,
		Matches: []Match{
			{ID: "HGNC:2", Symbol: "MARK", MatchedBy: []string{"alias", "approved_symbol", "previous_symbol"}},
			{ID: "HGNC:9", Symbol: "Y", MatchedBy: []string{"alias"}},
		},
	})
	requireFinding(t, r, KindSymbol, "LEGACY@", Finding{
		State: StateUnique, Matches: []Match{{ID: "HGNC:7", Symbol: "OTHER", MatchedBy: []string{"alias"}}},
	})
}

func TestWithdrawalPreservesAllCandidatesAndDoesNotRemap(t *testing.T) {
	r := loadForTest(t, approvedHeader+"HGNC:2\tSECOND\tApproved\t\t\n", withdrawnHeader+
		"HGNC:3\tMerged/Split\tBEFORE\tHGNC:9|NINTH|Entry Withdrawn, HGNC:2|SECOND|Approved\n")
	want := Finding{State: StateMergedOrSplit, Matches: []Match{}, Withdrawal: &Withdrawal{
		ID: "HGNC:3", Symbol: "BEFORE", Status: "Merged/Split",
		Replacements: []Replacement{
			{ID: "HGNC:2", Symbol: "SECOND", Status: "Approved"},
			{ID: "HGNC:9", Symbol: "NINTH", Status: "Entry Withdrawn"},
		},
	}}
	requireFinding(t, r, KindHGNCID, "HGNC:3", want)
	finding, err := r.Lookup(KindHGNCID, "HGNC:3")
	if err != nil {
		t.Fatal(err)
	}
	finding.Withdrawal.Replacements[0].Symbol = "CHANGED"
	requireFinding(t, r, KindHGNCID, "HGNC:3", want)
}

func TestLoadRejectsMalformedAndConflictingSources(t *testing.T) {
	approvedRow := "HGNC:5\tXYZ\tApproved\t\t\n"
	withdrawnRow := "HGNC:5\tEntry Withdrawn\tXYZ\t\n"
	cases := []struct {
		name, approved, withdrawn, wantError string
	}{
		{"empty approved file", "", withdrawnHeader, "approved HGNC TSV: missing header"},
		{"empty withdrawn file", approvedHeader, "", "withdrawn HGNC TSV: missing header"},
		{"required alias header", "hgnc_id\tsymbol\tstatus\tprev_symbol\n", withdrawnHeader, `missing required column "alias_symbol"`},
		{"required replacement header", approvedHeader, "HGNC_ID\tSTATUS\tWITHDRAWN_SYMBOL\n", `missing required column "MERGED_INTO_REPORT(S)`},
		{"duplicate column", "hgnc_id\tsymbol\tstatus\tprev_symbol\tsymbol\n", withdrawnHeader, `duplicate column "symbol"`},
		{"missing column name", approvedHeader[:len(approvedHeader)-1] + "\t\n", withdrawnHeader, "invalid column name"},
		{"invalid UTF-8", approvedHeader + "HGNC:5\tX\xffZ\tApproved\t\t\n", withdrawnHeader, "line 2 field 2: invalid UTF-8"},
		{"empty accession", approvedHeader + "\tXYZ\tApproved\t\t\n", withdrawnHeader, "line 2: invalid approved accession"},
		{"non-HGNC accession", approvedHeader + "X:5\tXYZ\tApproved\t\t\n", withdrawnHeader, "line 2: invalid approved accession"},
		{"empty symbol", approvedHeader + "HGNC:5\t\tApproved\t\t\n", withdrawnHeader, "line 2: invalid approved accession or symbol"},
		{"wrong status", approvedHeader + "HGNC:5\tXYZ\tUnknown\t\t\n", withdrawnHeader, "line 2: accession HGNC:5 has invalid approved status"},
		{"short row", approvedHeader + "HGNC:5\tXYZ\tApproved\n", withdrawnHeader, "wrong number of fields"},
		{"duplicate approved", approvedHeader + approvedRow + approvedRow, withdrawnHeader, "line 3: duplicate approved accession"},
		{"duplicate withdrawn", approvedHeader, withdrawnHeader + withdrawnRow + withdrawnRow, "line 3: duplicate withdrawn accession"},
		{"approved and withdrawn", approvedHeader + approvedRow, withdrawnHeader + withdrawnRow, "accession HGNC:5 is both approved and withdrawn"},
		{"unknown withdrawal status", approvedHeader, withdrawnHeader + "HGNC:5\tUnverified\tXYZ\t\n", "invalid withdrawal status"},
		{"malformed replacement", approvedHeader, withdrawnHeader + "HGNC:5\tMerged/Split\tXYZ\tHGNC:6|ABC\n", "invalid replacement record"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := Load(strings.NewReader(tc.approved), strings.NewReader(tc.withdrawn))
			if r != nil || err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("Load = (%v, %v), want reported %q", r, err, tc.wantError)
			}
		})
	}
	if _, err := Load(nil, strings.NewReader(withdrawnHeader)); err == nil {
		t.Fatal("Load accepted missing approved reader")
	}
}

func TestHeaderOnlyReleaseAndMalformedLookup(t *testing.T) {
	r := loadForTest(t, approvedHeader, withdrawnHeader)
	if r.ApprovedCount() != 0 || r.WithdrawnCount() != 0 {
		t.Fatal("empty release unexpectedly contains records")
	}
	requireFinding(t, r, KindSymbol, "UNKNOWN-1", Finding{State: StateNotSeen, Matches: []Match{}})
	for _, tc := range []struct {
		kind  Kind
		value string
	}{
		{"transcript", "XYZ"},
		{KindHGNCID, "ENSG123"},
		{KindHGNCID, "hgnc:5"},
		{KindHGNCID, "HGNC:5\n"},
		{KindSymbol, ""},
		{KindSymbol, " XYZ"},
		{KindSymbol, "XYZ|ABC"},
		{KindSymbol, "=XYZ"},
		{KindSymbol, "α"},
	} {
		if _, err := r.Lookup(tc.kind, tc.value); err == nil {
			t.Fatalf("lookup accepted malformed (%q, %q)", tc.kind, tc.value)
		}
	}
}
