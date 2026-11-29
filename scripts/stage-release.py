"""Build and check the six native release archives from this source tree."""

import argparse
from gzip import GzipFile
import hashlib
from io import BytesIO
import os
from pathlib import Path
import re
import subprocess
import tarfile
from tempfile import TemporaryDirectory
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo


ROOT = Path(__file__).resolve().parents[1]
TARGETS = tuple((os_name, arch) for os_name in ("darwin", "linux", "windows") for arch in ("amd64", "arm64"))


def sha256(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def package_zip(path, contents, binary):
    with ZipFile(path, "w") as archive:
        for name, data in contents.items():
            file = ZipInfo(name)
            file.create_system = 3
            file.external_attr = (0o100755 if name == binary else 0o100644) << 16
            archive.writestr(file, data, compress_type=ZIP_DEFLATED)
    with ZipFile(path) as archive:
        actual = {name: archive.read(name) for name in archive.namelist()}
        if archive.testzip() is not None or actual != contents:
            raise ValueError(f"Archive failed byte verification: {path.name}")


def package_tar(path, contents, binary):
    with path.open("wb") as stream, GzipFile(filename="", mode="wb", fileobj=stream, mtime=0) as gzip:
        with tarfile.open(fileobj=gzip, mode="w") as archive:
            for name, data in contents.items():
                file = tarfile.TarInfo(name)
                file.size = len(data)
                file.mode = 0o755 if name == binary else 0o644
                archive.addfile(file, BytesIO(data))
    with tarfile.open(path, "r:gz") as archive:
        actual = {member.name: archive.extractfile(member).read() for member in archive.getmembers()}
        if actual != contents or archive.getmember(binary).mode != 0o755:
            raise ValueError(f"Archive failed byte and mode verification: {path.name}")


def build_bundle(go, version, temporary, shared, operating_system, architecture):
    environment = {
        **os.environ, "CGO_ENABLED": "0", "GOTOOLCHAIN": "local", "GOPROXY": "off",
        "GOENV": "off", "GOWORK": "off", "GOFLAGS": "", "GOEXPERIMENT": "",
        "GOAMD64": "v1", "GOARM64": "v8.0",
        "GOOS": operating_system, "GOARCH": architecture,
    }
    suffix = ".exe" if operating_system == "windows" else ""
    executable = "hgnc-release-audit" + suffix
    native = temporary / executable
    name = f"hgnc-release-audit-{version}-{operating_system}-{architecture}"
    subprocess.run(
        [go, "build", "-buildvcs=false", "-trimpath", "-ldflags", "-s -w",
         "-o", native, "./cmd/hgnc-release-audit"],
        cwd=ROOT, env=environment, check=True,
    )
    metadata = subprocess.check_output([go, "version", "-m", native], text=True)
    for key, value in (("GOOS", operating_system), ("GOARCH", architecture), ("CGO_ENABLED", "0")):
        if f"\tbuild\t{key}={value}" not in metadata:
            raise ValueError(f"Binary metadata did not confirm {key}={value}")
    contents = {executable: native.read_bytes(), **shared}
    if operating_system == "windows":
        archive = temporary / (name + ".zip")
        package_zip(archive, contents, executable)
    else:
        archive = temporary / (name + ".tar.gz")
        package_tar(archive, contents, executable)
    native.unlink()
    return archive


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--go", default="go", help="Go compiler executable")
    parser.add_argument("--version", required=True, help="vMAJOR.MINOR.PATCH or dev for a CI snapshot")
    parser.add_argument("--output", required=True, type=Path, help="new directory for checked archives")
    args = parser.parse_args()
    if not re.fullmatch(r"dev|v[0-9]+\.[0-9]+\.[0-9]+", args.version):
        parser.error("version must be dev or vMAJOR.MINOR.PATCH")
    if args.version != "dev":
        citation_versions = [line.split(":", 1)[1].strip().strip("\"'")
                             for line in (ROOT / "CITATION.cff").read_text(encoding="utf-8").splitlines()
                             if line.startswith("version:")]
        if citation_versions != [args.version[1:]]:
            parser.error("the top-level version in CITATION.cff must match the release tag")
    output = args.output.resolve()
    if output.exists():
        parser.error("the output directory must be new")
    output.parent.mkdir(parents=True, exist_ok=True)
    go_root = subprocess.check_output([args.go, "env", "GOROOT"], text=True).strip()
    shared = {name: (ROOT / name).read_bytes() for name in ("LICENSE", "README.md")}
    shared["GO-LICENSE"] = (Path(go_root) / "LICENSE").read_bytes()
    with TemporaryDirectory(prefix="counts-release-", dir=output.parent) as folder:
        temporary = Path(folder)
        archives = [build_bundle(args.go, args.version, temporary, shared, system, arch) for system, arch in TARGETS]
        checksums = temporary / "SHA256SUMS.txt"
        checksums.write_text("".join(f"{sha256(path)}  {path.name}\n" for path in sorted(archives)), encoding="ascii")
        output.mkdir()
        for file in (*archives, checksums):
            file.rename(output / file.name)
    print(f"Staged six verified native archives in {output}")


if __name__ == "__main__":
    main()
