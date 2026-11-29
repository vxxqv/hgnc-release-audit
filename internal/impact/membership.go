package impact

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vxxqv/hgnc-release-audit/internal/hgnc"
)

const (
	MaxMembershipBytes = 8 << 20
	MaxMemberships     = 100_000
	MaxGroups          = 5_000
	maxGroupBytes      = 128
	maxAccessionBytes  = 64
)

func readMembership(source io.Reader) ([]groupTotals, map[string][]int, int, error) {
	if source == nil {
		return nil, nil, 0, fmt.Errorf("group membership TSV is required")
	}
	data, err := io.ReadAll(io.LimitReader(source, MaxMembershipBytes+1))
	if err != nil {
		return nil, nil, 0, fmt.Errorf("read group membership TSV: %w", err)
	}
	if len(data) > MaxMembershipBytes {
		return nil, nil, 0, fmt.Errorf("group membership TSV exceeds %d bytes", MaxMembershipBytes)
	}
	// Strip a UTF-8 BOM before CSV parsing so a quoted header works as well.
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	reader := csv.NewReader(bytes.NewReader(data))
	reader.Comma = '\t'
	reader.FieldsPerRecord = 2
	reader.ReuseRecord = true
	header, err := reader.Read()
	if err != nil && err != io.EOF {
		return nil, nil, 0, fmt.Errorf("group membership TSV: %w", err)
	}
	if len(header) != 2 || header[0] != "group_id" || header[1] != "hgnc_id" {
		return nil, nil, 0, fmt.Errorf("group membership TSV requires the header group_id<TAB>hgnc_id")
	}

	var groups []groupTotals
	groupIndices := make(map[string]int)
	byID := make(map[string][]int)
	pairs := make(map[[2]string]struct{})
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, 0, fmt.Errorf("group membership TSV: %w", err)
		}
		line, _ := reader.FieldPos(0)
		if len(pairs) >= MaxMemberships {
			return nil, nil, 0, fmt.Errorf("group membership TSV exceeds %d memberships", MaxMemberships)
		}
		groupID, accession := record[0], record[1]
		if err := validatePair(groupID, accession); err != nil {
			return nil, nil, 0, fmt.Errorf("group membership TSV line %d: %w", line, err)
		}
		pair := [2]string{groupID, accession}
		if _, found := pairs[pair]; found {
			return nil, nil, 0, fmt.Errorf("group membership TSV line %d: duplicate membership for %q and %q", line, groupID, accession)
		}
		pairs[pair] = struct{}{}
		index, found := groupIndices[groupID]
		if !found {
			if len(groups) >= MaxGroups {
				return nil, nil, 0, fmt.Errorf("group membership TSV exceeds %d groups", MaxGroups)
			}
			index = len(groups)
			groupIndices[groupID] = index
			groups = append(groups, groupTotals{id: groupID})
		}
		byID[accession] = append(byID[accession], index)
	}
	return groups, byID, len(pairs), nil
}

func validatePair(groupID, accession string) error {
	if groupID == "" || len(groupID) > maxGroupBytes || !utf8.ValidString(groupID) ||
		groupID != strings.TrimSpace(groupID) || strings.ContainsFunc(groupID, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return fmt.Errorf("invalid group_id")
	}
	if len(accession) > maxAccessionBytes {
		return fmt.Errorf("hgnc_id exceeds %d bytes", maxAccessionBytes)
	}
	return hgnc.ValidateIdentifier(hgnc.KindHGNCID, accession)
}
