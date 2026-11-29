package impact

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/vxxqv/hgnc-release-audit/internal/hgnc"
)

const header = "group_id\thgnc_id\n"

func unique(id string, evidence ...string) hgnc.Finding {
	return hgnc.Finding{State: hgnc.StateUnique, Matches: []hgnc.Match{{ID: id, MatchedBy: evidence}}}
}

func checkSide(t *testing.T, actual Side, rows []int, total string, missing []int) {
	t.Helper()
	if !slices.Equal(actual.Rows, rows) || !slices.Equal(actual.MissingWeightRows, missing) {
		t.Errorf("side = %+v, want rows %v, missing weights %v", actual, rows, missing)
	}
	if total == "" {
		if actual.WeightSum != nil {
			t.Errorf("weight sum = %s, want null", *actual.WeightSum)
		}
	} else if actual.WeightSum == nil || *actual.WeightSum != total {
		encoded, _ := json.Marshal(actual)
		t.Errorf("side = %s, want exact sum %s", encoded, total)
	}
}

func TestCompareTracksExactTotalsAndIndependentRows(t *testing.T) {
	first := unique("HGNC:1", "stable_id")
	second := unique("HGNC:2", "approved_symbol")
	third := unique("HGNC:3", "approved_symbol")
	rows := []Row{
		{Number: 7, Weight: "+0.1", Before: first, After: first},
		{Number: 5, Weight: "-0.30000000000000000000000000003", Before: third, After: second},
		{Number: 2, Weight: "0.2", Before: second, After: third},
		{Number: 4, Weight: "0.10", Before: first, After: first},
	}
	tsv := "\ufeff" + header + "zeta\tHGNC:3\r\nalpha\tHGNC:1\r\n" +
		"alpha\tHGNC:2\r\nzeta\tHGNC:1\r\nempty\tHGNC:99\r\n"
	result, err := Compare(rows, strings.NewReader(tsv), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Groups) != 3 || result.MembershipCount != 5 || !result.WeightProvided {
		t.Fatalf("wrong totals: %+v", result)
	}
	if rows[0].Number != 7 {
		t.Fatal("Compare changed the supplied source row order")
	}
	alpha, empty, zeta := result.Groups[0], result.Groups[1], result.Groups[2]
	if alpha.GroupID != "alpha" || empty.GroupID != "empty" || zeta.GroupID != "zeta" {
		t.Fatalf("groups are not ordered as expected: %+v", result.Groups)
	}
	checkSide(t, alpha.Before, []int{2, 4, 7}, "0.4", nil)
	checkSide(t, alpha.After, []int{4, 5, 7}, "-0.10000000000000000000000000003", nil)
	checkSide(t, empty.Before, nil, "0", nil)
	checkSide(t, empty.After, nil, "0", nil)
	checkSide(t, zeta.Before, []int{4, 5, 7}, "-0.10000000000000000000000000003", nil)
	checkSide(t, zeta.After, []int{2, 4, 7}, "0.4", nil)
	if !slices.Equal(alpha.AddedRows, []int{5}) || !slices.Equal(alpha.RemovedRows, []int{2}) ||
		!slices.Equal(zeta.AddedRows, []int{2}) || !slices.Equal(zeta.RemovedRows, []int{5}) {
		t.Fatalf("wrong row changes: %+v", result.Groups)
	}
}

func TestCompareKeepsMatchEvidenceConservative(t *testing.T) {
	ambiguous := hgnc.Finding{
		State: hgnc.StateAmbiguous,
		Matches: []hgnc.Match{
			{ID: "HGNC:1", MatchedBy: []string{"approved_symbol"}},
			{ID: "HGNC:2", MatchedBy: []string{"alias"}},
		},
	}
	withReplacement := hgnc.Finding{
		State: hgnc.StateMergedOrSplit,
		Withdrawal: &hgnc.Withdrawal{ID: "HGNC:3", Replacements: []hgnc.Replacement{
			{ID: "HGNC:1", Status: "Approved"},
		}},
	}
	rows := []Row{
		{Number: 1, Before: unique("HGNC:1", "previous_symbol"), After: unique("HGNC:1", "approved_symbol")},
		{Number: 2, Before: unique("HGNC:1", "alias"), After: unique("HGNC:1", "alias", "approved_symbol")},
		{Number: 3, Before: ambiguous, After: withReplacement},
		{Number: 4, Before: hgnc.Finding{State: hgnc.StateWithdrawn}, After: hgnc.Finding{State: hgnc.StateNotSeen}},
	}
	for _, tc := range []struct {
		name          string
		allow         bool
		before, added []int
	}{
		{name: "default", before: []int{}, added: []int{1, 2}},
		{name: "previous explicitly enabled", allow: true, before: []int{1}, added: []int{2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := Compare(rows, strings.NewReader(header+"set\tHGNC:1\n"), Options{IncludePreviousSymbols: tc.allow})
			if err != nil {
				t.Fatal(err)
			}
			group := result.Groups[0]
			checkSide(t, group.Before, tc.before, "", nil)
			checkSide(t, group.After, []int{1, 2}, "", nil)
			if result.IncludePreviousSymbols != tc.allow || result.WeightProvided ||
				!slices.Equal(group.AddedRows, tc.added) || len(group.RemovedRows) != 0 {
				t.Fatalf("wrong admission result: %+v", result)
			}
		})
	}
}

