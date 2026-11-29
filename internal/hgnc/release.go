// Package hgnc reads local HGNC release metadata and resolves literal identifiers.
package hgnc

import (
	"cmp"
	"encoding/csv"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Kind selects the identifier namespace. Lookup never guesses a namespace.
type Kind string

const (
	KindHGNCID Kind = "hgnc_id"
	KindSymbol Kind = "symbol"
)

// State is the outcome of looking up an identifier in one release.
type State string

const (
	StateUnique        State = "unique"
	StateAmbiguous     State = "ambiguous"
	StateNotSeen       State = "not_seen"
	StateWithdrawn     State = "withdrawn"
	StateMergedOrSplit State = "merged_or_split"
)

const (
	withdrawnStatus  = "Entry Withdrawn"
	mergedStatus     = "Merged/Split"
	replacementField = "MERGED_INTO_REPORT(S) (i.e HGNC_ID|SYMBOL|STATUS)"
)

var (
	stableIDPattern = regexp.MustCompile(`^HGNC:[0-9]+$`)
	symbolPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/@+\-]*$`)
)

// Match is one distinct approved accession and the fields that supported it.
type Match struct {
	ID        string   `json:"id"`
	Symbol    string   `json:"symbol"`
	MatchedBy []string `json:"matchedBy"`
}

// Replacement preserves a reported HGNC candidate. Its status is the value
// embedded in the withdrawn source and is separate from current approval.
type Replacement struct {
	ID     string `json:"id"`
	Symbol string `json:"symbol"`
	Status string `json:"status"`
}

// Withdrawal is keyed by its original HGNC accession.
type Withdrawal struct {
	ID           string        `json:"id"`
	Symbol       string        `json:"symbol"`
	Status       string        `json:"status"`
	Replacements []Replacement `json:"replacements"`
}

// Finding reports the approved matches or an explicit withdrawal. Replacement
// candidates are evidence only and never become approved matches.
type Finding struct {
	State      State       `json:"state"`
	Matches    []Match     `json:"matches"`
	Withdrawal *Withdrawal `json:"withdrawal,omitempty"`
}

// Release contains the approved and withdrawn records from one HGNC snapshot.
// A loaded Release is immutable and supports concurrent lookups.
type Release struct {
	approved  map[string]string
	withdrawn map[string]Withdrawal
	symbols   map[string][]symbolMatch
}

type evidence uint8

const (
	aliasEvidence evidence = 1 << iota
	approvedSymbolEvidence
	previousSymbolEvidence
)

type symbolMatch struct {
	id       string
	evidence evidence
}

// Load reads a pair of UTF-8 HGNC TSV files. Required columns may appear in any
// order and extra columns are ignored. Empty alias, previous-symbol, and
// replacement fields are allowed. Header-only files represent empty tables.
// Duplicate accessions or accessions listed as both approved and withdrawn are
// rejected. The caller verifies that both files came from the intended release.
func Load(approved, withdrawn io.Reader) (*Release, error) {
	if approved == nil || withdrawn == nil {
		return nil, fmt.Errorf("both approved and withdrawn HGNC TSV files are required")
	}
	r := &Release{
		approved:  make(map[string]string),
		withdrawn: make(map[string]Withdrawal),
		symbols:   make(map[string][]symbolMatch),
	}
	if err := readTSV(approved, []string{"hgnc_id", "symbol", "status", "prev_symbol", "alias_symbol"}, r.addApproved); err != nil {
		return nil, fmt.Errorf("approved HGNC TSV: %w", err)
	}
	if err := readTSV(withdrawn, []string{"HGNC_ID", "STATUS", "WITHDRAWN_SYMBOL", replacementField}, r.addWithdrawn); err != nil {
		return nil, fmt.Errorf("withdrawn HGNC TSV: %w", err)
	}
	return r, nil
}

// ApprovedCount returns the number of distinct approved accessions loaded.
func (r *Release) ApprovedCount() int { return len(r.approved) }

// WithdrawnCount returns the number of explicit withdrawal records loaded.
func (r *Release) WithdrawnCount() int { return len(r.withdrawn) }

// ValidateIdentifier checks literal HGNC accession and symbol syntax. Symbols
// start with an ASCII letter or digit and may also contain . _ / @ + and -.
// The original spelling is used as-is. Valid unknown identifiers stay unknown.
func ValidateIdentifier(kind Kind, identifier string) error {
	switch kind {
	case KindHGNCID:
		if !stableIDPattern.MatchString(identifier) {
			return fmt.Errorf("invalid HGNC accession %q", identifier)
		}
	case KindSymbol:
		if !symbolPattern.MatchString(identifier) {
			return fmt.Errorf("invalid literal HGNC symbol %q", identifier)
		}
	default:
		return fmt.Errorf("unknown HGNC identifier kind %q", kind)
	}
	return nil
}

// Lookup matches a literal accession or symbol in the requested namespace. A
// symbol with evidence for multiple distinct approved accessions is ambiguous
// even when one is the current symbol. Explicit withdrawal records are looked
// up by accession, since old symbols alone do not identify a withdrawal.
func (r *Release) Lookup(kind Kind, identifier string) (Finding, error) {
	if err := ValidateIdentifier(kind, identifier); err != nil {
		return Finding{}, err
	}
	finding := Finding{State: StateNotSeen, Matches: []Match{}}
	if kind == KindHGNCID {
		if record, ok := r.withdrawn[identifier]; ok {
			finding.State = StateWithdrawn
			if record.Status == mergedStatus {
				finding.State = StateMergedOrSplit
			}
			record.Replacements = slices.Clone(record.Replacements)
			finding.Withdrawal = &record
		}
		if symbol, ok := r.approved[identifier]; ok {
			finding.State = StateUnique
			finding.Matches = append(finding.Matches, Match{ID: identifier, Symbol: symbol, MatchedBy: []string{"stable_id"}})
		}
		return finding, nil
	}

	for _, candidate := range r.symbols[identifier] {
		finding.Matches = append(finding.Matches, Match{
			ID:        candidate.id,
			Symbol:    r.approved[candidate.id],
			MatchedBy: candidate.evidence.labels(),
		})
	}
	if len(finding.Matches) == 1 {
		finding.State = StateUnique
	} else if len(finding.Matches) > 1 {
		finding.State = StateAmbiguous
		slices.SortFunc(finding.Matches, func(a, b Match) int { return cmp.Compare(a.ID, b.ID) })
	}
	return finding, nil
}

func (bits evidence) labels() []string {
	var labels []string
	if bits&aliasEvidence != 0 {
		labels = append(labels, "alias")
	}
	if bits&approvedSymbolEvidence != 0 {
		labels = append(labels, "approved_symbol")
	}
	if bits&previousSymbolEvidence != 0 {
		labels = append(labels, "previous_symbol")
	}
	return labels
}

func (r *Release) addApproved(columns map[string]int, row []string) error {
	id, symbol := row[columns["hgnc_id"]], row[columns["symbol"]]
	if !stableIDPattern.MatchString(id) || !validSourceLabel(symbol) {
		return fmt.Errorf("invalid approved accession or symbol (%q, %q)", id, symbol)
	}
	if status := row[columns["status"]]; status != "Approved" {
		return fmt.Errorf("accession %s has invalid approved status %q", id, status)
	}
	if _, ok := r.approved[id]; ok {
		return fmt.Errorf("duplicate approved accession %s", id)
	}
	if err := r.addSymbol(symbol, id, approvedSymbolEvidence); err != nil {
		return err
	}
	for _, alias := range strings.Split(row[columns["alias_symbol"]], "|") {
		if err := r.addSymbol(alias, id, aliasEvidence); err != nil {
			return err
		}
	}
	for _, prev := range strings.Split(row[columns["prev_symbol"]], "|") {
		if err := r.addSymbol(prev, id, previousSymbolEvidence); err != nil {
			return err
		}
	}
	r.approved[id] = symbol
	return nil
}

func (r *Release) addSymbol(symbol, id string, source evidence) error {
	if symbol == "" {
		return nil
	}
	if !validSourceLabel(symbol) {
		return fmt.Errorf("accession %s has invalid symbol metadata %q", id, symbol)
	}
	matches := r.symbols[symbol]
	for i := range matches {
		if matches[i].id == id {
			matches[i].evidence |= source
			return nil
		}
	}
	r.symbols[symbol] = append(matches, symbolMatch{id: id, evidence: source})
	return nil
}

func (r *Release) addWithdrawn(columns map[string]int, row []string) error {
	id, symbol := row[columns["HGNC_ID"]], row[columns["WITHDRAWN_SYMBOL"]]
	if !stableIDPattern.MatchString(id) || !validSourceLabel(symbol) {
		return fmt.Errorf("invalid withdrawn accession or symbol (%q, %q)", id, symbol)
	}
	status := row[columns["STATUS"]]
	if status != withdrawnStatus && status != mergedStatus {
		return fmt.Errorf("accession %s has invalid withdrawal status %q", id, status)
	}
	if _, ok := r.approved[id]; ok {
		return fmt.Errorf("accession %s is both approved and withdrawn", id)
	}
	if _, ok := r.withdrawn[id]; ok {
		return fmt.Errorf("duplicate withdrawn accession %s", id)
	}
	replacements, err := parseReplacements(row[columns[replacementField]])
	if err != nil {
		return fmt.Errorf("accession %s: %w", id, err)
	}
	r.withdrawn[id] = Withdrawal{ID: id, Symbol: symbol, Status: status, Replacements: replacements}
	return nil
}

func parseReplacements(value string) ([]Replacement, error) {
	replacements := []Replacement{}
	if value == "" {
		return replacements, nil
	}
	for index, encoded := range strings.Split(value, ",") {
		if index > 0 {
			// The provider uses both comma and comma-space between reports.
			encoded = strings.TrimLeft(encoded, " ")
		}
		fields := strings.Split(encoded, "|")
		if len(fields) != 3 || !stableIDPattern.MatchString(fields[0]) || !validSourceLabel(fields[1]) || !validSourceLabel(fields[2]) {
			return nil, fmt.Errorf("invalid replacement record %q, want HGNC_ID|SYMBOL|STATUS", encoded)
		}
		replacements = append(replacements, Replacement{ID: fields[0], Symbol: fields[1], Status: fields[2]})
	}
	slices.SortFunc(replacements, func(a, b Replacement) int {
		return cmp.Or(cmp.Compare(a.ID, b.ID), cmp.Compare(a.Symbol, b.Symbol), cmp.Compare(a.Status, b.Status))
	})
	return replacements, nil
}

func validSourceLabel(value string) bool {
	return strings.TrimSpace(value) != "" && strings.IndexFunc(value, unicode.IsControl) == -1
}

func readTSV(source io.Reader, required []string, visit func(map[string]int, []string) error) error {
	reader := csv.NewReader(source)
	reader.Comma = '\t'
	reader.ReuseRecord = true
	header, err := reader.Read()
	if err == io.EOF {
		return fmt.Errorf("missing header")
	}
	if err != nil {
		return err
	}
	header[0] = strings.TrimPrefix(header[0], "\ufeff")
	columns := make(map[string]int, len(header))
	for index, name := range header {
		if !utf8.ValidString(name) || !validSourceLabel(name) {
			return fmt.Errorf("invalid column name in field %d", index+1)
		}
		if _, ok := columns[name]; ok {
			return fmt.Errorf("duplicate column %q", name)
		}
		columns[name] = index
	}
	for _, name := range required {
		if _, ok := columns[name]; !ok {
			return fmt.Errorf("missing required column %q", name)
		}
	}
	for {
		row, err := reader.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		line, _ := reader.FieldPos(0)
		for index, field := range row {
			if !utf8.ValidString(field) {
				return fmt.Errorf("line %d field %d: invalid UTF-8", line, index+1)
			}
		}
		if err := visit(columns, row); err != nil {
			return fmt.Errorf("line %d: %w", line, err)
		}
	}
}
