"""Offline checks and evidence collection for the isolated FreeAgent baseline."""
import argparse
import csv
import hashlib
import json
import math
import os
import platform
import shutil
import subprocess
import time
from datetime import datetime, timezone
from pathlib import Path

PLAN = Path(__file__).with_name("plan.json")


def digest(path):
    with path.open("rb") as source:
        return hashlib.file_digest(source, "sha256").hexdigest()


def preflight(plan, packages):
    issues = []
    for label in ("baseline", "candidate"):
        item = plan.get(label)
        if not item or not item.get("file") or Path(item["file"]).name != item["file"]:
            issues.append(label + " not pinned")
            continue
        archive = packages / item["file"]
        if archive.is_symlink() or not archive.is_file() or digest(archive) != item["sha256"]:
            issues.append(label + " checksum mismatch")
    limits = plan["limits"]
    for key in ("max_concurrent", "min_available_bytes", "min_disk_bytes", "max_probe_percent"):
        value = limits.get(key)
        if type(value) not in (int, float) or not math.isfinite(value) or value <= 0:
            issues.append("invalid limit: " + key)
    try:
        deadline = datetime.fromisoformat(limits["deadline_utc"])
        if (deadline - datetime.now(timezone.utc)).total_seconds() < plan["cases"]["B01"]["seconds"]:
            issues.append("insufficient window")
    except (ValueError, TypeError, KeyError):
        issues.append("missing deadline")
    if platform.system() != "Linux" or not Path("/run/systemd/system").is_dir():
        return issues + ["requires Debian systemd test host"]
    if os.geteuid() == 0:
        issues.append("requires unprivileged test account")
    if not Path("/etc/debian_version").read_text().startswith("12."):
        issues.append("wrong distribution")

    if platform.node() != plan.get("host"):
        issues.append("host not pinned")
    if not issues:
        if shutil.disk_usage(packages).free < limits["min_disk_bytes"]:
            issues.append("insufficient disk")
        mem_kib = int(next(line for line in Path("/proc/meminfo").read_text().splitlines() if line.startswith("MemAvailable:")).split()[1])
        if mem_kib * 1024 < limits["min_available_bytes"]:
            issues.append("insufficient memory")
    for unit in ("freeagent", "freeagent-channel"):
        result = subprocess.run(["systemctl", "show", unit, "-p", "LoadState", "--value"],
                                capture_output=True, timeout=5, text=True)
        if result.stdout.strip() != "not-found":
            issues.append("production service registered or unknown: " + unit)
    if not plan.get("maintenance_approval") or not plan.get("restoration_target"):
        issues.append("maintenance not approved")
    return issues


def report(root):
    with (root / "cases.jsonl").open(encoding="utf-8") as stream:
        cases = [json.loads(line) for line in stream]
    groups = {}
    for row in cases:
        groups.setdefault((row["version"],row["case"],row["scale"]), []).append(row)
    if not groups:
        raise ValueError("no samples")
    with (root / "summary.csv").open("x", newline="", encoding="utf-8") as out:
        writer = csv.writer(out)
        writer.writerow(["version","case","scale","attempts","successes","median_ms","p95_ms"])
        for key, rows in sorted(groups.items()):
            values = sorted(r["elapsed_ms"] for r in rows if r["status"] == "PASS")
            if any(not math.isfinite(x) or x < 0 for x in values):
                raise ValueError("invalid timing")
            n = len(values)
            writer.writerow([*key,len(rows),n,(values[n//2]+values[(n-1)//2])/2 if n else "",
                             values[math.ceil(n*.95)-1] if n else ""])

def collect(root):
    files = ("manifest.json","status.json","samples.jsonl","cases.jsonl","summary.csv","report.md")
    result = root / "SHA256SUMS"
    hashes = []
    for name in files:
        path = root / name
        if not path.is_file() or path.is_symlink() or not path.stat().st_size:
            raise ValueError("missing or invalid evidence: " + name)
        hashes.append(digest(path) + "  " + name)
    content = "\n".join(hashes) + "\n"
    if result.exists():
        if result.read_text() != content:
            raise ValueError("evidence changed after collection")
    else:
        with result.open("x", encoding="ascii", newline="\n") as out:
            out.write(content)


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("command", choices=("preflight","collect","report","status","start","resume","wait","stop"))
    cli.add_argument("root",type=Path)
    cli.add_argument("--plan",type=Path,default=PLAN)
    cli.add_argument("--packages",type=Path,default=Path.cwd())
    cli.add_argument("--trial",action="store_true",help="short B01 background-only rehearsal, never production acceptance")
    args=cli.parse_args()
    if args.command in ("start","resume","wait","stop"):
        from background import command
        command(args)
    elif args.command == "preflight":
        reasons=preflight(json.loads(args.plan.read_text()),args.root)
        print(json.dumps({"blocked":bool(reasons),"reasons":reasons}))
        raise SystemExit(2 if reasons else 0)
    elif args.command == "report":
        report(args.root)
    elif args.command == "collect":
        status=json.loads((args.root/"status.json").read_text())
        collect(args.root / ("attempt-"+str(status["attempt"])) if "attempt" in status and (args.root/"manifest.json").is_file() and not (args.root/"cases.jsonl").exists() else args.root)
    else:
        print((args.root / "status.json").read_text())
