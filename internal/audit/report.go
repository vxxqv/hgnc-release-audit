// Package audit compares how the same results resolve in two verified HGNC releases.
package audit

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vxxqv/hgnc-release-audit/internal/hgnc"
	"github.com/vxxqv/hgnc-release-audit/internal/impact"
	"github.com/vxxqv/hgnc-release-audit/internal/snapshot"
)

const Format = "hgnc-release-audit/report-v1"
const MaxTableBytes = 8 * 1024 * 1024
const MaxRows = 25000
const maxReportedMatches = 250000

type Row struct {
	RowID          string       `json:"row_id"`
	Line           int          `json:"line"`
	Kind           hgnc.Kind    `json:"kind"`
	Identifier     string       `json:"identifier"`
	Weight         string       `json:"weight,omitempty"`
	Before         hgnc.Finding `json:"before"`
	After          hgnc.Finding `json:"after"`
	Changes        []string     `json:"changes"`
	NeedsAttention bool         `json:"needs_attention"`
}

type Summary struct {
	Rows           int `json:"rows"`
	Changed        int `json:"changed"`
	NeedsAttention int `json:"needs_attention"`
}

type Comparison struct {
	Baseline  string `json:"baseline"`
	Candidate string `json:"candidate"`
}

type Report struct {
	Format               string            `json:"format"`
	SourceManifestSHA256 string            `json:"source_manifest_sha256"`
	ResultsSHA256        string            `json:"results_sha256"`
	Sources              snapshot.Manifest `json:"sources"`
	Comparison           Comparison        `json:"comparison"`
	Rows                 []Row             `json:"rows"`
	Summary              Summary           `json:"summary"`
	Options              TableOptions      `json:"options"`
	GroupImpact          *GroupImpact      `json:"group_impact,omitempty"`
}

type GroupImpact struct {
	MembershipSHA256 string `json:"membership_sha256"`
	impact.Result
}

type TableOptions struct {
	IdentifierColumn string    `json:"identifier_column"`
	Kind             hgnc.Kind `json:"namespace,omitempty"` // Empty means read each row's kind column.
}

func ReadTable(input io.Reader, options TableOptions) ([]Row, string, error) {
	r, column, digest, err := readNamedTable(input, "results")
	if err != nil {
		return nil, "", err
	}
	if options.IdentifierColumn == "" {
		options.IdentifierColumn = "identifier"
	}
	identifierColumn, hasIdentifier := column[options.IdentifierColumn]
	if !hasIdentifier {
		return nil, "", fmt.Errorf("results header has no %q column", options.IdentifierColumn)
	}
	kindColumn, hasKind := column["kind"]
	if !hasKind && options.Kind == "" {
		return nil, "", errors.New("provide a kind column or specify the identifier namespace")
	}
	rowIDColumn, hasRowID := column["row_id"]
	weightColumn, hasWeight := column["weight"]
	var rows []Row
	for {
		record, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, "", fmt.Errorf("read results row: %w", err)
		}
		if len(rows) >= MaxRows {
			return nil, "", fmt.Errorf("results are limited to %d records", MaxRows)
		}
		line, _ := r.FieldPos(0)
		kind := options.Kind
		if kind == "" {
			kind = hgnc.Kind(record[kindColumn])
		}
		id := record[identifierColumn]
		if err := hgnc.ValidateIdentifier(kind, id); err != nil {
			return nil, "", fmt.Errorf("results line %d: %w", line, err)
		}
		row := Row{Line: line, RowID: fmt.Sprint(line), Kind: kind, Identifier: id}
		if hasRowID {
			row.RowID = record[rowIDColumn]
			if !validLabel(row.RowID, 160) {
				return nil, "", fmt.Errorf("results line %d: invalid row_id", line)
			}
		}
		if hasWeight {
			row.Weight = record[weightColumn]
			if row.Weight != "" && !validLabel(row.Weight, 128) {
				return nil, "", fmt.Errorf("results line %d: invalid weight text", line)
			}
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, "", errors.New("results contain no data rows")
	}
	return rows, digest, nil
}