func TestCompareReportsMissingWeightsRatherThanGuessing(t *testing.T) {
	first := unique("HGNC:1", "stable_id")
	second := unique("HGNC:2", "stable_id")
	rows := []Row{
		{Number: 1, Weight: "0.500", Before: first, After: first},
		{Number: 2, Before: first, After: second},
		{Number: 3, Weight: "-0.500", After: first},
	}
	result, err := Compare(rows, strings.NewReader(header+"one\tHGNC:1\ntwo\tHGNC:2\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	checkSide(t, result.Groups[0].Before, []int{1, 2}, "", []int{2})
	checkSide(t, result.Groups[0].After, []int{1, 3}, "0", nil)
	checkSide(t, result.Groups[1].Before, nil, "0", nil)
	checkSide(t, result.Groups[1].After, []int{2}, "", []int{2})
}

func TestCompareRejectsInvalidInput(t *testing.T) {
	for _, tc := range []struct {
		name, tsv, problem string
		rows               []Row
	}{
		{name: "missing header", problem: "requires the header"},
		{name: "wrong delimiter", tsv: "group_id,hgnc_id\n", problem: "membership TSV"},
		{name: "duplicate member", tsv: header + "set\tHGNC:1\nset\tHGNC:1\n", problem: "line 3: duplicate membership"},
		{name: "untrimmed group", tsv: header + " set\tHGNC:1\n", problem: "invalid group_id"},
		{name: "invalid UTF-8", tsv: header + "\xff\tHGNC:1\n", problem: "invalid group_id"},
		{name: "invalid ID", tsv: header + "set\tABC1\n", problem: "invalid HGNC accession"},
		{name: "extra column", tsv: header + "set\tHGNC:1\tignored\n", problem: "wrong number of fields"},
		{name: "duplicate row", tsv: header, rows: []Row{{Number: 1}, {Number: 1}}, problem: "duplicate source row number"},
		{name: "zero row", tsv: header, rows: []Row{{Number: 0}}, problem: "must be positive"},
		{name: "fraction", tsv: header, rows: []Row{{Number: 1, Weight: "1/2"}}, problem: "signed decimal"},
		{name: "exponent", tsv: header, rows: []Row{{Number: 1, Weight: "1e2"}}, problem: "signed decimal"},
		{name: "oversized weight", tsv: header, rows: []Row{{Number: 1, Weight: strings.Repeat("1", MaxWeightBytes+1)}}, problem: "signed decimal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compare(tc.rows, strings.NewReader(tc.tsv), Options{})
			if err == nil || !strings.Contains(err.Error(), tc.problem) {
				t.Fatalf("got %v, want error containing %q", err, tc.problem)
			}
		})
	}
}

func TestCompareBoundsManyToManyExpansion(t *testing.T) {
	var tsv strings.Builder
	tsv.WriteString(header)
	for i := range 125 {
		fmt.Fprintf(&tsv, "group%03d\tHGNC:1\n", i)
	}
	match := unique("HGNC:1", "stable_id")
	rows := make([]Row, MaxOccurrences/(2*125)+1)
	for index := range rows {
		rows[index] = Row{Number: index + 1, Before: match, After: match}
	}
	_, err := Compare(rows, strings.NewReader(tsv.String()), Options{})
	if err == nil || !strings.Contains(err.Error(), "included row occurrences") {
		t.Fatalf("expected expansion limit, got %v", err)
	}
}

func TestCompareBoundsTSVBytesAndEncodesEmptyGroups(t *testing.T) {
	if _, err := Compare(nil, strings.NewReader(strings.Repeat("x", MaxMembershipBytes+1)), Options{}); err == nil ||
		!strings.Contains(err.Error(), "bytes") {
		t.Fatalf("expected byte limit, got %v", err)
	}
	result, err := Compare(nil, strings.NewReader(header), Options{})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"groups":[]`) {
		t.Errorf("empty groups should be an array, got %s", data)
	}
}
