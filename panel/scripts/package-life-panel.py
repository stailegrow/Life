#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
"""Make an unsigned reproducible Life package, ready for the protected publisher signer."""
import argparse
import gzip
import hashlib
import io
import json
from pathlib import Path
import re
import subprocess
import tarfile

p=argparse.ArgumentParser(description=__doc__);p.add_argument('--binary',type=Path,required=True);p.add_argument('--version',required=True);p.add_argument('--out',type=Path,required=True);a=p.parse_args()
assert re.fullmatch(r'(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})',a.version),'canonical version required'
assert subprocess.check_output([str(a.binary.resolve()),'-v'],text=True,timeout=20).strip()==a.version,'binary version mismatch'
with a.binary.open('rb') as f:h=f.read(64)
assert len(h)==64 and h[:7]==b'\x7fELF\x02\x01\x01' and int.from_bytes(h[18:20],'little')==62,'amd64 Linux ELF required'
updater=Path(__file__).with_name('life-panel-updater.py');files={'x-ui':a.binary,'life-panel-updater.py':updater}
def sha(p):
    with p.open('rb') as f:return hashlib.file_digest(f,'sha256').hexdigest() if hasattr(hashlib,'file_digest') else hashlib.sha256(f.read()).hexdigest()
manifest=json.dumps({'schema':1,'product':'lifevpn-panel','version':a.version,'platform':'linux','architecture':'amd64','files':{n:{'size':p.stat().st_size,'sha256':sha(p)} for n,p in files.items()}},sort_keys=True,separators=(',',':')).encode('utf-8')+b'\n'
a.out.mkdir(parents=True,exist_ok=True);name=f'LifePanel-{a.version}-linux-amd64.tar.gz';archive=a.out/name
with archive.open('xb') as raw,gzip.GzipFile(filename='',fileobj=raw,mode='wb',mtime=0,compresslevel=9) as gz,tarfile.open(fileobj=gz,mode='w',format=tarfile.USTAR_FORMAT) as tar:
    for n in ('manifest.json','x-ui','life-panel-updater.py'):
        t=tarfile.TarInfo(n);t.mode=0o644 if n=='manifest.json' else 0o755;t.uid=t.gid=t.mtime=0
        if n=='manifest.json':t.size=len(manifest);tar.addfile(t,io.BytesIO(manifest))
        else:
            t.size=files[n].stat().st_size
            with files[n].open('rb') as f:tar.addfile(t,f)
checksum=sha(archive);(a.out/(name+'.sha256')).write_text(f'{checksum}  {name}\n',encoding='ascii')
print(f'Unsigned package: {name}\nSHA-256: {checksum}\nSign product lifevpn-panel, canonical version {a.version}. Do not publish without the detached publisher signature.')
