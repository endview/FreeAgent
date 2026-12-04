"""First local acceptance batch. No arguments only lists cases; --run is explicit."""
import argparse
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile


ROOT = Path(__file__).resolve().parents[1]
CASES = {
    "coord": ["TestPublishedDocumentsAndRoomBoundaries", "TestSchedulerPermanentAssignmentAndWriteApproval",
              "TestDev1DocumentVersionAudience", "TestDev1SchedulerReadyJobBehindUnavailableTargets"],
    "harness": ["TestCoordinationExactRemoteWriteAndRoomReply", "TestDev1RemoteFileVersionAndReplay"],
    "mailbox": ["TestMailboxHTTPSRequiresTrustedCertificate"],
    "chatui": ["TestSettingsContractCoverage"],
}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--run", action="store_true")
    parser.add_argument("--go", default="go")
    parser.add_argument("--runtime", help="local PostgreSQL runtime (required with --run)")
    args = parser.parse_args()
    expected = {f"{pkg}:{name}": "NOT_RUN" for pkg, names in CASES.items() for name in names}
    if not args.run:
        print(json.dumps(expected, indent=2))
        return 0
    go = shutil.which(args.go)
    if not go or not args.runtime:
        parser.error("--run needs the pinned Go toolchain and --runtime")
    runtime = Path(args.runtime).resolve()
    if not (runtime / "bin" / ("pg_ctl.exe" if os.name == "nt" else "pg_ctl")).is_file():
        parser.error("pg_ctl missing from the selected local runtime")
    out = ROOT / "output" / "coordination-acceptance"
    out.mkdir(parents=True, exist_ok=True)
    evidence = Path(tempfile.mkdtemp(prefix="batch1-", dir=out))
    pattern = "^(" + "|".join(re.escape(n) for names in CASES.values() for n in names) + ")$"
    packages = ["./internal/" + p for p in CASES]
    subcases = {}
    revision = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()
    with tempfile.TemporaryDirectory(prefix="freeagent-qa-") as scratch:
        env = {k: v for k, v in os.environ.items()
               if not k.upper().startswith(("FREEAGENT_", "PG"))}
        env.update(APPDATA=scratch, XDG_CONFIG_HOME=scratch,
                   FREEAGENT_DATA_DIR=str(Path(scratch) / "default-data"),
                   FREEAGENT_KEYS_FILE=str(Path(scratch) / "fixture-keys.json"),
                   GOTOOLCHAIN="local", GOPROXY="off", GOSUMDB="off", GOWORK="off", GOFLAGS="")
        cmd = [sys.executable, str(ROOT / "scripts/test-postgres.py"), "--runtime", str(runtime),
               "--temp-root", scratch, "--", go, "test", *packages, "-run", pattern,
               "-json", "-count=1", "-timeout=180s"]
        print(f"Starting isolated source tests; evidence: {evidence}", flush=True)
        # Do not copy raw server setup, tool output, documents or credentials into evidence.
        with subprocess.Popen(cmd, cwd=ROOT, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                              text=True, encoding="utf-8", errors="replace") as proc:
            for line in proc.stdout:
                try:
                    event = json.loads(line)
                except ValueError:
                    continue
                if not isinstance(event, dict) or event.get("Action") not in {"pass", "fail", "skip"}:
                    continue
                pkg = event.get("Package", "").rsplit("/", 1)[-1]
                name = event.get("Test", "")
                if name and f"{pkg}:{name.split('/')[0]}" in expected:
                    dest = subcases if "/" in name else expected
                    dest[f"{pkg}:{name}"] = event["Action"].upper()
                    print(f"{event['Action'].upper():4} {pkg}:{name}", flush=True)
            code = proc.wait()
    required_subcases = {f"harness:TestDev1RemoteFileVersionAndReplay/{s}"
                         for s in ("edit", "delete", "stale-edit", "stale-delete")}
    required_subcases.update(f"coord:TestDev1DocumentVersionAudience/{s}" for s in ("B-v1","B-v2","C-v1","C-v2"))
    passed = (code == 0 and set(expected.values()) == {"PASS"} and required_subcases <= subcases.keys()
              and all(v == "PASS" for v in subcases.values()))
    report = {"candidate": (ROOT / "VERSION").read_text(encoding="utf-8").strip(), "source_head": revision, "scope": "local source tests only",
              "batch": "PASS" if passed else "INCOMPLETE" if code == 0 else "FAIL",
              "process_exit": code, "top_level": expected, "subcases": subcases}
    (evidence / "results.json").write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")
    print(report["batch"], evidence / "results.json")
    return 0 if passed else 1


if __name__ == "__main__":
    raise SystemExit(main())
