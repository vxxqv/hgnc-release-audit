# Check an exported symbol against its HGNC accession

Use `check-pairs` to audit a table that already has the two identifiers on each row. For example, an output row can contain `BRCA1` and `HGNC:15822`. The symbol and accession each identify an approved record, but their records differ. Checking each column in isolation misses that conflict. [HGNC symbol report fields](https://www.genenames.org/help/symbol-report/) · [HGNChelper discussion of ambiguous symbols](https://github.com/waldronlab/HGNChelper/issues/19#issuecomment-1788972846)

## Install the pinned binary

Use the [v0.2.0 tagged source](https://github.com/vxxqv/hgnc-release-audit/tree/v0.2.0) for the example input and manifest. From its root, download and check the archive for your platform. The commands below cover Linux and Windows x86-64. On another platform, choose its asset from the same release, verify its entry in `SHA256SUMS.txt`, and use its executable path in the replay. [v0.2.0 release](https://github.com/vxxqv/hgnc-release-audit/releases/tag/v0.2.0)

```sh
git clone --depth 1 --branch v0.2.0 https://github.com/vxxqv/hgnc-release-audit.git
cd hgnc-release-audit
```

**Linux Bash**

```bash
(
    set -euo pipefail
    asset=hgnc-release-audit-v0.2.0-linux-amd64.tar.gz
    mkdir -p build/pair-release
    cd build/pair-release
    curl --fail --silent --show-error --location --proto '=https' --proto-redir '=https' \
        --output "$asset" "https://github.com/vxxqv/hgnc-release-audit/releases/download/v0.2.0/$asset"
    printf '%s  %s\n' '78b8656059c4f2afaf9a9f2104c3d269f8fe31097c530df358e962421c1c3663' "$asset" | sha256sum --check --strict -
    tar -xzf "$asset" hgnc-release-audit
    ./hgnc-release-audit --version
)
```

**Windows PowerShell**

```powershell
$folder = 'build/pair-release'
$asset = 'hgnc-release-audit-v0.2.0-windows-amd64.zip'
New-Item -ItemType Directory -Path $folder -Force | Out-Null
$zip = Join-Path $folder $asset
Invoke-WebRequest -Uri "https://github.com/vxxqv/hgnc-release-audit/releases/download/v0.2.0/$asset" -OutFile $zip -ErrorAction Stop
if ((Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash -ne 'a9d88892eaae523f75f29065fd0fc316f786c34398a7929404fb89987414d21d') {
    throw 'The downloaded archive does not match the published SHA-256.'
}
Expand-Archive -LiteralPath $zip -DestinationPath $folder -ErrorAction Stop
& (Join-Path $folder 'hgnc-release-audit.exe') --version
```

Both commands print `hgnc-release-audit 0.2.0`.

## Save the pinned HGNC files

Create an `archives` directory and save all four files using the filenames below. The manifest pins their contents and `check-pairs` verifies them before auditing. [Pinned snapshot metadata](../examples/pairs-sources.json) · [HGNC archive and field definitions](https://www.genenames.org/download/archive/)

| Release | Approved records | Withdrawn records |
| --- | --- | --- |
| 2024-07-02 | [hgnc_complete_set_2024-07-02.txt](https://storage.googleapis.com/public-download-files/hgnc/archive/archive/quarterly/tsv/hgnc_complete_set_2024-07-02.txt?generation=1727794489558035) | [withdrawn_2024-07-02.txt](https://storage.googleapis.com/public-download-files/hgnc/archive/archive/quarterly/tsv/withdrawn_2024-07-02.txt?generation=1727794473120450) |
| 2024-10-01 | [hgnc_complete_set_2024-10-01.txt](https://storage.googleapis.com/public-download-files/hgnc/archive/archive/quarterly/tsv/hgnc_complete_set_2024-10-01.txt?generation=1729278070886076) | [withdrawn_2024-10-01.tsv](https://storage.googleapis.com/public-download-files/hgnc/archive/archive/quarterly/tsv/withdrawn_2024-10-01.tsv?generation=1727794484232390) |

## Replay offline

Run from the tagged source root with a new output filename. Both commands read the executable's inputs from disk.

**Linux Bash**

```bash
(
    set -euo pipefail
    cli=./build/pair-release/hgnc-release-audit
    status=0
    "$cli" check-pairs --manifest examples/pairs-sources.json --sources archives \
        --baseline 2024-07-02 --candidate 2024-10-01 --pairs examples/pairs.tsv \
        --output pair-receipt.json || status=$?
    test "$status" -eq 1
    "$cli" verify --manifest examples/pairs-sources.json --sources archives \
        --pairs examples/pairs.tsv --receipt pair-receipt.json
)
```

**Windows PowerShell**

```powershell
$cli = './build/pair-release/hgnc-release-audit.exe'
$inputs = @('--manifest', 'examples/pairs-sources.json', '--sources', 'archives', '--pairs', 'examples/pairs.tsv')
& $cli check-pairs @inputs --baseline 2024-07-02 --candidate 2024-10-01 --output pair-receipt.json
if ($LASTEXITCODE -ne 1) { throw 'Expected a pair receipt with findings and exit 1.' }
& $cli verify @inputs --receipt pair-receipt.json
if ($LASTEXITCODE -ne 0) { throw 'The saved receipt did not replay.' }
```

`check-pairs` exits `1` and writes a valid report with five rows, four needing review. `verify` exits `0` when it reproduces the report byte for byte. The input rows are synthetic. The archive evidence includes the official change from `C2orf50` to `CIMIP5` for `HGNC:26324`, and the use of `OXR1` as both the approved symbol for `HGNC:15822` and an alias for `HGNC:4848`. [HGNC announcement of the rename](https://blog.genenames.org/hgnc/2024/10/25/Autumn_Newsletter_2024) · [HGNC discussion of the OXR1 collision](https://www.genenames.org/files/PMID34626580.pdf)

| Example row | July finding | October finding |
| --- | --- | --- |
| `BRCA1`, `HGNC:1100` | `approved` | `approved` |
| `C2orf50`, `HGNC:26324` | `approved` | `previous_symbol` |
| `OXR1`, `HGNC:15822` | `ambiguous_supported` | `ambiguous_supported` |
| `BRCA1`, `HGNC:15822` | `mismatch` | `mismatch` |
| `BRCA1`, `HGNC:0` | `unresolved` | `unresolved` |

## Report and exit codes

Use a UTF-8 TSV with `symbol` and `hgnc_id` headers. Both values are required on every row and are interpreted literally. Each identifier is limited to 128 bytes. An optional `row_id` is carried through along with the physical input line number, including when multiple rows share the same label. Other columns stay out of the receipt. Input limits are 8 MiB and 25,000 rows.

The `hgnc-release-audit/pairs-v1` receipt records the comparison dates, pinned archive descriptors, and exact source manifest and pair-table SHA-256 values. Each row includes its input pair and both dated findings. Each finding includes the full accession and symbol lookups, preserving all competing approved accessions and any explicit withdrawal or reported replacement evidence for the supplied accession. The command leaves input symbols and accessions as supplied.

| Finding | Interpretation |
| --- | --- |
| `approved` | The symbol uniquely matches the supplied active accession as its approved symbol. |
| `previous_symbol` | The symbol uniquely matches the supplied active accession as a recorded previous symbol. |
| `alias` | The symbol uniquely matches the supplied active accession through alias evidence alone. |
| `ambiguous_supported` | The supplied active accession is among multiple approved accessions that support the symbol. |
| `mismatch` | The accession is active and the symbol has candidates, all for other accessions. |
| `unresolved` | The supplied accession is missing or withdrawn, or the symbol has no active candidates. |

`check-pairs` exits `0` when every pair is `approved` in both releases. Any other finding produces a report with exit `1`. Invalid input, archive integrity failures, and I/O errors exit `2`. A saved report containing findings can still verify with exit `0`. Supply `--pairs` to verify the pair format and `--results` to verify the single-column audit format.
