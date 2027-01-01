#!/usr/bin/env python3
"""Verify release artifacts, extract changelog notes, render proxy tables, and sync release metadata."""

from __future__ import annotations

import argparse
import datetime
import hashlib
import json
import re
import sys
from pathlib import Path
from typing import Any

REPO = "rectcircle/gemini-desktop-acp"
SEMVER_RE = re.compile(r"^[0-9]+\.[0-9]+\.[0-9]+(?:[.-][0-9A-Za-z.-]+)?$")
BUILD_NUMBER_RE = re.compile(r"^[0-9]+(?:\.[0-9]+)*$")
SHA256_RE = re.compile(r"^[0-9a-f]{64}$")
PROXY_PREFIX_RE = re.compile(r"^https://[a-zA-Z0-9.-]+/$")
ZH_HEADING_RE = re.compile(r"^###\s+.*[\u4e00-\u9fff]")
EN_HEADING_RE = re.compile(r"^###\s+[A-Za-z]")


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


def verify_artifacts(version: str, assets_dir: Path) -> dict[str, dict[str, Any]]:
    base = f"GeminiACP-{version}-macos-arm64"
    result: dict[str, dict[str, Any]] = {}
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
            "size": artifact.stat().st_size,
            "url": f"https://github.com/{REPO}/releases/download/v{version}/{filename}",
            "sha256_filename": f"{filename}.sha256",
            "sha256_url": f"https://github.com/{REPO}/releases/download/v{version}/{filename}.sha256",
        }
    return result


def extract_changelog_section(changelog_path: Path, version: str) -> str:
    if not changelog_path.is_file():
        raise FileNotFoundError(f"Missing changelog file: {changelog_path}")
    lines = changelog_path.read_text(encoding="utf-8").splitlines()
    prefix = f"## [{version}]"
    found = False
    collected: list[str] = []
    for line in lines:
        if not found:
            if line.startswith(prefix):
                found = True
            continue
        if line.startswith("## ["):
            break
        collected.append(line)
    if not found:
        raise ValueError(f"Version {version} is missing from {changelog_path}")
    section = "\n".join(collected).strip()
    if not section:
        raise ValueError(f"Version {version} section in {changelog_path} is empty")
    return section


def parse_bilingual_changelog_items(section: str) -> dict[str, list[str]]:
    zh_items: list[str] = []
    en_items: list[str] = []
    current_lang: str | None = None
    for raw_line in section.splitlines():
        line = raw_line.strip()
        if not line:
            continue
        if line.startswith("### "):
            if ZH_HEADING_RE.match(line):
                current_lang = "zh"
            elif EN_HEADING_RE.match(line):
                current_lang = "en"
            continue
        if line.startswith("- ") or line.startswith("* "):
            item = line[2:].strip()
            if not item:
                continue
            if current_lang == "zh":
                zh_items.append(item)
            elif current_lang == "en":
                en_items.append(item)
    return {"zh": zh_items, "en": en_items}


def load_proxies(proxies_path: Path) -> list[dict[str, str]]:
    if not proxies_path.is_file():
        raise FileNotFoundError(f"Missing proxies config: {proxies_path}")
    raw = json.loads(proxies_path.read_text(encoding="utf-8"))
    if not isinstance(raw, list) or not raw:
        raise ValueError(f"Proxies config must be a non-empty list: {proxies_path}")
    validated: list[dict[str, str]] = []
    for entry in raw:
        if not isinstance(entry, dict):
            raise ValueError(f"Invalid proxy entry in {proxies_path}: {entry!r}")
        name = str(entry.get("name", "")).strip()
        prefix = str(entry.get("prefix", "")).strip()
        if not name:
            raise ValueError(f"Proxy entry missing name in {proxies_path}")
        if not PROXY_PREFIX_RE.fullmatch(prefix):
            raise ValueError(f"Invalid proxy prefix for {name}: {prefix}")
        validated.append({"name": name, "prefix": prefix})
    return validated


