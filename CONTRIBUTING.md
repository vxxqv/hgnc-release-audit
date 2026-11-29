# Contributing

Report a discrepancy with the smallest synthetic TSV that reproduces it, the intended namespace, the two source profiles and archive hashes, and the expected report fields. Omit private labels, measurements, and unpublished identifiers from public examples.

Run `go test -count=1 ./...` and `go vet ./...` from the repository root. To test both complete archive pairs, download the four files in the [worked example](examples/README.md), set `HGNC_FULL_ARCHIVE_DIR` to their directory, and run the same tests. A new adapter or match policy needs evidence from the corresponding provider's documentation and fixtures with a known outcome.
