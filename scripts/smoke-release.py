"""Verify a staged archive and replay both receipt formats with its executable."""

import argparse
from hashlib import file_digest, sha256
import json
from pathlib import Path
import platform
import re
import subprocess
from tempfile import TemporaryDirectory
import tarfile
from zipfile import ZipFile


ROOT = Path(__file__).resolve().parents[1]
BEFORE = "2025-01-01"
AFTER = "2026-01-01"
APPROVED_HEADER = "hgnc_id\tsymbol\tstatus\tprev_symbol\talias_symbol\n"
WITHDRAWN_HEADER = "HGNC_ID\tSTATUS\tWITHDRAWN_SYMBOL\tMERGED_INTO_REPORT(S) (i.e HGNC_ID|SYMBOL|STATUS)\n"


def fixture(folder):
    def save(filename, content):
        payload = content.encode("utf-8")
        (folder / filename).write_bytes(payload)
        return {"file": filename, "bytes": len(payload), "sha256": sha256(payload).hexdigest()}

    prefix = APPROVED_HEADER + "HGNC:55\tSAME\tApproved\t\t\n"
    snapshots = [
        {"date": BEFORE, "approved": save("before.tsv", prefix + "HGNC:70\tOLD\tApproved\t\t\n"),
         "withdrawn": save("before-withdrawn.tsv", WITHDRAWN_HEADER)},
        {"date": AFTER, "approved": save("after.tsv", prefix + "HGNC:70\tNEW\tApproved\tOLD\t\n"),
         "withdrawn": save("after-withdrawn.tsv", WITHDRAWN_HEADER)},
    ]
    manifest = {"format": "hgnc-release-audit/sources-v1", "provider": "HGNC", "taxonomyId": 9606,
                "license": "CC0-1.0", "snapshots": snapshots}
    save("sources.json", json.dumps(manifest))
    save("pairs.tsv", "symbol\thgnc_id\nSAME\tHGNC:55\nOLD\tHGNC:70\nSAME\tHGNC:70\n")
    save("results.tsv", "kind\tidentifier\nsymbol\tOLD\n")


def run(binary, expected, *arguments):
    result = subprocess.run([binary, *arguments], capture_output=True, timeout=30)
    if result.returncode != expected:
        raise ValueError(f"{arguments[0]} exited {result.returncode}, expected {expected}: {result.stderr!r}")
    return result.stdout.decode("utf-8").strip()


def replay_archived_pairs(binary, folder, archives):
    manifest = ROOT / "examples/pairs-sources.json"
    pairs = ROOT / "examples/pairs.tsv"
    receipt = folder / "archived-pair-receipt.json"
    common = ["--manifest", manifest, "--sources", archives.resolve(), "--pairs", pairs]
    run(binary, 1, "check-pairs", *common, "--baseline", "2024-07-02",
        "--candidate", "2024-10-01", "--output", receipt)
    actual = receipt.read_bytes()
    if actual != (ROOT / "site/examples/pairs.json").read_bytes():
        raise ValueError("The archived five-row example differs from the published viewer receipt")
    run(binary, 0, "verify", *common, "--receipt", receipt)
    receipt.write_bytes(actual + b" ")
    run(binary, 2, "verify", *common, "--receipt", receipt)
    print("The real HGNC archives reproduced the five-row receipt; edited receipt bytes were rejected.")


def smoke(archives, version, hgnc_archives=None, *, target=None):
    if not re.fullmatch(r"dev|v[0-9]+\.[0-9]+\.[0-9]+", version):
        raise ValueError("Version must be dev or vMAJOR.MINOR.PATCH")
    citation = (ROOT / "CITATION.cff").read_text(encoding="utf-8")
    version_line = next(line for line in citation.splitlines() if line.startswith("version:"))
    source_version = version_line.split(":", 1)[1].strip().strip("\"'")
    if version != "dev" and version != f"v{source_version}":
        raise ValueError("Requested package version differs from the source citation")

    system = platform.system().lower()
    architectures = {"amd64": "amd64", "x86_64": "amd64", "arm64": "arm64", "aarch64": "arm64"}
    architecture = architectures.get(platform.machine().lower())
    if system not in {"darwin", "linux", "windows"} or architecture is None:
        raise ValueError("Host operating system or architecture is unsupported")
    host_target = f"{system}-{architecture}"
    if target is not None and target != host_target:
        raise ValueError(f"Release target {target} needs a matching native host. Detected {host_target}.")
    extension = ".zip" if system == "windows" else ".tar.gz"
    bundle = archives / f"hgnc-release-audit-{version}-{host_target}{extension}"
    checksums = dict(line.split(maxsplit=1)[::-1] for line in (archives / "SHA256SUMS.txt").read_text("ascii").splitlines())
    with bundle.open("rb") as stream:
        if file_digest(stream, "sha256").hexdigest() != checksums.get(bundle.name):
            raise ValueError(f"Archive checksum did not match: {bundle.name}")

    with TemporaryDirectory(prefix="hgnc-release-smoke-") as temporary:
        folder = Path(temporary)
        binary = folder / ("hgnc-release-audit.exe" if system == "windows" else "hgnc-release-audit")
        if system == "windows":
            with ZipFile(bundle) as zipped:
                binary.write_bytes(zipped.read(binary.name))
        else:
            with tarfile.open(bundle, "r:gz") as zipped:
                member = zipped.getmember(binary.name)
                if not member.isfile() or member.mode != 0o755:
                    raise ValueError("Expected an executable regular file")
                with zipped.extractfile(member) as stream:
                    binary.write_bytes(stream.read())
                binary.chmod(0o755)
        if run(binary, 0, "--version") != f"hgnc-release-audit {source_version}":
            raise ValueError("Executable version differs from the source citation")
        fixture(folder)
        common = ["--manifest", folder / "sources.json", "--sources", folder]
        dates = ["--baseline", BEFORE, "--candidate", AFTER]
        pairs = ["--pairs", folder / "pairs.tsv"]
        paired_receipt = folder / "pair-receipt.json"
        run(binary, 1, "check-pairs", *common, *dates, *pairs, "--output", paired_receipt)
        report = json.loads(paired_receipt.read_bytes())
        if report["summary"] != {"rows": 3, "needs_attention": 2}:
            raise ValueError("Unexpected paired result counts")
        states = [(row["before"]["state"], row["after"]["state"]) for row in report["rows"]]
        if states != [("approved", "approved"), ("approved", "previous_symbol"), ("mismatch", "mismatch")]:
            raise ValueError("The staged executable changed the expected pair findings")
        run(binary, 0, "verify", *common, *pairs, "--receipt", paired_receipt)
        results = ["--results", folder / "results.tsv"]
        legacy_receipt = folder / "legacy-receipt.json"
        run(binary, 0, "audit", *common, *dates, *results, "--output", legacy_receipt)
        run(binary, 0, "verify", *common, *results, "--receipt", legacy_receipt)
        if hgnc_archives is not None:
            replay_archived_pairs(binary, folder, hgnc_archives)
    print(f"{bundle.name} passed paired and single-column receipt checks")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--archives", required=True, type=Path)
    parser.add_argument("--version", required=True)
    parser.add_argument("--target", metavar="OS-ARCH", help="require this native host target, for example windows-amd64")
    parser.add_argument("--hgnc-archives", type=Path, help="replay the real five-row example using four local HGNC archives")
    options = parser.parse_args()
    smoke(options.archives.resolve(), options.version, options.hgnc_archives, target=options.target)
