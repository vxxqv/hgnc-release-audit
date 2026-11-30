# HGNC Release Audit

[![CI](https://github.com/vxxqv/hgnc-release-audit/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/vxxqv/hgnc-release-audit/actions/workflows/ci.yml) [![Software archive](https://zenodo.org/badge/DOI/10.5281/zenodo.24660313.svg)](https://doi.org/10.5281/zenodo.24660313)

See which rows in a saved results table change when the underlying gene nomenclature release changes. HGNC Release Audit compares two explicitly pinned HGNC archive pairs, keeps every input row, and shows which identifiers remain stable, match multiple accessions, or have an explicit withdrawal record.

[Documentation and interactive example](https://vxxqv.github.io/hgnc-release-audit/) · [Release downloads](https://github.com/vxxqv/hgnc-release-audit/releases)

## Quickstart

Install the binary for your system from the release page, or build from source with Go 1.25 or newer.

```sh
go build ./cmd/hgnc-release-audit
```

Start with the [worked example](examples/README.md). It uses an eight-row synthetic results table and four generation-pinned public HGNC files. Existing releases are identified at the byte level. The command runs locally and accepts no network source argument.

```sh
hgnc-release-audit audit --manifest examples/sources.json --sources archives --baseline 2024-10-01 --candidate 2026-10-06 --results examples/results.tsv --memberships examples/memberships.tsv --output receipt.json
hgnc-release-audit verify --manifest examples/sources.json --sources archives --results examples/results.tsv --memberships examples/memberships.tsv --receipt receipt.json
```

Open the saved receipt in the [browser viewer](https://vxxqv.github.io/hgnc-release-audit/). A locally opened file stays in the browser. To view the site offline, serve `site/` from your own machine or open `site/index.html` and load the receipt.

## Why pin a release?

A familiar symbol can change while the stable HGNC accession stays fixed. In the worked example, `HGNC:16021` changed its approved symbol from `N6AMT1` to `HEMK2`. The later release records the older name as a previous symbol. A strict join loses both rows labeled `N6AMT1` even though the stable accession is still present. The audit reports the label change, match evidence, and affected rows separately. [HGNC symbol report](https://rest.genenames.org/fetch/hgnc_id/HGNC:16021)

The same report shows a symbol with two possible accessions and distinguishes an ordinary missing entry from provider-recorded withdrawal or merge/split. Merge and split candidates are shown as provider evidence for inspection. [HGNC archive](https://www.genenames.org/download/archive/) · [Match and receipt rules](docs/receipt.md)

## Audit an existing table

Use a UTF-8 TSV with a header. The default identifier column is `identifier` and `kind` selects `symbol` or `hgnc_id` for each row. Use `--id-column` and `--namespace` to point at your own column and a fixed namespace. Optional `row_id` labels are retained, including repeated labels. Each report row records its original physical line number. Optional `weight` accepts finite signed decimals for group joins. Other columns stay out of the report.

An optional `--memberships` TSV contains `group_id` and `hgnc_id` columns. The audit joins independently resolved rows to the same fixed membership list under each release. The default includes a unique stable-ID or approved-symbol match. `--include-previous-symbols` also admits an unambiguous recorded previous symbol. Ambiguous, alias-only, and withdrawn records remain available for review outside the group totals. The group report compares joins and exact sums for the supplied weights.

`audit` exits `0` when it finishes. `--fail-on-attention` makes a completed audit exit `1` if a row needs review and still produces the report. An input or I/O error exits `2`. A receipt generated with `--output` uses a new filename. `verify` reruns the audit, including any saved group policy, and checks the resulting JSON byte for byte against the saved receipt. Supply `--memberships` again if the receipt used it.

## Check symbol and accession pairs

Use `check-pairs` when your exported table already supplies both a symbol and its intended HGNC accession. The receipt shows where they agree, where an older or ambiguous symbol still supports the accession, and where the symbol only supports other accessions. Every finding retains the separate symbol and accession evidence from both releases. [Replay the paired example with a verified v0.2.0 binary](docs/check-pairs.md)

## Scope

The tool supports human HGNC identifiers and symbol metadata. It compares exactly the archived evidence it was given. Annotation identity and join coverage support review of an existing results table. Statistical significance, the suitability of the original measurements, enrichment, and biological interpretations are outside the audit.

- [Versioned source archive for 0.2.1](https://doi.org/10.5281/zenodo.24665757)
- [Reproduce the archived example](examples/README.md)
- [Input details and receipt format](docs/receipt.md)
- [License](LICENSE) · [Citation](CITATION.cff) · [Contributing](CONTRIBUTING.md) · [Security policy](SECURITY.md)
