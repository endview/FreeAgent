"""Run the probe and bounded fault rehearsal without production units or credentials."""
from pathlib import Path
import json
import subprocess
import sys
import tempfile
import time

from run import collect, report, digest, PLAN


def checkpoint(root, stage):
    temporary = root / "status.tmp"
    temporary.write_text(json.dumps({"stage":stage,"heartbeat":time.monotonic()}))
    temporary.replace(root / "status.json")


def rehearse(base, fault):
    root = Path(tempfile.mkdtemp(prefix="trial-",dir=base))
    stamp = {"run_id":root.name,"trial":True,"fault":fault,"plan":digest(PLAN)}
    (root / "manifest.json").write_text(json.dumps(stamp))
    checkpoint(root,"STARTING")
    probe = subprocess.Popen([sys.executable,str(PLAN.with_name("probe.py").resolve()),".05","15"],cwd=root)
    sample_file = root / "samples.jsonl"
    end = time.monotonic()+5
    while time.monotonic() < end and not (sample_file.exists() and sample_file.stat().st_size):
        if probe.poll() is not None:
            raise RuntimeError("probe failed to start")
        time.sleep(.02)
    if not sample_file.exists():
        probe.terminate()
        probe.wait(timeout=5)
        raise TimeoutError("no samples")
    checkpoint(root,"RUNNING")
    start = time.monotonic()
    task = {"exit":"raise SystemExit(7)","timeout":"import time; time.sleep(10)",
            "monitor":"import time; time.sleep(10)"}.get(fault,"import time; time.sleep(.16)")
    worker = subprocess.Popen([sys.executable,"-c",task],cwd=root)
    if fault == "monitor":
        probe.terminate()
    try:
        while worker.poll() is None and probe.poll() is None and time.monotonic()-start < 1:
            time.sleep(.025)
        if probe.poll() is not None:
            status="PROBE_FAILED"
        elif worker.poll() is None:
            status="TIMEOUT"
        elif worker.returncode:
            status="FAILED"
        else:
            status="PASS"

    finally:
        if worker.poll() is None:
            worker.terminate()
        worker.wait(timeout=5)
        (root / "stop-probe").touch()
        probe.wait(timeout=5)
    point = {"version":"rehearsal","case":fault,"scale":1,"status":status,
             "elapsed_ms":1000*(time.monotonic()-start),"worker_exit":worker.returncode,
             "probe_exit":probe.returncode}
    (root / "cases.jsonl").write_text(json.dumps(point)+"\n")
    checkpoint(root,status)
    report(root)
    (root / "report.md").write_text(f"Rehearsal {fault}: {status}. Not a baseline.\n")
    collect(root)
    collect(root)
    return status


if __name__ == "__main__":
    base = Path(sys.argv[1]).resolve()
    base.mkdir(parents=True,exist_ok=True)
    for fault, expected in (("ok","PASS"),("exit","FAILED"),("monitor","PROBE_FAILED"),("timeout","TIMEOUT")):
        seen = rehearse(base,fault)
        if seen != expected:
            raise SystemExit(f"{fault}: expected {expected}, got {seen}")
        print(f"{fault}: {seen} (expected)")
