# Input and receipt reference

## Source manifest

Use `hgnc-release-audit/sources-v1`, `provider: HGNC`, `taxonomyId: 9606`, and `license: CC0-1.0`. The manifest contains dated snapshots. Each snapshot has `approved` and `withdrawn` entries with a local filename, exact byte count, and lowercase SHA-256. When available, also record a generation and the provider's base64 MD5. The audit checks both digests if supplied. Archive URLs and object generations record where bytes came from. The command opens local files only. Trust in the assertions of a source manifest depends on how that manifest was prepared. [HGNC fields and archive policy](https://www.genenames.org/download/archive/) · [Release metadata example](../examples/sources.json)

Use the matching complete-set and withdrawn TSVs from each selected date. Different release dates can be compared in either direction. The command preserves the direction explicitly in the receipt.

## Results inputs

`row_id` is an optional human-readable label. The audit uses the physical TSV line to retain and distinguish repeated rows. `kind` can be `hgnc_id` or `symbol` unless `--namespace` fixes it for the table. The `identifier` column is configurable. The parser preserves case and never strips suffixes or changes identifiers. A weight column is optional and is interpreted only if the group audit runs. Blank weights remain missing. If any included row lacks a weight, the total for that group and release is unknown. A weighted group with no included rows has exact total zero.

An accession absent from both approved and withdrawn files is `not_seen`. An approved symbol, previous symbol, or alias can supply evidence for a match. Two distinct approved accessions supporting the same symbol produce `ambiguous`, even if one source field is the approved name and another is an alias. An explicit withdrawn record is `withdrawn` or `merged_or_split` according to the provider status. Reported replacements are carried as evidence with their original status. [HGNC symbol report guide](https://www.genenames.org/help/symbol-report/) · [HGNC withdrawn data guide](https://www.genenames.org/help/custom-downloads/)

## Report fields

| Field | Meaning |
| --- | --- |
| `format` | `hgnc-release-audit/report-v1` |
| `source_manifest_sha256`, `results_sha256` | SHA-256 over the exact supplied bytes, including line endings |
| `comparison`, `sources` | Direction, selected dated snapshots, and declared and verified archive fingerprints |
| `rows` | Original line number and label, namespace and identifier, evidence before and after, changes, and review flag |
| `summary` | Row count, number with changed evidence, and number needing review |
| `options` | Identifier column and any fixed namespace used for reproduction |
| `group_impact` | Optional membership file SHA-256, join policy, exact totals, and seen source lines |

`changes` can contain `state_changed`, `candidate_ids_changed`, `approved_symbol_changed`, `match_evidence_changed`, and `withdrawal_changed`. A row needs review when evidence changes or a release supplies anything short of a unique stable accession or approved symbol. An unchanged ambiguous row therefore still needs review. Group membership is evaluated separately from the review flag.

Receipts contain result identifiers, optional weights, and labels. Inspect them before publishing. The audited file paths are local and are omitted from the report. The release fixes package limits at 64 MiB per archive, 8 MiB per input table, 25,000 result records, 250,000 candidate matches, and 32 MiB per receipt. If a table exceeds the report budget, split it using a documented, stable rule before running the audit. Splitting changes reported physical line numbers.
