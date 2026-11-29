package main

import (
	"errors"
	"flag"
	"io"

	"github.com/vxxqv/hgnc-release-audit/internal/audit"
)

func runCheckPairs(args []string, stdout, stderr io.Writer) (int, error) {
	flags := flag.NewFlagSet("check-pairs", flag.ContinueOnError)
	flags.SetOutput(stderr)
	paths := addReferenceInputs(flags)
	pairs := flags.String("pairs", "", "UTF-8 TSV with symbol and hgnc_id columns")
	baseline := flags.String("baseline", "", "baseline manifest release date YYYY-MM-DD")
	candidate := flags.String("candidate", "", "candidate manifest release date YYYY-MM-DD")
	output := flags.String("output", "", "create a new JSON file rather than writing to stdout")
	if err := flags.Parse(args); err != nil {
		return 2, err
	}
	if flags.NArg() != 0 {
		return 2, errors.New("unexpected positional arguments to check-pairs")
	}
	comparison := audit.Comparison{Baseline: *baseline, Candidate: *candidate}
	report, err := buildPairReport(*paths, *pairs, comparison)
	if err != nil {
		return 2, err
	}
	if err := writeReport(stdout, *output, report); err != nil {
		return 2, err
	}
	if report.Summary.NeedsAttention != 0 {
		return 1, nil
	}
	return 0, nil
}

func buildPairReport(paths inputs, pairs string, comparison audit.Comparison) (audit.PairReport, error) {
	var report audit.PairReport
	if paths.manifest == "" || paths.sources == "" || pairs == "" {
		return report, errors.New("provide --manifest, --sources, and --pairs")
	}
	if comparison.Baseline == "" || comparison.Candidate == "" || comparison.Baseline == comparison.Candidate {
		return report, errors.New("provide two different releases")
	}
	manifest, manifestHash, err := readComparisonManifest(paths.manifest, comparison)
	if err != nil {
		return report, err
	}
	file, err := openRegular(pairs)
	if err != nil {
		return report, err
	}
	defer file.Close()
	rows, pairsHash, err := audit.ReadPairs(file)
	if err != nil {
		return report, err
	}
	baseline, candidate, err := loadComparison(paths.sources, manifest.Snapshots[0], manifest.Snapshots[1])
	if err != nil {
		return report, err
	}
	summary, err := audit.AssessPairs(rows, baseline, candidate)
	if err != nil {
		return report, err
	}
	return audit.PairReport{
		Format: audit.PairsFormat, SourceManifestSHA256: manifestHash, PairsSHA256: pairsHash,
		Sources: manifest, Comparison: comparison, Rows: rows, Summary: summary,
	}, nil
}
