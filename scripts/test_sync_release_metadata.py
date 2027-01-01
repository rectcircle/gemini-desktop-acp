#!/usr/bin/env python3
"""Unit tests for scripts/sync-release-metadata.py."""

from __future__ import annotations

import hashlib
import importlib.util
import json
import os
import subprocess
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

    def test_sync_passthrough_build_field_and_validation(self):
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
                "--build", "42",
            ])
            self.assertEqual(rc, 0)

            latest = json.loads((meta_dir / "latest.json").read_text(encoding="utf-8"))
            self.assertEqual(latest["version"], "0.2.0")
            self.assertEqual(latest["build"], "42")

            rel = json.loads((meta_dir / "releases" / "0.2.0.json").read_text(encoding="utf-8"))
            self.assertEqual(rel["version"], "0.2.0")
            self.assertEqual(rel["build"], "42")

            idx = json.loads((meta_dir / "index.json").read_text(encoding="utf-8"))
            self.assertEqual(idx["releases"][0]["build"], "42")

            # Re-syncing identical immutable release with the same build is idempotent
            rc_same = MOD.main([
                "sync", "v0.2.0",
                "--assets", str(assets),
                "--cask", str(cask),
                "--downloads", str(downloads),
                "--meta-dir", str(meta_dir),
                "--changelog", str(cl),
                "--build", "42",
            ])
            self.assertEqual(rc_same, 0)

            # Mutating build on an already-published immutable version must fail
            with self.assertRaises(RuntimeError):
                MOD.main([
                    "sync", "v0.2.0",
                    "--assets", str(assets),
                    "--cask", str(cask),
                    "--downloads", str(downloads),
                    "--meta-dir", str(meta_dir),
                    "--changelog", str(cl),
                    "--build", "99",
                ])

            # Invalid build numbers must be rejected
            for bad in ("0", "abc", "-1", "12a"):
                with self.assertRaises(ValueError):
                    MOD.validate_build_number(bad)

    def test_resolve_version_build_number_rev_list_and_env_overrides(self):
        script = Path(__file__).resolve().parent / "resolve-version.sh"

        def run_resolver(cwd: Path, extra_env: dict[str, str] | None = None, flag: str = "--cf-bundle-version"):
            env = {k: v for k, v in os.environ.items() if k not in ("BUILD_NUMBER", "CF_BUNDLE_VERSION", "VERSION", "REPO_DIR")}
            if extra_env:
                env.update(extra_env)
            return subprocess.run(
                ["bash", str(script), flag],
                cwd=str(cwd),
                env=env,
                text=True,
                capture_output=True,
            )

        with tempfile.TemporaryDirectory() as td:
            repo = Path(td) / "repo"
            repo.mkdir()
            git_env = {
                **os.environ,
                "GIT_AUTHOR_NAME": "Test",
                "GIT_AUTHOR_EMAIL": "test@example.com",
                "GIT_COMMITTER_NAME": "Test",
                "GIT_COMMITTER_EMAIL": "test@example.com",
            }
            subprocess.run(["git", "init", "-q"], cwd=str(repo), check=True, env=git_env)
            (repo / "a.txt").write_text("1\n", encoding="utf-8")
            subprocess.run(["git", "add", "a.txt"], cwd=str(repo), check=True, env=git_env)
            subprocess.run(["git", "commit", "-q", "-m", "c1"], cwd=str(repo), check=True, env=git_env)

            res1 = run_resolver(repo)
            self.assertEqual(res1.returncode, 0, res1.stderr)
            self.assertEqual(res1.stdout.strip(), "1")

            (repo / "b.txt").write_text("2\n", encoding="utf-8")
            subprocess.run(["git", "add", "b.txt"], cwd=str(repo), check=True, env=git_env)
            subprocess.run(["git", "commit", "-q", "-m", "c2"], cwd=str(repo), check=True, env=git_env)

            res2 = run_resolver(repo)
            self.assertEqual(res2.returncode, 0, res2.stderr)
            self.assertEqual(res2.stdout.strip(), "2")

            # BUILD_NUMBER=0 falls back to git rev-list --count HEAD
            res_zero = run_resolver(repo, {"BUILD_NUMBER": "0"})
            self.assertEqual(res_zero.returncode, 0, res_zero.stderr)
            self.assertEqual(res_zero.stdout.strip(), "2")

            # Explicit BUILD_NUMBER overrides rev-list count
            res_bn = run_resolver(repo, {"BUILD_NUMBER": "777"})
            self.assertEqual(res_bn.returncode, 0, res_bn.stderr)
            self.assertEqual(res_bn.stdout.strip(), "777")

            # Explicit CF_BUNDLE_VERSION takes precedence over BUILD_NUMBER
            res_cf = run_resolver(repo, {"BUILD_NUMBER": "777", "CF_BUNDLE_VERSION": "888"})
            self.assertEqual(res_cf.returncode, 0, res_cf.stderr)
            self.assertEqual(res_cf.stdout.strip(), "888")

            # Invalid BUILD_NUMBER fails fast
            res_bad = run_resolver(repo, {"BUILD_NUMBER": "not-a-number"})
            self.assertNotEqual(res_bad.returncode, 0)

            # Non-git directory falls back safely to "1"
            non_git = Path(td) / "non_git"
            non_git.mkdir()
            res_ng = run_resolver(non_git)
            self.assertEqual(res_ng.returncode, 0, res_ng.stderr)
            self.assertEqual(res_ng.stdout.strip(), "1")

    def test_cask_depends_on_macos_syntax(self):
        cask_path = Path(__file__).resolve().parent.parent / "Casks" / "gemini-acp.rb"
        content = cask_path.read_text(encoding="utf-8")
        self.assertIn("depends_on macos: :sequoia", content)
        self.assertNotIn('depends_on macos: ">= :sequoia"', content)


if __name__ == "__main__":
    unittest.main()
