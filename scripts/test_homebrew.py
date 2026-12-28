import hashlib
import json
import tempfile
import unittest
from pathlib import Path

from homebrew import render


class FormulaTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.dist = Path(directory.name)
        (self.dist / "metadata.json").write_text(json.dumps({"version": "1.2.3"}))
        self.manifest = self.dist / "cue_checksums.txt"
        self.targets = {
            "darwin_arm64": ("macos", "arm"),
            "darwin_amd64": ("macos", "intel"),
            "linux_arm64": ("linux", "arm"),
            "linux_amd64": ("linux", "intel"),
        }
        with self.manifest.open("w") as manifest:
            for target in self.targets:
                archive = self.dist / f"cue_1.2.3_{target}.tar.gz"
                archive.write_bytes(target.encode())
                digest = hashlib.sha256(archive.read_bytes()).hexdigest()
                print(digest, archive.name, file=manifest)

    def test_each_platform_uses_its_release_archive(self):
        formula = render(self.dist)
        for target, (system, cpu) in self.targets.items():
            with self.subTest(target=target):
                block = formula.split(f"on_{system} do")[1].split("\n  end")[0]
                platform = block.split(f"on_{cpu} do")[1].split("\n    end")[0]
                url = f"https://github.com/lurkshark/cue/releases/download/v1.2.3/cue_1.2.3_{target}.tar.gz"
                self.assertIn(f'url "{url}"', platform)
                self.assertIn(f'sha256 "{hashlib.sha256(target.encode()).hexdigest()}"', platform)

    def test_changed_archive(self):
        (self.dist / "cue_1.2.3_linux_arm64.tar.gz").write_bytes(b"changed")
        with self.assertRaisesRegex(ValueError, "linux_arm64"):
            render(self.dist)

    def test_missing_or_duplicate_checksum(self):
        lines = self.manifest.read_text().splitlines()
        for entries in (lines[1:], lines + lines[:1]):
            self.manifest.write_text("\n".join(entries))
            with self.assertRaisesRegex(ValueError, "darwin_arm64"):
                render(self.dist)


if __name__ == "__main__":
    unittest.main()