def render_release_notes(
    version: str,
    verified: dict[str, dict[str, Any]],
    changelog_section: str,
    proxies: list[dict[str, str]],
) -> str:
    warning = (
        "社区加速由第三方提供，可用性可能变化；请核对下方 SHA-256。 / "
        "Community proxies are third-party services; availability varies. Verify SHA-256 below."
    )
    headers = ["文件 / File", "GitHub"] + [p["name"] for p in proxies]
    table_lines = [
        "| " + " | ".join(headers) + " |",
        "| " + " | ".join(["---"] * len(headers)) + " |",
    ]

    rows_spec: list[tuple[str, str]] = [
        (verified["dmg"]["filename"], verified["dmg"]["url"]),
        (verified["dmg"]["sha256_filename"], verified["dmg"]["sha256_url"]),
        (verified["tar.gz"]["filename"], verified["tar.gz"]["url"]),
        (verified["tar.gz"]["sha256_filename"], verified["tar.gz"]["sha256_url"]),
    ]
    for filename, direct_url in rows_spec:
        cells = [filename, f"[GitHub]({direct_url})"]
        for proxy in proxies:
            cells.append(f"[{proxy['name']}]({proxy['prefix']}{direct_url})")
        table_lines.append("| " + " | ".join(cells) + " |")

    hashes = "\n".join(
        [
            f"{verified['dmg']['sha256']}  {verified['dmg']['filename']}",
            f"{verified['tar.gz']['sha256']}  {verified['tar.gz']['filename']}",
        ]
    )

    return (
        f"{changelog_section.strip()}\n\n"
        f"### 下载 / Downloads\n\n"
        f"{warning}\n\n"
        f"{'\n'.join(table_lines)}\n\n"
        f"```text\n{hashes}\n```\n"
    )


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
    downloads_path: Path, version: str, verified: dict[str, dict[str, Any]]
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


def _is_placeholder_release(existing: dict[str, Any]) -> bool:
    assets = existing.get("assets")
    if not isinstance(assets, dict):
        return False
    dmg = assets.get("macosArm64Dmg") or {}
    tar = assets.get("macosArm64Tar") or {}
    return not str(dmg.get("sha256", "")).strip() and not str(tar.get("sha256", "")).strip()


def validate_build_number(build: str) -> str:
    cleaned = build.strip()
    if not cleaned:
        return ""
    if cleaned == "0" or not BUILD_NUMBER_RE.fullmatch(cleaned):
        raise ValueError(f"Invalid build number: {build!r}")
    return cleaned


def _release_core_fingerprint(payload: dict[str, Any]) -> dict[str, Any]:
    return {
        "version": payload.get("version"),
        "build": payload.get("build"),
        "prerelease": payload.get("prerelease"),
        "releaseUrl": payload.get("releaseUrl"),
        "assets": payload.get("assets"),
    }


def sync_meta_files(
    meta_dir: Path,
    version: str,
    verified: dict[str, dict[str, Any]],
    changelog_items: dict[str, list[str]],
    published_at: str,
    build: str = "",
) -> None:
    build = validate_build_number(build)
    prerelease = "-" in version
    releases_dir = meta_dir / "releases"
    releases_dir.mkdir(parents=True, exist_ok=True)
    release_meta_path = f"/_meta/releases/{version}.json"
    release_file = releases_dir / f"{version}.json"

    release_payload: dict[str, Any] = {
        "schemaVersion": 1,
        "version": version,
        "prerelease": prerelease,
        "publishedAt": published_at,
        "releaseUrl": f"https://github.com/{REPO}/releases/tag/v{version}",
        "changelog": {
            "zh": changelog_items.get("zh", []),
            "en": changelog_items.get("en", []),
        },
        "assets": {
            "macosArm64Dmg": {
                "filename": verified["dmg"]["filename"],
                "url": verified["dmg"]["url"],
                "sha256": verified["dmg"]["sha256"],
                "size": verified["dmg"]["size"],
            },
            "macosArm64Tar": {
                "filename": verified["tar.gz"]["filename"],
                "url": verified["tar.gz"]["url"],
                "sha256": verified["tar.gz"]["sha256"],
                "size": verified["tar.gz"]["size"],
            },
        },
    }
    if build:
        release_payload["build"] = build

    if release_file.is_file():
        existing = json.loads(release_file.read_text(encoding="utf-8"))
        if not _is_placeholder_release(existing):
            if _release_core_fingerprint(existing) != _release_core_fingerprint(release_payload):
                raise RuntimeError(
                    f"Refusing to overwrite immutable release metadata {release_file} with mismatched content"
                )
            # Identical immutable release already recorded; keep original publishedAt.
            release_payload["publishedAt"] = existing.get("publishedAt", published_at)

    release_file.write_text(
        json.dumps(release_payload, indent=2, ensure_ascii=False) + "\n",
        encoding="utf-8",
    )

    # Update latest.json pointer only for stable releases.
    if not prerelease:
        latest_payload: dict[str, Any] = {
            "schemaVersion": 1,
            "version": version,
            "publishedAt": release_payload["publishedAt"],
            "releaseMetaPath": release_meta_path,
        }
        if build:
            latest_payload["build"] = build
        (meta_dir / "latest.json").write_text(
            json.dumps(latest_payload, indent=2, ensure_ascii=False) + "\n",
            encoding="utf-8",
        )

    # Upsert into index.json (ordered newest first, deduplicated by version).
    index_file = meta_dir / "index.json"
    existing_entries: list[dict[str, Any]] = []
    if index_file.is_file():
        idx_raw = json.loads(index_file.read_text(encoding="utf-8"))
        if isinstance(idx_raw, dict) and isinstance(idx_raw.get("releases"), list):
            existing_entries = [
                e for e in idx_raw["releases"] if isinstance(e, dict) and e.get("version") != version
            ]

    new_entry: dict[str, Any] = {
        "version": version,
        "prerelease": prerelease,
        "publishedAt": release_payload["publishedAt"],
        "releaseMetaPath": release_meta_path,
    }
    if build:
        new_entry["build"] = build
    index_payload = {
        "schemaVersion": 1,
        "updatedAt": published_at,
        "releases": [new_entry] + existing_entries,
    }
    index_file.write_text(
        json.dumps(index_payload, indent=2, ensure_ascii=False) + "\n",
        encoding="utf-8",
    )


