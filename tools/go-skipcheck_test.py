import json
import os
import pathlib
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
SCRIPT = os.path.join(HERE, "go-skipcheck.py")
PKG = "github.com/hieunyit/webkit/go/internal/x"


def ev(action, test=None, output=None, pkg=PKG):
    d = {"Action": action, "Package": pkg}
    if test:
        d["Test"] = test
    if output is not None:
        d["Output"] = output
    return json.dumps(d)


def skip_missing_env(test="TestNeedsDB"):
    return [ev("run", test), ev("output", test, "    x_test.go:9: WEBKIT_TEST_DB not set\n"), ev("skip", test)]


def run(lines, *args, allowlist=None):
    with tempfile.TemporaryDirectory() as d:
        f = os.path.join(d, "test.json")
        with open(f, "w") as fh:
            fh.write("\n".join(lines) + "\n")
        cmd = [sys.executable, SCRIPT, f, *args]
        if allowlist is not None:
            al = os.path.join(d, "allow.txt")
            with open(al, "w") as fh:
                fh.write(allowlist)
            cmd += ["--allowlist", al]
        return subprocess.run(cmd, capture_output=True, text=True, env={**os.environ, "GITHUB_STEP_SUMMARY": ""})


class SkipCheck(unittest.TestCase):
    def test_missing_env_skip_fails(self):
        r = run(skip_missing_env() + [ev("run", "TestOk"), ev("pass", "TestOk")])
        self.assertEqual(r.returncode, 1, r.stdout)
        self.assertIn("skip for missing env 1", r.stdout)
        self.assertIn("TestNeedsDB", r.stdout)

    def test_report_only_never_fails(self):
        r = run(skip_missing_env(), "--report-only")
        self.assertEqual(r.returncode, 0)
        self.assertIn("skip for missing env 1", r.stdout)

    def test_allowlisted_skip_passes(self):
        r = run(skip_missing_env(), allowlist="go/internal/x.TestNeedsDB  # needs docker\n")
        self.assertEqual(r.returncode, 0, r.stdout)
        self.assertIn("allowlisted 1", r.stdout)

    def test_parent_allowlist_covers_subtest(self):
        r = run(skip_missing_env("TestNeedsDB/sub"), allowlist=f"{PKG}.TestNeedsDB  # reason\n")
        self.assertEqual(r.returncode, 0, r.stdout)

    def test_other_skip_reason_is_not_infra(self):
        lines = [ev("run", "TestWin"), ev("output", "TestWin", "    x_test.go:3: requires Windows\n"), ev("skip", "TestWin")]
        r = run(lines)
        self.assertEqual(r.returncode, 0)
        self.assertIn("skip 1", r.stdout)
        self.assertIn("skip for missing env 0", r.stdout)

    def test_allowlist_entry_needs_reason(self):
        r = run(skip_missing_env(), allowlist="go/internal/x.TestNeedsDB\n")
        self.assertNotEqual(r.returncode, 0)

    def test_no_test_results_is_not_a_pass(self):
        for lines in ([], ["# build failed"], [ev("start")]):
            self.assertEqual(run(lines).returncode, 2, lines)

    def test_repo_allowlist_loads_and_every_entry_names_a_test(self):
        root = os.path.dirname(HERE)
        with open(os.path.join(HERE, "go-skip-allowlist.txt"), encoding="utf-8") as f:
            entries = [ln.partition("#")[0].strip() for ln in f if ln.strip() and not ln.startswith("#")]
        for entry in entries:
            pkg, test = entry.rsplit(".", 1)
            files = [n for n in os.listdir(os.path.join(root, pkg)) if n.endswith("_test.go")]
            src = "".join(pathlib.Path(root, pkg, n).read_text(encoding="utf-8") for n in files)
            self.assertIn(f"func {test}(", src, f"stale allowlist entry: {entry}")
        r = run([ev("run", "TestOk"), ev("pass", "TestOk")], "--allowlist", os.path.join(HERE, "go-skip-allowlist.txt"))
        self.assertEqual(r.returncode, 0, r.stderr)

    def test_noise_and_missing_file(self):
        r = run(["# pkg build output", "FAIL something", "{not json"] + [ev("run", "TestOk"), ev("pass", "TestOk")])
        self.assertEqual(r.returncode, 0)
        self.assertIn("pass 1", r.stdout)
        self.assertEqual(subprocess.run([sys.executable, SCRIPT, "/nonexistent.json"], capture_output=True).returncode, 2)


if __name__ == "__main__":
    unittest.main()
