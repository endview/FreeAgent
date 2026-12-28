#!/usr/bin/env python3
"""Compare complete candidate archives and source inventories from two builds."""
from pathlib import Path
import sys
from release_package import digest, render_installer
first,second=map(Path,sys.argv[1:])
archives=lambda root: sorted(p for p in root.iterdir() if p.name.endswith(('.zip','.tar.gz')))
a,b=archives(first),archives(second)
if len(a)!=1 or len(b)!=1 or a[0].name!=b[0].name or digest(a[0])!=digest(b[0]):
    raise SystemExit('FAIL: archive bytes differ')
if (first/'SOURCE_SHA256SUMS.txt').read_bytes()!=(second/'SOURCE_SHA256SUMS.txt').read_bytes():
    raise SystemExit('FAIL: source inventory differs')
if a[0].name.endswith('-linux-amd64-portable.tar.gz'):
    version = a[0].name.removeprefix('FreeAgent-').removesuffix('-linux-amd64-portable.tar.gz')
    checksum = digest(a[0])
    expected = render_installer(version, checksum)
    for folder in (first, second):
        script = folder/'install.sh'
        if not script.is_file() or script.read_bytes() != expected:
            raise SystemExit('FAIL: missing installer or incorrect release pin')
        sums = f'{checksum}  {a[0].name}\n{digest(script)}  install.sh\n'
        if (folder/'SHA256SUMS.txt').read_bytes() != sums.encode():
            raise SystemExit('FAIL: release checksums do not match the archive and installer')
print('PASS: identical archives and source inventories:',digest(a[0]))