def utc_now_iso() -> str:
    return (
        datetime.datetime.now(datetime.timezone.utc)
        .replace(microsecond=0)
        .isoformat()
        .replace("+00:00", "Z")
    )


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="cmd", required=True)

    p_verify = sub.add_parser("verify", help="Verify downloaded artifacts against .sha256 files")
    p_verify.add_argument("tag", help="Release tag or version (e.g. v0.1.0)")
    p_verify.add_argument("--assets", required=True, type=Path, help="Directory with artifacts")

    p_changelog = sub.add_parser(
        "extract-changelog", help="Extract and validate a version section from CHANGELOG.md"
    )
    p_changelog.add_argument("tag", help="Release tag or version (e.g. v0.1.0)")
    p_changelog.add_argument("--changelog", default=Path("CHANGELOG.md"), type=Path)

    p_notes = sub.add_parser(
        "render-notes", help="Render GitHub Release notes with changelog and proxy download table"
    )
    p_notes.add_argument("tag", help="Release tag or version (e.g. v0.1.0)")
    p_notes.add_argument("--assets", required=True, type=Path, help="Directory with artifacts")
    p_notes.add_argument("--changelog", default=Path("CHANGELOG.md"), type=Path)
    p_notes.add_argument("--proxies", default=Path("website/_meta/proxies.json"), type=Path)
    p_notes.add_argument("--output", type=Path, help="Optional file path to write rendered notes")

    p_sync = sub.add_parser(
        "sync", help="Verify artifacts and sync Cask, downloads.json, and website/_meta/*"
    )
    p_sync.add_argument("tag", help="Release tag or version (e.g. v0.1.0)")
    p_sync.add_argument("--assets", required=True, type=Path, help="Directory with artifacts")
    p_sync.add_argument("--cask", default=Path("Casks/gemini-acp.rb"), type=Path)
    p_sync.add_argument("--downloads", default=Path("website/downloads.json"), type=Path)
    p_sync.add_argument("--meta-dir", default=Path("website/_meta"), type=Path)
    p_sync.add_argument("--changelog", default=Path("CHANGELOG.md"), type=Path)
    p_sync.add_argument("--published-at", default="", help="Optional ISO-8601 UTC timestamp")
    p_sync.add_argument(
        "--build",
        default="",
        help="Optional monotonic build number (e.g. git rev-list --count HEAD)",
    )

    args = parser.parse_args(argv)
    version = args.tag.lstrip("v")
    if not SEMVER_RE.match(version):
        print(f"Invalid version: {args.tag}", file=sys.stderr)
        return 1

    if args.cmd == "extract-changelog":
        section = extract_changelog_section(args.changelog, version)
        print(section)
        return 0

    verified = verify_artifacts(version, args.assets)

    if args.cmd == "verify":
        print(f"Verified v{version} artifacts in {args.assets}:")
        for ext, info in verified.items():
            print(f"  {info['filename']}  {info['sha256']}")
        return 0

    if args.cmd == "render-notes":
        section = extract_changelog_section(args.changelog, version)
        proxies = load_proxies(args.proxies)
        notes = render_release_notes(version, verified, section, proxies)
        if args.output:
            args.output.parent.mkdir(parents=True, exist_ok=True)
            args.output.write_text(notes, encoding="utf-8")
        else:
            sys.stdout.write(notes)
        return 0

    if args.cmd == "sync":
        section = extract_changelog_section(args.changelog, version)
        changelog_items = parse_bilingual_changelog_items(section)
        published_at = args.published_at.strip() or utc_now_iso()
        build = validate_build_number(args.build)
        update_cask(args.cask, version, verified["tar.gz"]["sha256"])
        update_downloads_json(args.downloads, version, verified)
        sync_meta_files(args.meta_dir, version, verified, changelog_items, published_at, build=build)
        print(
            f"Synced Cask ({args.cask}), downloads ({args.downloads}), and meta ({args.meta_dir}) for v{version}"
        )
        return 0

    return 1


if __name__ == "__main__":
    raise SystemExit(main())
