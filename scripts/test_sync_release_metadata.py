#!/usr/bin/env python3
"""Unit tests for scripts/sync-release-metadata.py."""

from __future__ import annotations

import hashlib
import importlib.util
import json
import tempfile
import unittest
from pathlib import Path


def _load_module():
    script_path = Path(__file__).resolve().parent / "sync-release-metadata.py"
    spec = importlib.util.spec_from_file_location("sync_release_metadata", script_path)
    assert spec and spec.loader
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


MOD = _load_module()


def _create_fake_assets(assets_dir: Path, version: str, dmg_bytes: bytes = b"dmg-data", tar_bytes: bytes = b"tar-data"):
    base = f"GeminiACP-{version}-macos-arm64"
    for ext, content in (("dmg", dmg_bytes), ("tar.gz", tar_bytes)):
        f = assets_dir / f"{base}.{ext}"
        f.write_bytes(content)
        digest = hashlib.sha256(content).hexdigest()
        (assets_dir / f"{base}.{ext}.sha256").write_text(f"{digest}  {f.name}\n", encoding="utf-8")


SAMPLE_CHANGELOG = """# Changelog / 更新日志

## [Unreleased]

### 新增

- 未发布条目

## [0.2.0] - 2026-12-30

### 新增

- 新增后台更新检查。
- 新增代理下载表格。

### Added

- Add background update checks.
- Add proxy download table.

## [0.1.0] - 2026-12-20

### 新增

- 初始发布。

### Added

- Initial release.
"""

SAMPLE_CASK = """cask "gemini-acp" do
  version "0.1.0"
  sha256 :no_check

  url "https://github.com/rectcircle/gemini-desktop-acp/releases/download/v#{version}/GeminiACP-#{version}-macos-arm64.tar.gz"
end
"""


