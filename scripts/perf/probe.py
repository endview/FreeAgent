"""Independent, bounded sampler. Does not inspect process arguments or credentials."""
import json
import os
import shutil
import sys
import time
from pathlib import Path


def sample():
    point = {"time": time.monotonic(), "probe": os.getpid(),
             "disk_bytes": shutil.disk_usage(Path.cwd()).free}
    if sys.platform == "linux":
        point["memory_available"] = int(next(line for line in Path("/proc/meminfo").read_text().splitlines()
                                              if line.startswith("MemAvailable:")).split()[1]) * 1024
        point["cpu"] = list(map(int, Path("/proc/stat").read_text().splitlines()[0].split()[1:]))
        point["load"] = os.getloadavg()
        path = next((line[3:] for line in Path("/proc/self/cgroup").read_text().splitlines()
                     if line.startswith("0::")), None)
        if path is not None:
            cg = Path("/sys/fs/cgroup") / path.lstrip("/")
            for key in ("memory.current", "pids.current", "memory.swap.current"):
                if (cg / key).is_file():
                    point[key] = int((cg / key).read_text())
            if (cg / "cpu.stat").is_file():
                point["cpu_stat"] = dict((k,int(v)) for k,v in
                                         (line.split() for line in (cg/"cpu.stat").read_text().splitlines()))
    return point


if __name__ == "__main__":
    interval, timeout = map(float,sys.argv[1:3])
    end = time.monotonic() + timeout
    with Path("samples.jsonl").open("x", encoding="utf-8", buffering=1) as out:
        while not Path("stop-probe").exists() and time.monotonic() < end:
            point = sample()
            out.write(json.dumps(point) + "\n")
            if os.getppid() == 1:
                break
            time.sleep(interval)
