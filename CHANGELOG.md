# Changelog

## 0.2.1

- Preserve digest-bound manifests, tables, and receipts across Windows checkouts.
- Replay the paired symbol and accession example with a checksum-verified binary and pinned HGNC archives.
- Add an optional full archive replay to release smoke testing.

## 0.2.0

- Check the relationship between an exported gene symbol and its supplied HGNC accession. Keep the independent lookups and both release findings in a paired receipt.
- Reproduce the new paired report with `verify --pairs`. Prior single-column receipts and verification inputs keep their existing format.
- Add a synthetic five-row example checked against two pinned official releases.

## 0.1.0

- Compare pinned HGNC releases, preserve literal result rows, and report annotation and fixed-membership join changes.