func readNamedTable(input io.Reader, name string) (*csv.Reader, map[string]int, string, error) {
	raw, err := io.ReadAll(io.LimitReader(input, MaxTableBytes+1))
	if err != nil {
		return nil, nil, "", err
	}
	if len(raw) > MaxTableBytes || !utf8.Valid(raw) {
		return nil, nil, "", fmt.Errorf("%s must be a UTF-8 TSV of at most 8 MiB", name)
	}
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))))
	r.Comma = '\t'
	header, err := r.Read()
	if err != nil {
		return nil, nil, "", fmt.Errorf("read %s header: %w", name, err)
	}
	columns := make(map[string]int, len(header))
	for i, title := range header {
		if _, exists := columns[title]; exists || !validLabel(title, 128) {
			return nil, nil, "", fmt.Errorf("invalid or duplicate %s column %q", name, title)
		}
		columns[title] = i
	}
	digest := sha256.Sum256(raw)
	return r, columns, hex.EncodeToString(digest[:]), nil
}

func validLabel(value string, limit int) bool {
	return value != "" && len(value) <= limit && strings.TrimSpace(value) == value && strings.IndexFunc(value, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

func AssessRows(rows []Row, baseline, candidate *hgnc.Release) (Summary, error) {
	summary := Summary{Rows: len(rows)}
	totalMatches := 0
	for i := range rows {
		row := &rows[i]
		before, err := baseline.Lookup(row.Kind, row.Identifier)
		if err != nil {
			return Summary{}, fmt.Errorf("baseline at line %d: %w", row.Line, err)
		}
		after, err := candidate.Lookup(row.Kind, row.Identifier)
		if err != nil {
			return Summary{}, fmt.Errorf("candidate at line %d: %w", row.Line, err)
		}
		totalMatches += len(before.Matches) + len(after.Matches)
		if totalMatches > maxReportedMatches {
			return Summary{}, fmt.Errorf("results exceed the %d-candidate report limit; split the table", maxReportedMatches)
		}
		row.Before, row.After = before, after
		row.Changes = compareFindings(before, after)
		row.NeedsAttention = findingNeedsAttention(before) || findingNeedsAttention(after) || len(row.Changes) != 0
		if len(row.Changes) != 0 {
			summary.Changed++
		}
		if row.NeedsAttention {
			summary.NeedsAttention++
		}
	}
	return summary, nil
}

func findingNeedsAttention(f hgnc.Finding) bool {
	return f.State != hgnc.StateUnique || len(f.Matches) != 1 ||
		!(slices.Contains(f.Matches[0].MatchedBy, "stable_id") || slices.Contains(f.Matches[0].MatchedBy, "approved_symbol"))
}

func compareFindings(before, after hgnc.Finding) []string {
	changes := make([]string, 0, 5)
	if before.State != after.State {
		changes = append(changes, "state_changed")
	}
	beforeIDs := make([]string, 0, len(before.Matches))
	for _, m := range before.Matches {
		beforeIDs = append(beforeIDs, m.ID)
	}
	afterIDs := make([]string, 0, len(after.Matches))
	for _, m := range after.Matches {
		afterIDs = append(afterIDs, m.ID)
	}
	if !slices.Equal(beforeIDs, afterIDs) {
		changes = append(changes, "candidate_ids_changed")
	}
	var labelsChanged, evidenceChanged bool
	for _, old := range before.Matches {
		i := slices.Index(afterIDs, old.ID)
		if i >= 0 {
			current := after.Matches[i]
			labelsChanged = labelsChanged || old.Symbol != current.Symbol
			evidenceChanged = evidenceChanged || !slices.Equal(old.MatchedBy, current.MatchedBy)
		}
	}
	if labelsChanged {
		changes = append(changes, "approved_symbol_changed")
	}
	if evidenceChanged {
		changes = append(changes, "match_evidence_changed")
	}
	if !sameWithdrawal(before.Withdrawal, after.Withdrawal) {
		changes = append(changes, "withdrawal_changed")
	}
	return changes
}

func sameWithdrawal(a, b *hgnc.Withdrawal) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.ID == b.ID && a.Symbol == b.Symbol && a.Status == b.Status && slices.Equal(a.Replacements, b.Replacements)
}
