// Package impact audits changes in joins to a fixed HGNC membership table.
// It does not perform enrichment, compute significance, or infer gene identity.
package impact

import (
	"cmp"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"slices"
	"strings"

	"github.com/vxxqv/hgnc-release-audit/internal/hgnc"
)

const (
	MaxRows        = 100_000
	MaxOccurrences = 250_000
	MaxWeightBytes = 96
)

var decimal = regexp.MustCompile(`^[+-]?[0-9]+(\.[0-9]+)?$`)

// Row represents one source row, even if that row resolves to an accession
// shared with another row. A blank Weight means the source supplied no weight.
type Row struct {
	Number        int
	Weight        string
	Before, After hgnc.Finding
}

type Options struct {
	IncludePreviousSymbols bool
}

type Result struct {
	IncludePreviousSymbols bool    `json:"includePreviousSymbols"`
	MembershipCount        int     `json:"membershipCount"`
	WeightProvided         bool    `json:"weightProvided"`
	Groups                 []Group `json:"groups"`
}

type Group struct {
	GroupID     string `json:"groupId"`
	Before      Side   `json:"before"`
	After       Side   `json:"after"`
	AddedRows   []int  `json:"addedRows"`
	RemovedRows []int  `json:"removedRows"`
}

type Side struct {
	Rows              []int   `json:"rows"`
	WeightSum         *string `json:"weightSum"`
	MissingWeightRows []int   `json:"missingWeightRows"`
}

type groupTotals struct {
	id     string
	before accumulatedSide
	after  accumulatedSide
}

type accumulatedSide struct {
	rows    []int
	missing []int
	sum     big.Rat
}

// Compare joins independently resolved before and after rows to a fixed
// two-column UTF-8 membership TSV. The result orders groups by literal group
// ID and rows by source number. It retains groups with no included rows.
// Unknown or inadmissible findings do not contribute a row or a weight.
//
// Weight is optional. If any input row supplies it, missing included weights
// are listed and the affected sum is null. Otherwise each side's sum is null.
// A weighted side with no included rows has the exact sum "0".
func Compare(rows []Row, membership io.Reader, options Options) (Result, error) {
	if len(rows) > MaxRows {
		return Result{}, fmt.Errorf("source exceeds %d rows", MaxRows)
	}
	groups, byID, membershipCount, err := readMembership(membership)
	if err != nil {
		return Result{}, err
	}
	rows = slices.Clone(rows)
	slices.SortFunc(rows, func(a, b Row) int { return cmp.Compare(a.Number, b.Number) })
	result := Result{
		IncludePreviousSymbols: options.IncludePreviousSymbols,
		MembershipCount:        membershipCount,
		Groups:                 make([]Group, 0, len(groups)),
	}
	occurrences := 0
	places := 0
	last := 0
	for _, row := range rows {
		if row.Number <= 0 {
			return Result{}, fmt.Errorf("source row numbers must be positive")
		}
		if row.Number == last {
			return Result{}, fmt.Errorf("duplicate source row number %d", row.Number)
		}
		last = row.Number
		weight, scale, err := parseWeight(row.Weight)
		if err != nil {
			return Result{}, fmt.Errorf("source row %d: %w", row.Number, err)
		}
		result.WeightProvided = result.WeightProvided || weight != nil
		places = max(places, scale)
		before := byID[eligibleID(row.Before, options)]
		after := byID[eligibleID(row.After, options)]
		occurrences += len(before) + len(after)
		if occurrences > MaxOccurrences {
			return Result{}, fmt.Errorf("group join exceeds %d included row occurrences across both releases", MaxOccurrences)
		}
		for _, groupIndex := range before {
			groups[groupIndex].before.add(row.Number, weight)
		}
		for _, groupIndex := range after {
			groups[groupIndex].after.add(row.Number, weight)
		}
	}
	for index := range groups {
		group := &groups[index]
		result.Groups = append(result.Groups, Group{
			GroupID:     group.id,
			Before:      group.before.report(result.WeightProvided, places),
			After:       group.after.report(result.WeightProvided, places),
			AddedRows:   difference(group.after.rows, group.before.rows),
			RemovedRows: difference(group.before.rows, group.after.rows),
		})
	}
	slices.SortFunc(result.Groups, func(a, b Group) int { return cmp.Compare(a.GroupID, b.GroupID) })
	return result, nil
}

func parseWeight(text string) (*big.Rat, int, error) {
	if text == "" {
		return nil, 0, nil
	}
	if len(text) > MaxWeightBytes || !decimal.MatchString(text) {
		return nil, 0, fmt.Errorf("weight must be a signed decimal with at most %d bytes", MaxWeightBytes)
	}
	rational, ok := new(big.Rat).SetString(text)
	if !ok {
		return nil, 0, fmt.Errorf("could not read decimal weight")
	}
	_, fraction, _ := strings.Cut(text, ".")
	return rational, len(fraction), nil
}

func eligibleID(finding hgnc.Finding, options Options) string {
	if finding.State != hgnc.StateUnique || len(finding.Matches) != 1 || finding.Withdrawal != nil {
		return ""
	}
	match := finding.Matches[0]
	for _, evidence := range match.MatchedBy {
		if evidence == "stable_id" || evidence == "approved_symbol" ||
			(evidence == "previous_symbol" && options.IncludePreviousSymbols) {
			return match.ID
		}
	}
	return ""
}

func (side *accumulatedSide) add(number int, weight *big.Rat) {
	side.rows = append(side.rows, number)
	if weight == nil {
		side.missing = append(side.missing, number)
		return
	}
	side.sum.Add(&side.sum, weight)
}

func (side *accumulatedSide) report(weightProvided bool, places int) Side {
	result := Side{Rows: side.rows, MissingWeightRows: []int{}}
	if result.Rows == nil {
		result.Rows = []int{}
	}
	if !weightProvided {
		return result
	}
	if len(side.missing) > 0 {
		result.MissingWeightRows = side.missing
		return result
	}
	// The denominator divides a power of ten no greater than 10**places.
	// Consequently FloatString here formats an exact decimal without rounding.
	total := side.sum.FloatString(places)
	if places > 0 {
		total = strings.TrimRight(strings.TrimRight(total, "0"), ".")
	}
	result.WeightSum = &total
	return result
}

// difference returns the ordered values in left that are absent from right.
// Both slices are sorted and contain unique source row numbers.
func difference(left, right []int) []int {
	diff := []int{}
	index := 0
	for _, number := range left {
		for index < len(right) && right[index] < number {
			index++
		}
		if index == len(right) || right[index] != number {
			diff = append(diff, number)
		}
	}
	return diff
}
