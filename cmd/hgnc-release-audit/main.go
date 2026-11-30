package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/vxxqv/hgnc-release-audit/internal/audit"
	"github.com/vxxqv/hgnc-release-audit/internal/hgnc"
	"github.com/vxxqv/hgnc-release-audit/internal/impact"
	"github.com/vxxqv/hgnc-release-audit/internal/snapshot"
)

const version = "0.2.1"
const maxReportBytes = 32 * 1024 * 1024

type inputs struct {
	manifest    string
	sources     string
	results     string
	memberships string
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprintln(stdout, "Usage: hgnc-release-audit audit [flags] | check-pairs [flags] | verify [flags] | --version")
		fmt.Fprintln(stdout, "Compare a saved table or identifier pairs across two pinned local HGNC releases.")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	if len(args) == 1 && args[0] == "--version" {
		fmt.Fprintln(stdout, "hgnc-release-audit", version)
		return 0
	}
	var err error
	var status int
	switch args[0] {
	case "audit":
		status, err = runAudit(args[1:], stdout, stderr)
	case "check-pairs":
		status, err = runCheckPairs(args[1:], stdout, stderr)
	case "verify":
		status, err = runVerify(args[1:], stdout, stderr)
	default:
		status, err = 2, fmt.Errorf("unknown command %q", args[0])
	}
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintln(stderr, "hgnc-release-audit:", err)
		return 2
	}
	return status
}

func addReferenceInputs(flags *flag.FlagSet) *inputs {
	paths := new(inputs)
	flags.StringVar(&paths.manifest, "manifest", "", "JSON manifest with approved and withdrawn file checksums")
	flags.StringVar(&paths.sources, "sources", "", "directory containing the pinned archive files")
	return paths
}

func addInputs(flags *flag.FlagSet) *inputs {
	paths := addReferenceInputs(flags)
	flags.StringVar(&paths.results, "results", "", "input results table (UTF-8 TSV)")
	flags.StringVar(&paths.memberships, "memberships", "", "optional group_id and hgnc_id membership TSV")
	return paths
}

func runAudit(args []string, stdout, stderr io.Writer) (int, error) {
	flags := flag.NewFlagSet("audit", flag.ContinueOnError)
	flags.SetOutput(stderr)
	paths := addInputs(flags)
	baseline := flags.String("baseline", "", "baseline manifest release date YYYY-MM-DD")
	candidate := flags.String("candidate", "", "candidate manifest release date YYYY-MM-DD")
	idColumn := flags.String("id-column", "identifier", "identifier column in the results table")
	namespace := flags.String("namespace", "", "literal hgnc_id or symbol; defaults to the kind column")
	output := flags.String("output", "", "create a new JSON file rather than writing to stdout")
	gate := flags.Bool("fail-on-attention", false, "exit 1 when any row needs review; still write the report")
	previous := flags.Bool("include-previous-symbols", false, "allow unambiguous recorded previous symbols in group joins")
	if err := flags.Parse(args); err != nil {
		return 2, err
	}
	if flags.NArg() != 0 {
		return 2, errors.New("unexpected positional arguments to audit")
	}
	comparison := audit.Comparison{Baseline: *baseline, Candidate: *candidate}
	options := audit.TableOptions{IdentifierColumn: *idColumn, Kind: hgnc.Kind(*namespace)}
	report, err := buildReport(*paths, comparison, options, *previous)
	if err != nil {
		return 2, err
	}
	if err := writeReport(stdout, *output, report); err != nil {
		return 2, err
	}
	if *gate && report.Summary.NeedsAttention > 0 {
		return 1, nil
	}
	return 0, nil
}

