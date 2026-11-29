# Reproduce the annotation drift example

The result rows and weights are synthetic. Their gene identifiers and observed archive changes come from the public HGNC metadata files. The results include a rename under a stable accession, an ambiguous symbol, an ordinary missing identifier, an explicit withdrawal, and a merged/split record. The two repeated `N6AMT1` rows are deliberate.

Create an `archives` folder and download the following files into it using their given filenames. These links pin the exact objects from the HGNC quarterly archive. [`sources.json`](sources.json) lists their checksums. [HGNC archive and fields](https://www.genenames.org/download/archive/) · [HGNC data license](https://www.genenames.org/about/license/)

| Release | Approved records | Withdrawn records |
| --- | --- | --- |
| 2024-10-01 | [hgnc_complete_set_2024-10-01.txt](https://storage.googleapis.com/public-download-files/hgnc/archive/archive/quarterly/tsv/hgnc_complete_set_2024-10-01.txt?generation=1729278070886076) | [withdrawn_2024-10-01.tsv](https://storage.googleapis.com/public-download-files/hgnc/archive/archive/quarterly/tsv/withdrawn_2024-10-01.tsv?generation=1727794484232390) |
| 2026-10-06 | [hgnc_complete_set_2026-10-06.tsv](https://storage.googleapis.com/public-download-files/hgnc/archive/archive/quarterly/tsv/hgnc_complete_set_2026-10-06.tsv?generation=1791293906485185) | [withdrawn_2026-10-06.tsv](https://storage.googleapis.com/public-download-files/hgnc/archive/archive/quarterly/tsv/withdrawn_2026-10-06.tsv?generation=1791293905928029) |

The default run with `--memberships examples/memberships.tsv` keeps four rows in the example group before the change, totaling `5`. After the change it keeps two rows, totaling `3`. Rerun with `--include-previous-symbols` and a fresh output name to compare an explicit alternative that retains the four rows and a total of `5`. The report still shows the underlying rename and other identifiers needing inspection.

The stable-ID audit and group results use the same inputs. The group list is a fictional grouping chosen to demonstrate join behavior and does not describe a biological pathway.

From source, set `HGNC_FULL_ARCHIVE_DIR` to the absolute `archives` path and run `go test -count=1 ./...` to include independent full-archive tests. Normal unit tests require no archive downloads.