class SyncReleaseMetadataTest(unittest.TestCase):
    def test_extract_changelog_and_parse_bilingual(self):
        with tempfile.TemporaryDirectory() as td:
            cl = Path(td) / "CHANGELOG.md"
            cl.write_text(SAMPLE_CHANGELOG, encoding="utf-8")
            section = MOD.extract_changelog_section(cl, "0.2.0")
            self.assertIn("新增后台更新检查。", section)
            self.assertNotIn("初始发布", section)
            parsed = MOD.parse_bilingual_changelog_items(section)
            self.assertEqual(parsed["zh"], ["新增后台更新检查。", "新增代理下载表格。"])
            self.assertEqual(parsed["en"], ["Add background update checks.", "Add proxy download table."])

            with self.assertRaises(ValueError):
                MOD.extract_changelog_section(cl, "9.9.9")

    def test_proxy_prefix_validation(self):
        with tempfile.TemporaryDirectory() as td:
            p = Path(td) / "proxies.json"
            p.write_text(json.dumps([{"name": "Bad", "prefix": "http://insecure.example/"}]), encoding="utf-8")
            with self.assertRaises(ValueError):
                MOD.load_proxies(p)

            p.write_text(json.dumps([{"name": "BadPath", "prefix": "https://ghfast.top/evil/"}]), encoding="utf-8")
            with self.assertRaises(ValueError):
                MOD.load_proxies(p)

    def test_render_release_notes_table(self):
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            assets = root / "assets"
            assets.mkdir()
            _create_fake_assets(assets, "0.2.0")
            cl = root / "CHANGELOG.md"
            cl.write_text(SAMPLE_CHANGELOG, encoding="utf-8")
            proxies_path = root / "proxies.json"
            proxies_path.write_text(
                json.dumps([
                    {"name": "GHFast", "prefix": "https://ghfast.top/"},
                    {"name": "GH-Proxy", "prefix": "https://gh-proxy.org/"},
                ]),
                encoding="utf-8",
            )
            verified = MOD.verify_artifacts("0.2.0", assets)
            section = MOD.extract_changelog_section(cl, "0.2.0")
            proxies = MOD.load_proxies(proxies_path)
            notes = MOD.render_release_notes("0.2.0", verified, section, proxies)

            self.assertIn("### 下载 / Downloads", notes)
            self.assertIn("| 文件 / File | GitHub | GHFast | GH-Proxy |", notes)
            self.assertIn("https://ghfast.top/https://github.com/rectcircle/gemini-desktop-acp/releases/download/v0.2.0/GeminiACP-0.2.0-macos-arm64.dmg", notes)
            self.assertIn(f"{verified['dmg']['sha256']}  GeminiACP-0.2.0-macos-arm64.dmg", notes)

    def test_sync_multifile_meta_and_immutability(self):
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            assets = root / "assets"
            assets.mkdir()
            _create_fake_assets(assets, "0.2.0")
            cl = root / "CHANGELOG.md"
            cl.write_text(SAMPLE_CHANGELOG, encoding="utf-8")
            cask = root / "gemini-acp.rb"
            cask.write_text(SAMPLE_CASK, encoding="utf-8")
            downloads = root / "downloads.json"
            meta_dir = root / "_meta"

            rc = MOD.main([
                "sync", "v0.2.0",
                "--assets", str(assets),
                "--cask", str(cask),
                "--downloads", str(downloads),
                "--meta-dir", str(meta_dir),
                "--changelog", str(cl),
                "--published-at", "2026-12-30T10:00:00Z",
            ])
            self.assertEqual(rc, 0)

            latest = json.loads((meta_dir / "latest.json").read_text(encoding="utf-8"))
            self.assertEqual(latest["version"], "0.2.0")
            self.assertEqual(latest["releaseMetaPath"], "/_meta/releases/0.2.0.json")

            rel = json.loads((meta_dir / "releases" / "0.2.0.json").read_text(encoding="utf-8"))
            self.assertEqual(rel["version"], "0.2.0")
            self.assertEqual(rel["assets"]["macosArm64Dmg"]["size"], len(b"dmg-data"))
            self.assertEqual(len(rel["changelog"]["zh"]), 2)

            idx = json.loads((meta_dir / "index.json").read_text(encoding="utf-8"))
            self.assertEqual(len(idx["releases"]), 1)
            self.assertEqual(idx["releases"][0]["version"], "0.2.0")

            # Prerelease should NOT overwrite stable latest.json
            _create_fake_assets(assets, "0.3.0-rc.1", b"rc-dmg", b"rc-tar")
            cl.write_text(SAMPLE_CHANGELOG + "\n## [0.3.0-rc.1] - 2026-12-31\n\n### 新增\n\n- 预发布。\n", encoding="utf-8")
            rc = MOD.main([
                "sync", "v0.3.0-rc.1",
                "--assets", str(assets),
                "--cask", str(cask),
                "--downloads", str(downloads),
                "--meta-dir", str(meta_dir),
                "--changelog", str(cl),
                "--published-at", "2026-12-31T10:00:00Z",
            ])
            self.assertEqual(rc, 0)
            latest_after_rc = json.loads((meta_dir / "latest.json").read_text(encoding="utf-8"))
            self.assertEqual(latest_after_rc["version"], "0.2.0")
            idx_after_rc = json.loads((meta_dir / "index.json").read_text(encoding="utf-8"))
            self.assertEqual([r["version"] for r in idx_after_rc["releases"]], ["0.3.0-rc.1", "0.2.0"])

            # Mutating an already-published immutable version must fail
            _create_fake_assets(assets, "0.2.0", b"tampered-dmg", b"tar-data")
            with self.assertRaises(RuntimeError):
                MOD.main([
                    "sync", "v0.2.0",
                    "--assets", str(assets),
                    "--cask", str(cask),
                    "--downloads", str(downloads),
                    "--meta-dir", str(meta_dir),
                    "--changelog", str(cl),
                ])


if __name__ == "__main__":
    unittest.main()
