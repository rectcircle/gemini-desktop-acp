#!/usr/bin/env python3
"""Verify release artifacts and sync Casks/gemini-acp.rb and website/downloads.json."""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import sys
from pathlib import Path

REPO = "rectcircle/gemini-desktop-acp"
SEMVER_RE = re.compile(r"^[0-9]+\.[0-9]+\.[0-9]+(?:[.-][0-9A-Za-z.-]+)?$")
SHA256_RE = re.compile(r"^[0-9a-f]{64}$")


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def read_expected_sha256(sha_file: Path) -> str:
    text = sha_file.read_text(encoding="utf-8").strip()
    if not text:
        raise ValueError(f"Empty checksum file: {sha_file}")
    digest = text.split()[0].lower()
    if not SHA256_RE.match(digest):
        raise ValueError(f"Invalid SHA-256 digest in {sha_file}: {digest}")
    return digest


def verify_artifacts(version: str, assets_dir: Path) -> dict[str, dict[str, str]]:
    base = f"GeminiACP-{version}-macos-arm64"
    result: dict[str, dict[str, str]] = {}
    for ext in ("tar.gz", "dmg"):
        filename = f"{base}.{ext}"
        artifact = assets_dir / filename
        sha_path = assets_dir / f"{filename}.sha256"
        if not artifact.is_file():
            raise FileNotFoundError(f"Missing release artifact: {artifact}")
        if not sha_path.is_file():
            raise FileNotFoundError(f"Missing checksum file: {sha_path}")
        actual = sha256_file(artifact)
        expected = read_expected_sha256(sha_path)
        if actual != expected:
            raise ValueError(
                f"SHA-256 mismatch for {filename}: expected {expected}, got {actual}"
            )
        result[ext] = {
            "filename": filename,
            "sha256": actual,
            "url": f"https://github.com/{REPO}/releases/download/v{version}/{filename}",
        }
    return result


def update_cask(cask_path: Path, version: str, tar_sha256: str) -> None:
    content = cask_path.read_text(encoding="utf-8")
    content, n_ver = re.subn(
        r'^(\s*version\s+)"[^"]+"',
        rf'\1"{version}"',
        content,
        count=1,
        flags=re.MULTILINE,
    )
    content, n_sha = re.subn(
        r'^(\s*sha256\s+)(?:"[^"]+"|:no_check)',
        rf'\1"{tar_sha256}"',
        content,
        count=1,
        flags=re.MULTILINE,
    )
    if n_ver != 1 or n_sha != 1:
        raise RuntimeError(
            f"Failed to update {cask_path} (version matches={n_ver}, sha256 matches={n_sha})"
        )
    cask_path.write_text(content, encoding="utf-8")


def update_downloads_json(
    downloads_path: Path, version: str, verified: dict[str, dict[str, str]]
) -> None:
    payload = {
        "version": version,
        "releaseUrl": f"https://github.com/{REPO}/releases/tag/v{version}",
        "allReleasesUrl": f"https://github.com/{REPO}/releases",
        "artifacts": {
            "macosArm64Dmg": verified["dmg"]["filename"],
            "macosArm64DmgUrl": verified["dmg"]["url"],
            "macosArm64DmgSha256": verified["dmg"]["sha256"],
            "macosArm64Tar": verified["tar.gz"]["filename"],
            "macosArm64TarUrl": verified["tar.gz"]["url"],
            "macosArm64TarSha256": verified["tar.gz"]["sha256"],
        },
    }
    downloads_path.write_text(
        json.dumps(payload, indent=2, ensure_ascii=False) + "\n", encoding="utf-8"
    )


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="cmd", required=True)

    p_verify = sub.add_parser("verify", help="Verify downloaded artifacts against .sha256 files")
    p_verify.add_argument("tag", help="Release tag or version (e.g. v0.1.0)")
    p_verify.add_argument("--assets", required=True, type=Path, help="Directory with artifacts")

    p_sync = sub.add_parser("sync", help="Verify artifacts and update Cask + website/downloads.json")
    p_sync.add_argument("tag", help="Release tag or version (e.g. v0.1.0)")
    p_sync.add_argument("--assets", required=True, type=Path, help="Directory with artifacts")
    p_sync.add_argument("--cask", default=Path("Casks/gemini-acp.rb"), type=Path)
    p_sync.add_argument("--downloads", default=Path("website/downloads.json"), type=Path)

    args = parser.parse_args(argv)
    version = args.tag.lstrip("v")
    if not SEMVER_RE.match(version):
        print(f"Invalid version: {args.tag}", file=sys.stderr)
        return 1

    verified = verify_artifacts(version, args.assets)
    if args.cmd == "sync":
        update_cask(args.cask, version, verified["tar.gz"]["sha256"])
        update_downloads_json(args.downloads, version, verified)
        print(f"Synced Cask ({args.cask}) and downloads metadata ({args.downloads}) for v{version}")
    else:
        print(f"Verified v{version} artifacts in {args.assets}:")
        for ext, info in verified.items():
            print(f"  {info['filename']}  {info['sha256']}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