func runVerify(args []string, stdout, stderr io.Writer) (int, error) {
	flags := flag.NewFlagSet("verify", flag.ContinueOnError)
	flags.SetOutput(stderr)
	paths := addInputs(flags)
	pairs := flags.String("pairs", "", "input symbol and hgnc_id TSV for a check-pairs report")
	receipt := flags.String("receipt", "", "saved JSON audit report")
	if err := flags.Parse(args); err != nil {
		return 2, err
	}
	if flags.NArg() != 0 || *receipt == "" {
		return 2, errors.New("verify requires --receipt and no positional arguments")
	}
	saved, err := openRegular(*receipt)
	if err != nil {
		return 2, err
	}
	defer saved.Close()
	raw, err := io.ReadAll(io.LimitReader(saved, maxReportBytes+1))
	if err != nil {
		return 2, err
	}
	if len(raw) > maxReportBytes {
		return 2, errors.New("saved report exceeds 32 MiB")
	}
	var metadata struct {
		Format      string             `json:"format"`
		Comparison  audit.Comparison   `json:"comparison"`
		Options     audit.TableOptions `json:"options"`
		GroupImpact *struct {
			IncludePreviousSymbols bool `json:"includePreviousSymbols"`
		} `json:"group_impact"`
	}
	if err := json.Unmarshal(raw, &metadata); err != nil || (metadata.Format != audit.Format && metadata.Format != audit.PairsFormat) {
		return 2, fmt.Errorf("expected a %s or %s JSON report", audit.Format, audit.PairsFormat)
	}
	if metadata.Format == audit.PairsFormat {
		if *pairs == "" || paths.results != "" || paths.memberships != "" {
			return 2, errors.New("supply --pairs without --results or --memberships for a pair report")
		}
		report, err := buildPairReport(*paths, *pairs, metadata.Comparison)
		if err != nil {
			return 2, err
		}
		if err := requireReproduction(raw, report); err != nil {
			return 2, err
		}
		fmt.Fprintf(stdout, "Verified all identifier pairs in the %d-row table against both archived releases.\n", report.Summary.Rows)
		return 0, nil
	}
	if *pairs != "" {
		return 2, errors.New("supply --results without --pairs for an audit report")
	}
	if (metadata.GroupImpact != nil) != (paths.memberships != "") {
		return 2, errors.New("supply --memberships exactly when the saved report used a membership table")
	}
	previous := metadata.GroupImpact != nil && metadata.GroupImpact.IncludePreviousSymbols
	report, err := buildReport(*paths, metadata.Comparison, metadata.Options, previous)
	if err != nil {
		return 2, err
	}
	if err := requireReproduction(raw, report); err != nil {
		return 2, err
	}
	fmt.Fprintf(stdout, "Verified %d result rows against both archived releases.\n", report.Summary.Rows)
	return 0, nil
}

func buildReport(paths inputs, comparison audit.Comparison, options audit.TableOptions, previous bool) (audit.Report, error) {
	var report audit.Report
	if paths.manifest == "" || paths.sources == "" || paths.results == "" {
		return report, errors.New("provide --manifest, --sources, and --results")
	}
	if comparison.Baseline == "" || comparison.Candidate == "" || comparison.Baseline == comparison.Candidate {
		return report, errors.New("provide two different releases")
	}
	if options.IdentifierColumn == "" {
		return report, errors.New("identifier column must be nonempty")
	}
	if options.Kind != "" && options.Kind != hgnc.KindSymbol && options.Kind != hgnc.KindHGNCID {
		return report, fmt.Errorf("unsupported namespace %q", options.Kind)
	}
	if previous && paths.memberships == "" {
		return report, errors.New("--include-previous-symbols requires --memberships")
	}
	manifest, manifestHash, err := readComparisonManifest(paths.manifest, comparison)
	if err != nil {
		return report, err
	}
	resultsFile, err := openRegular(paths.results)
	if err != nil {
		return report, err
	}
	defer resultsFile.Close()
	rows, resultsHash, err := audit.ReadTable(resultsFile, options)
	if err != nil {
		return report, err
	}
	baseline, candidate, err := loadComparison(paths.sources, manifest.Snapshots[0], manifest.Snapshots[1])
	if err != nil {
		return report, err
	}
	summary, err := audit.AssessRows(rows, baseline, candidate)
	if err != nil {
		return report, err
	}
	var groupImpact *audit.GroupImpact
	if paths.memberships != "" {
		groupImpact, err = compareMemberships(paths.memberships, rows, previous)
		if err != nil {
			return report, err
		}
	}
	return audit.Report{
		Format: audit.Format, SourceManifestSHA256: manifestHash, ResultsSHA256: resultsHash,
		Sources: manifest, Comparison: comparison, Rows: rows, Summary: summary, Options: options, GroupImpact: groupImpact,
	}, nil
}

