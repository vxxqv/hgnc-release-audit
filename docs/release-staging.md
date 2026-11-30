# Stage native release archives

From the tagged checkout, use Go 1.27.4 and Python 3.12 to stage the x64 and ARM64 archives for Linux, macOS, and Windows. [Native release staging workflow](../.github/workflows/release-staging.yml)

```sh
python -B scripts/stage-release.py --version v0.2.0 --output dist
python -B scripts/smoke-release.py --archives dist --version v0.2.0
```

For a branch rehearsal, use `dev` in both commands. Release staging checks the version in `CITATION.cff`, builds with cgo disabled, checks the binary platform and archive members, and records each archive's SHA-256. The smoke test opens the native package for the current host and replays a synthetic paired receipt and a single-column audit offline.

To test the released binary against the full paired example, save the four [pinned HGNC files](check-pairs.md#save-the-pinned-hgnc-files) in `archives` and the native release archive and `SHA256SUMS.txt` in `dist`. From this checkout, run:

```sh
python -B scripts/smoke-release.py --archives dist --version v0.2.0 --hgnc-archives archives
```

The extra check replays the five-pair example locally, compares it byte for byte with the viewer fixture, and checks that `verify` rejects an edited receipt. It reads the binary and HGNC files from your machine.

GitHub runs staging by tag and tests the staged executables on Linux, macOS, and Windows. Once all three native jobs pass for the intended commit, download `native-release-archives` and verify the six assets against `SHA256SUMS.txt` before publishing. Exact archive bytes can depend on the compiler, Python, and compression library versions.
