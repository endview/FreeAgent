"""Bounded Debian background-load capture. Never manages production services."""
import json
import os
import re
import subprocess
import sys
import time
from datetime import datetime, timezone
from pathlib import Path

from probe import sample
from run import digest, preflight, report, collect

SCRIPT = Path(__file__).resolve()
FINISHED = {"COMPLETE","FAILED","STOPPED","INCOMPLETE","BLOCKED"}


def state(root):
    return json.loads((root/"status.json").read_text())


def write(root, stage, attempt):
    tmp = root / "status.tmp"
    tmp.write_text(json.dumps({"run_id":root.name, "attempt":attempt, "stage":stage,
                               "heartbeat":time.time()}))
    tmp.replace(root/"status.json")


def unit_name(root):
    return "fa-perf-" + root.name


def active(root):
    status = subprocess.run(["systemctl","--user","show",unit_name(root),
                             "--property=ActiveState","--value"], timeout=10,
                             text=True, capture_output=True)
    if status.stdout.strip() not in {"active","inactive","failed","activating","deactivating"}:
        raise RuntimeError("unit status not verified")
    return status.stdout.strip() not in {"inactive","failed"}


def launch(root, args):
    trial = args.trial
    plan = json.loads(args.plan.read_text())
    if not trial:
        reasons = preflight(plan,args.packages)
        if reasons:
            raise SystemExit("BLOCKED: " + ", ".join(reasons))
    if args.command == "resume":
        prior = state(root)
        if active(root) or prior["stage"]=="COMPLETE":
            raise SystemExit("run active or complete")
        manifest = json.loads((root/"manifest.json").read_text())
        if manifest["plan"]!=digest(args.plan) or manifest["trial"]!=trial:
            raise SystemExit("changed plan")
        attempt=prior["attempt"]+1
    else:
        if root.exists():
            print(json.dumps(state(root)))
            return
        root.mkdir(mode=0o700)
        manifest={"plan":digest(args.plan),"trial":trial,"case":"B01","run_id":root.name}
        (root/"manifest.json").write_text(json.dumps(manifest))
        attempt=1

    seconds=8 if trial else int(plan["cases"]["B01"]["seconds"])
    write(root,"STARTING",attempt)
    cmd=["systemd-run","--user","--collect","--quiet","--unit="+unit_name(root),
         "--property=RuntimeMaxSec="+str(seconds+45),"--property=KillMode=control-group",
         "--property=UMask=0077",sys.executable,"-B",str(SCRIPT),str(root),str(attempt),
         str(args.plan.resolve()),str(args.packages.resolve())]
    if subprocess.run(cmd,timeout=15).returncode:
        write(root,"BLOCKED",attempt)
        raise RuntimeError("systemd refused to start")
    print(json.dumps(state(root)))


def command(args):
    root=args.root.resolve()
    if not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_-]{1,55}",root.name) or args.root.is_symlink():
        raise ValueError("invalid run id")
    if args.command in ("start","resume"):
        return launch(root,args)
    if state(root)["run_id"]!=root.name:
        raise ValueError("wrong run")
    if args.command=="stop":
        (root/("stop-"+str(state(root)["attempt"]))).touch()
    if args.command=="wait":
        while state(root)["stage"] not in FINISHED:
            if not active(root):
                write(root,"INCOMPLETE",state(root)["attempt"])
                break
            time.sleep(1)
    print(json.dumps(state(root)))


def run(root,attempt,plan_path,packages):
    import fcntl
    base = Path(os.environ["XDG_RUNTIME_DIR"])
    os.chdir(root)
    with (base/"freeagent-perf.lock").open("a") as guard:
        fcntl.flock(guard,fcntl.LOCK_EX|fcntl.LOCK_NB)
        manifest=json.loads((root/"manifest.json").read_text())
        plan=json.loads(plan_path.read_text())
        trial=manifest["trial"]
        if digest(plan_path)!=manifest["plan"] or (not trial and preflight(plan,packages)):
            write(root,"BLOCKED",attempt)
            return

        output = root / f"attempt-{attempt}"
        output.mkdir(mode=0o700)
        (output/"manifest.json").write_text(json.dumps(dict(manifest,attempt=attempt)))
        seconds = 8 if trial else int(plan["cases"]["B01"]["seconds"])
        interval = .25 if trial else plan["sample_seconds"]
        started = time.monotonic()
        write(root,"RUNNING",attempt)
        prob = subprocess.Popen([sys.executable,"-B",str(SCRIPT.with_name("probe.py")),
                                 str(interval),str(seconds+20)],cwd=output)
        stage = "COMPLETE"
        try:
            while time.monotonic()-started < seconds:
                if prob.poll() is not None:
                    stage="FAILED"
                    break
                if (root/("stop-"+str(attempt))).exists():
                    stage="STOPPED"
                    break
                if not trial:
                    limits=plan["limits"]
                    point=sample()
                    if (point["disk_bytes"] < limits["min_disk_bytes"] or
                        point["memory_available"] < limits["min_available_bytes"] or
                        datetime.now(timezone.utc) >= datetime.fromisoformat(limits["deadline_utc"])):
                        stage="INCOMPLETE"
                        break
                write(root,"RUNNING",attempt)
                time.sleep(interval)
        finally:
            (output/"stop-probe").touch()
            prob.wait(timeout=15)
        duration = time.monotonic()-started
        lines = (output/"samples.jsonl").read_text().splitlines()
        points = [json.loads(line) for line in lines]
        if not points or (stage=="COMPLETE" and (len(points)<seconds/interval*.8 or
              any(b["time"]-a["time"]>3*interval for a,b in zip(points,points[1:])))):
            stage = "INCOMPLETE"
        record = {"case":"B01","version":"trial" if trial else "background",
                  "scale":1,"status":"PASS" if stage=="COMPLETE" else stage,"elapsed_ms":duration*1000}
        (output/"cases.jsonl").write_text(json.dumps(record)+"\n")
        write(output,stage,attempt)
        report(output)
        (output/"report.md").write_text(f"B01: {stage}; {len(points)} samples; trial={trial}.\n")
        collect(output)
        write(root,stage,attempt)


if __name__=="__main__":
    destination = Path(sys.argv[1])
    attempt = int(sys.argv[2])
    try:
        run(destination,attempt,Path(sys.argv[3]),Path(sys.argv[4]))
    except Exception:
        write(destination,"FAILED",attempt)
        raise