func readComparisonManifest(path string, comparison audit.Comparison) (snapshot.Manifest, string, error) {
	file, err := openRegular(path)
	if err != nil {
		return snapshot.Manifest{}, "", err
	}
	defer file.Close()
	manifest, hash, err := snapshot.ReadManifest(file)
	if err != nil {
		return snapshot.Manifest{}, "", err
	}
	before, err := manifest.Find(comparison.Baseline)
	if err != nil {
		return snapshot.Manifest{}, "", err
	}
	after, err := manifest.Find(comparison.Candidate)
	if err != nil {
		return snapshot.Manifest{}, "", err
	}
	manifest.Snapshots = []snapshot.Release{before, after}
	return manifest, hash, nil
}

func loadComparison(directory string, before, after snapshot.Release) (*hgnc.Release, *hgnc.Release, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	baseline, err := loadRelease(root, before)
	if err != nil {
		return nil, nil, fmt.Errorf("baseline %s: %w", before.Date, err)
	}
	candidate, err := loadRelease(root, after)
	if err != nil {
		return nil, nil, fmt.Errorf("candidate %s: %w", after.Date, err)
	}
	return baseline, candidate, nil
}

func compareMemberships(path string, rows []audit.Row, previous bool) (*audit.GroupImpact, error) {
	file, err := openRegular(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	contents, err := io.ReadAll(io.LimitReader(file, audit.MaxTableBytes+1))
	if err != nil {
		return nil, err
	}
	if len(contents) > audit.MaxTableBytes {
		return nil, errors.New("membership TSV exceeds 8 MiB")
	}
	observed := make([]impact.Row, len(rows))
	for i, row := range rows {
		observed[i] = impact.Row{Number: row.Line, Weight: row.Weight, Before: row.Before, After: row.After}
	}
	result, err := impact.Compare(observed, bytes.NewReader(contents), impact.Options{IncludePreviousSymbols: previous})
	if err != nil {
		return nil, fmt.Errorf("audit group joins: %w", err)
	}
	return &audit.GroupImpact{MembershipSHA256: fmt.Sprintf("%x", sha256.Sum256(contents)), Result: result}, nil
}

func loadRelease(root *os.Root, source snapshot.Release) (*hgnc.Release, error) {
	approved, err := source.Approved.Verified(root)
	if err != nil {
		return nil, err
	}
	withdrawn, err := source.Withdrawn.Verified(root)
	if err != nil {
		return nil, err
	}
	return hgnc.Load(bytes.NewReader(approved), bytes.NewReader(withdrawn))
}

func openRegular(path string) (*os.File, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%q is not a regular file", filepath.Base(path))
	}
	return os.Open(path)
}

func encode(report any) ([]byte, error) {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, err
	}
	if len(data)+1 > maxReportBytes {
		return nil, errors.New("report exceeds 32 MiB; split the results table")
	}
	return append(data, '\n'), nil
}

func writeReport(stdout io.Writer, output string, report any) error {
	payload, err := encode(report)
	if err != nil {
		return err
	}
	if output != "" {
		return createFile(output, payload)
	}
	_, err = stdout.Write(payload)
	return err
}

func requireReproduction(saved []byte, report any) error {
	reproduced, err := encode(report)
	if err != nil {
		return err
	}
	if !bytes.Equal(reproduced, saved) {
		return errors.New("report differs from the audit reproduced using the supplied inputs")
	}
	return nil
}

func createFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}
