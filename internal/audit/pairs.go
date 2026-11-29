package audit

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"

	"github.com/vxxqv/hgnc-release-audit/internal/hgnc"
	"github.com/vxxqv/hgnc-release-audit/internal/snapshot"
)

const PairsFormat = "hgnc-release-audit/pairs-v1"
const maxPairIdentifierBytes = 128

type PairState string

const (
	PairApproved           PairState = "approved"
	PairPrevious           PairState = "previous_symbol"
	PairAlias              PairState = "alias"
	PairAmbiguousSupported PairState = "ambiguous_supported"
	PairMismatch           PairState = "mismatch"
	PairUnresolved         PairState = "unresolved"
)

type PairFinding struct {
	State     PairState    `json:"state"`
	Accession hgnc.Finding `json:"accession"`
	Symbol    hgnc.Finding `json:"symbol"`
}

type PairRow struct {
	RowID          string      `json:"row_id"`
	Line           int         `json:"line"`
	Symbol         string      `json:"symbol"`
	HGNCID         string      `json:"hgnc_id"`
	Before         PairFinding `json:"before"`
	After          PairFinding `json:"after"`
	NeedsAttention bool        `json:"needs_attention"`
}

type PairSummary struct {
	Rows           int `json:"rows"`
	NeedsAttention int `json:"needs_attention"`
}

type PairReport struct {
	Format               string            `json:"format"`
	SourceManifestSHA256 string            `json:"source_manifest_sha256"`
	PairsSHA256          string            `json:"pairs_sha256"`
	Sources              snapshot.Manifest `json:"sources"`
	Comparison           Comparison        `json:"comparison"`
	Rows                 []PairRow         `json:"rows"`
	Summary              PairSummary       `json:"summary"`
}

// ReadPairs retains each original row and validates both literal identifiers.
func ReadPairs(input io.Reader) ([]PairRow, string, error) {
	r, columns, digest, err := readNamedTable(input, "pairs")
	if err != nil {
		return nil, "", err
	}
	symbolColumn, hasSymbol := columns["symbol"]
	idColumn, hasID := columns["hgnc_id"]
	if !hasSymbol || !hasID {
		return nil, "", errors.New("pairs require symbol and hgnc_id columns")
	}
	rowIDColumn, hasRowID := columns["row_id"]
	var rows []PairRow
	for {
		record, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, "", fmt.Errorf("read pairs row: %w", err)
		}
		if len(rows) >= MaxRows {
			return nil, "", fmt.Errorf("pairs are limited to %d records", MaxRows)
		}
		line, _ := r.FieldPos(0)
		row := PairRow{Line: line, RowID: strconv.Itoa(line), Symbol: record[symbolColumn], HGNCID: record[idColumn]}
		if hasRowID {
			row.RowID = record[rowIDColumn]
			if !validLabel(row.RowID, 160) {
				return nil, "", fmt.Errorf("pairs line %d: invalid row_id", line)
			}
		}
		if len(row.Symbol) > maxPairIdentifierBytes || len(row.HGNCID) > maxPairIdentifierBytes {
			return nil, "", fmt.Errorf("pairs line %d: each identifier must be at most %d bytes", line, maxPairIdentifierBytes)
		}
		if err := hgnc.ValidateIdentifier(hgnc.KindSymbol, row.Symbol); err != nil {
			return nil, "", fmt.Errorf("pairs line %d: %w", line, err)
		}
		if err := hgnc.ValidateIdentifier(hgnc.KindHGNCID, row.HGNCID); err != nil {
			return nil, "", fmt.Errorf("pairs line %d: %w", line, err)
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, "", errors.New("pairs contain no data rows")
	}
	return rows, digest, nil
}

func AssessPairs(rows []PairRow, baseline, candidate *hgnc.Release) (PairSummary, error) {
	summary := PairSummary{Rows: len(rows)}
	totalMatches := 0
	for i := range rows {
		row := &rows[i]
		before, err := checkPair(baseline, row.Symbol, row.HGNCID)
		if err != nil {
			return PairSummary{}, fmt.Errorf("baseline pairs line %d: %w", row.Line, err)
		}
		after, err := checkPair(candidate, row.Symbol, row.HGNCID)
		if err != nil {
			return PairSummary{}, fmt.Errorf("candidate pairs line %d: %w", row.Line, err)
		}
		totalMatches += pairEvidenceCount(before) + pairEvidenceCount(after)
		if totalMatches > maxReportedMatches {
			return PairSummary{}, fmt.Errorf("pairs exceed the %d-candidate report limit; split the table", maxReportedMatches)
		}
		row.Before, row.After = before, after
		row.NeedsAttention = before.State != PairApproved || after.State != PairApproved
		if row.NeedsAttention {
			summary.NeedsAttention++
		}
	}
	return summary, nil
}

func checkPair(release *hgnc.Release, symbol, id string) (PairFinding, error) {
	accession, err := release.Lookup(hgnc.KindHGNCID, id)
	if err != nil {
		return PairFinding{}, err
	}
	label, err := release.Lookup(hgnc.KindSymbol, symbol)
	if err != nil {
		return PairFinding{}, err
	}
	return PairFinding{State: pairState(accession, label, id), Accession: accession, Symbol: label}, nil
}

func pairState(accession, symbol hgnc.Finding, id string) PairState {
	if accession.State != hgnc.StateUnique || len(symbol.Matches) == 0 {
		return PairUnresolved
	}
	for _, match := range symbol.Matches {
		if match.ID != id {
			continue
		}
		switch {
		case len(symbol.Matches) > 1:
			return PairAmbiguousSupported
		case slices.Contains(match.MatchedBy, "approved_symbol"):
			return PairApproved
		case slices.Contains(match.MatchedBy, "previous_symbol"):
			return PairPrevious
		default:
			return PairAlias
		}
	}
	return PairMismatch
}

func pairEvidenceCount(finding PairFinding) int {
	count := len(finding.Accession.Matches) + len(finding.Symbol.Matches)
	if finding.Accession.Withdrawal != nil {
		count += len(finding.Accession.Withdrawal.Replacements)
	}
	return count
}
