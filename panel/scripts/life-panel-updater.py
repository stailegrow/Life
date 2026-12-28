#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
"""Life Panel's stable, publisher-authenticated, Linux systemd updater.

The 3.4 bridge supports existing standard root SQLite installations only.
No database, Xray binary, service unit, or credentials are fetched from GitHub.
"""
import argparse
import base64
import contextlib
import datetime
import fcntl
import glob
import hashlib
import json
import os
import pathlib
import platform
import re
import shutil
import signal
import sqlite3
import stat
import subprocess
import sys
import tarfile
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request

PRODUCT = 'lifevpn-panel'
REPO = 'stailegrow/Life'
FEED = f'https://api.github.com/repos/{REPO}/releases?per_page=100'
MAX_FEED_PAGES = 5
PIN = 'z96lge0uLd3Kmr/kGidg+hI9cH0f5IblP3ukfi32VHs='
ARCH = 'amd64'
MAX_ARCHIVE = 200 * 1024 * 1024
MAX_MANIFEST = 16384
MAX_FILE = 180 * 1024 * 1024
TAG = re.compile(r'^panel-v(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$')
HEX = re.compile(r'^[0-9a-f]{64}$')
ENV = {'PATH': '/usr/sbin:/usr/bin:/sbin:/bin', 'LC_ALL': 'C', 'LANG': 'C'}

class UpdateError(Exception):
    """Safe, operator-facing reason, deliberately no credentials or paths from config."""


def require(ok, message):
    if not ok:
        raise UpdateError(message)


def version(v):
    m = TAG.fullmatch('panel-v' + str(v))
    require(m is not None, 'Invalid panel version')
    return tuple(map(int, m.groups()))


def names(v):
    version(v)
    a = f'LifePanel-{v}-linux-{ARCH}.tar.gz'
    return a, a + '.sha256', a + '.sig'


def filehash(path):
    with open(path, 'rb') as f:
        return hashlib.file_digest(f, 'sha256').hexdigest() if hasattr(hashlib, 'file_digest') else _hashold(f)


def _hashold(f):
    h = hashlib.sha256()
    for b in iter(lambda: f.read(1024 * 1024), b''):
        h.update(b)
    return h.hexdigest()


def decode_json(data):
    def pairs(xs):
        d = {}
        for k, v in xs:
            require(k not in d, 'Duplicate JSON field')
            d[k] = v
        return d
    try:
        return json.loads(data, object_pairs_hook=pairs)
    except (ValueError, UnicodeError) as e:
        raise UpdateError('Invalid JSON') from e


def command(args, timeout=30, cwd=None, env=None):
    try:
        p = subprocess.run([str(x) for x in args], cwd=cwd, env=env or ENV,
                           stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                           stderr=subprocess.PIPE, timeout=timeout, check=False)
        require(p.returncode == 0, 'Command failed: ' + pathlib.Path(args[0]).name)
        return p.stdout.decode('utf-8', errors='replace').strip()
    except (subprocess.TimeoutExpired, OSError) as e:
        raise UpdateError('Command unavailable or timed out: ' + pathlib.Path(args[0]).name) from e


def fsync_dir(path):
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def safe_dir(path, uid=0, private=False):
    p = pathlib.Path(path)
    s = p.lstat()
    require(stat.S_ISDIR(s.st_mode) and not p.is_symlink() and s.st_uid == uid
            and not s.st_mode & (0o077 if private else 0o022), 'Unsafe directory ownership or permissions')
    return p


def safe_ancestors(path):
    p=pathlib.Path(path)
    require(p.is_absolute() and os.path.normpath(p)==str(p),'Unsupported absolute path')
    for d in p.parents:safe_dir(d)


def safe_regular(path, uid=0):
    p = pathlib.Path(path)
    s = p.lstat()
    require(stat.S_ISREG(s.st_mode) and not p.is_symlink() and s.st_uid == uid
            and s.st_nlink == 1 and not s.st_mode & 0o7022, 'Unsafe file ownership or permissions')
    return s


def missing(path):
    return not os.path.lexists(path)


def private_dir(path, uid=0):
    p = pathlib.Path(path)
    if missing(p):
        p.mkdir(mode=0o700)
        fsync_dir(p.parent)
    return safe_dir(p, uid, True)


def safe_atomic_bytes(path, data, mode=0o600):
    p = pathlib.Path(path)
    fd, temp = tempfile.mkstemp(prefix='.life-write-', dir=p.parent)
    try:
        with os.fdopen(fd, 'wb') as f:
            f.write(data); f.flush(); os.fchmod(f.fileno(), mode); os.fsync(f.fileno())
        os.replace(temp, p); fsync_dir(p.parent)
    finally:
        with contextlib.suppress(FileNotFoundError): os.unlink(temp)


def atomic_copy(src, dst, mode, uid, gid, digest):
    p = pathlib.Path(dst)
    fd, temp = tempfile.mkstemp(prefix='.life-stage-', dir=p.parent)
    try:
        with os.fdopen(fd, 'wb') as f, open(src, 'rb') as r:
            shutil.copyfileobj(r, f, 1024 * 1024)
            f.flush(); os.fchown(f.fileno(), uid, gid); os.fchmod(f.fileno(), mode); os.fsync(f.fileno())
        require(filehash(temp) == digest, 'Staging hash mismatch')
        os.replace(temp, p); fsync_dir(p.parent)
    finally:
        with contextlib.suppress(FileNotFoundError): os.unlink(temp)


def exact_asset(v, name):
    return f'https://github.com/{REPO}/releases/download/panel-v{v}/{name}'


class StrictRedirect(urllib.request.HTTPRedirectHandler):
    def __init__(self, allow): self.allow = allow
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        require(self.allow(newurl), 'Unexpected GitHub redirect')
        return super().redirect_request(req, fp, code, msg, headers, newurl)


def github_https(url):
    p = urllib.parse.urlsplit(url)
    return p.scheme == 'https' and p.username is None and p.password is None and p.port in (None, 443)


def asset_redirect(url):
    return github_https(url) and urllib.parse.urlsplit(url).hostname in {
        'release-assets.githubusercontent.com', 'objects.githubusercontent.com', 'github-releases.githubusercontent.com'}


def transfer(url, limit, dest=None, redirect=lambda _: False):
    require(github_https(url), 'Invalid release URL')
    request = urllib.request.Request(url, headers={'User-Agent': 'LifePanel-Updater/3.4', 'Accept': 'application/vnd.github+json' if url in {FEED,*(FEED+f'&page={i}' for i in range(2,MAX_FEED_PAGES+1))} else 'application/octet-stream'})
    opener = urllib.request.build_opener(StrictRedirect(redirect))
    try:
        with opener.open(request, timeout=15) as r:
            require(r.status == 200 and (r.geturl() == url or redirect(r.geturl())), 'Invalid release response')
            length = r.headers.get('Content-Length')
            if length is not None: require(length.isdecimal() and int(length) <= limit, 'Release asset too large')
            total = 0; deadline = time.monotonic() + 180
            with (open(dest, 'xb') if dest else contextlib.nullcontext(bytearray())) as out:
                while True:
                    require(time.monotonic() < deadline, 'Release download timed out')
                    block = r.read(256 * 1024)
                    if not block: break
                    total += len(block); require(total <= limit, 'Release asset too large')
                    out.write(block) if dest else out.extend(block)
                if length is not None: require(total == int(length), 'Truncated release download')
                if dest: out.flush(); os.fsync(out.fileno())
                else: return bytes(out)
    except (urllib.error.URLError, OSError, TimeoutError) as e:
        raise UpdateError('GitHub release download failed') from e


def select_release(items, current):
    current_key = version(current)
    require(isinstance(items, list) and len(items) <= 100 * MAX_FEED_PAGES, 'Invalid GitHub release feed')
    seen = set(); candidates = []
    for release in items:
        if not isinstance(release, dict): continue
        m = TAG.fullmatch(str(release.get('tag_name', '')))
        if not m or release.get('draft') is not False or release.get('prerelease') is not False: continue
        v = '.'.join(m.groups()); key = version(v)
        require(v not in seen, 'Ambiguous panel release tag'); seen.add(v)
        if key <= current_key: continue
        assets = release.get('assets')
        require(isinstance(assets, list), 'Missing panel release assets')
        match = {}
        required = names(v)
        for entry in assets:
            if not isinstance(entry, dict) or entry.get('name') not in required: continue
            n = entry['name']; require(n not in match, 'Duplicate panel release asset')
            require(entry.get('browser_download_url') == exact_asset(v, n) and entry.get('state') == 'uploaded', 'Wrong panel release asset')
            size = entry.get('size'); limit = MAX_ARCHIVE if n == required[0] else 4096
            require(type(size) is int and 0 < size <= limit, 'Invalid panel release asset size')
            match[n] = entry['browser_download_url']
        # Do not silently downgrade to an older available package if newest publication is incomplete.
        candidates.append((key, v, match))
    if not candidates: return None
    _, v, match = max(candidates, key=lambda x:x[0]); require(set(match) == set(names(v)), 'Latest panel release is incomplete')
    return v, match


def discover(current):
    all_items=[]
    for page in range(1,MAX_FEED_PAGES+1):
        url=FEED if page==1 else FEED+f'&page={page}'
        items=decode_json(transfer(url,4*1024*1024))
        require(isinstance(items,list) and len(items)<=100,'Invalid GitHub release page')
        all_items.extend(items)
        if len(items)<100:return select_release(all_items,current)
    raise UpdateError('Release feed exceeded bounded 500-release discovery; use verified offline maintenance')


def verify_package(archive, sha_path, sig_path, target, current, stage, pin=PIN):
    require(version(target) > version(current), 'Downgrade or already-installed release rejected')
    expected_name = names(target)[0]
    require(archive.name == expected_name and archive.is_file() and archive.stat().st_size <= MAX_ARCHIVE, 'Invalid package filename or size')
    require(sha_path.stat().st_size <= 4096 and sig_path.stat().st_size == 64, 'Invalid signature or checksum size')
    raw = sha_path.read_bytes()
    m = re.fullmatch(rb'([0-9a-f]{64}) [ *]' + re.escape(expected_name.encode('ascii')) + rb'\n', raw)
    require(m is not None, 'Invalid checksum manifest'); digest = m.group(1).decode('ascii')
    require(filehash(archive) == digest, 'Package SHA-256 mismatch')
    # SPKI header for Ed25519; only the embedded pinned key is trusted in production.
    rawkey = base64.b64decode(pin, validate=True); require(len(rawkey) == 32, 'Invalid publisher key')
    key = stage / 'publisher.der'; msg = stage / 'message'; key.write_bytes(bytes.fromhex('302a300506032b6570032100') + rawkey)
    msg.write_bytes(f'LifeVPN-update-v1\n{PRODUCT}\n{target}\n{digest}\n'.encode('ascii'))
    command(['openssl', 'pkeyutl', '-verify', '-pubin', '-keyform', 'DER', '-inkey', key,
             '-rawin', '-in', msg, '-sigfile', sig_path], timeout=15)
    permitted = {'manifest.json': MAX_MANIFEST, 'x-ui': MAX_FILE, 'life-panel-updater.py': 512 * 1024}
    found = set()
    try:
        with tarfile.open(archive, mode='r:gz') as tar:
            for item in tar:
                require(item.name in permitted and item.name not in found and item.isfile()
                        and not item.issparse() and 0 < item.size <= permitted[item.name], 'Unexpected, duplicate or unsafe package entry')
                found.add(item.name)
                with tar.extractfile(item) as src, open(stage / item.name, 'xb') as dst:
                    shutil.copyfileobj(src, dst, 1024 * 1024); dst.flush(); os.fsync(dst.fileno())
        require(found == set(permitted), 'Package files missing')
    except (OSError, EOFError, tarfile.TarError) as e:
        raise UpdateError('Malformed release archive') from e
    manifest = decode_json((stage / 'manifest.json').read_bytes())
    require(isinstance(manifest, dict) and set(manifest) == {'schema','product','version','platform','architecture','files'}
            and type(manifest['schema']) is int and manifest['schema'] == 1 and manifest['product'] == PRODUCT
            and manifest['version'] == target and manifest['platform'] == 'linux' and manifest['architecture'] == ARCH
            and isinstance(manifest['files'], dict) and set(manifest['files']) == {'x-ui','life-panel-updater.py'}, 'Invalid package manifest')
    for n, item in manifest['files'].items():
        require(isinstance(item, dict) and set(item) == {'size','sha256'} and type(item['size']) is int
                and item['size'] == (stage / n).stat().st_size and isinstance(item['sha256'],str)
                and HEX.fullmatch(item['sha256']) and filehash(stage / n) == item['sha256'], 'Package file verification failed')
    with open(stage / 'x-ui', 'rb') as f: elf = f.read(64)
    require(len(elf) >= 64 and elf[:7] == b'\x7fELF\x02\x01\x01' and int.from_bytes(elf[18:20],'little') == 62
            and int.from_bytes(elf[16:18],'little') in (2,3), 'Package is not a Linux amd64 executable')
    os.chmod(stage / 'x-ui', 0o700)
    require(command([stage / 'x-ui', '-v']) == target, 'Binary version mismatch')
    return digest


def sqlite_url(path): return pathlib.Path(path).absolute().as_uri() + '?mode=ro'


def sql_integrity(path):
    with sqlite3.connect(sqlite_url(path), uri=True, timeout=5) as db:
        deadline=time.monotonic()+30
        db.set_progress_handler(lambda: int(time.monotonic()>deadline),10000)
        db.execute('pragma query_only=on'); require(db.execute('pragma quick_check').fetchall() == [('ok',)], 'SQLite integrity check failed')


def online_backup(src, dst):
    require(missing(dst), 'Backup destination already exists')
    require(missing(str(src)+'-wal') or not missing(str(src)+'-shm'), 'SQLite WAL exists without SHM')
    deadline = time.monotonic() + 180
    def progress(_status, _remaining, _total): require(time.monotonic() < deadline, 'Online SQLite backup timed out')
    with sqlite3.connect(sqlite_url(src), uri=True, timeout=10) as r, sqlite3.connect(dst, timeout=10) as w:
        r.execute('pragma query_only=on'); r.backup(w, pages=1000, progress=progress, sleep=0.05)
        require(w.execute('pragma quick_check').fetchall() == [('ok',)], 'Online backup integrity check failed')
    os.chmod(dst, 0o600)
    with open(dst, 'rb') as f: os.fsync(f.fileno())


def identity_digests(db,tables):
    fields={
        'inbounds':('id','user_id','tag','protocol','listen','port','node_id','origin_node_guid','exclude_from_sub','share_addr_strategy','share_addr','disable_flow','stream_settings','sniffing'),
        'clients':('id','email','sub_id','uuid','flow','security','limit_ip','limit_hwid','total_gb','expiry_time','group_name','enable'),
        'client_inbounds':('client_id','inbound_id','flow_override'),
        'users':('id','username'),
        'nodes':('id','name','scheme','address','port','base_path','enable','tls_verify_mode','pinned_cert_sha256','inbound_sync_mode','inbound_tags','outbound_tag'),
    }
    out={}
    for table,allowed in fields.items():
        if table not in tables:continue
        present={r[1] for r in db.execute(f'pragma table_info({table})')}
        cols=[c for c in allowed if c in present]
        if not cols:continue
        # All SQL identifiers come from the fixed source allowlist, not the DB.
        h=hashlib.sha256();h.update(json.dumps(cols,separators=(',',':')).encode('utf-8'))
        sort=','.join(cols[:2] if table=='client_inbounds' else cols[:1])
        for row in db.execute(f'select {",".join(cols)} from {table} order by {sort}'):
            h.update(json.dumps(row,separators=(',',':'),ensure_ascii=False).encode('utf-8'));h.update(b'\n')
        out[table]=h.hexdigest()
    return out


def node_inventory(dbpath):
    with sqlite3.connect(sqlite_url(dbpath), uri=True, timeout=8) as db:
        db.execute('pragma query_only=on')
        tables = {r[0] for r in db.execute("select name from sqlite_master where type='table'")}
        require('inbounds' in tables, 'Unsupported database schema')
        protocols = db.execute('select protocol,count(*),sum(case when enable!=0 then 1 else 0 end) from inbounds group by protocol order by protocol').fetchall()
        require(not any((r[0] or '').lower() == 'tuic' for r in protocols), 'TUIC-enabled database needs separately validated maintenance')
        counts = {name:db.execute(f'select count(*) from {name}').fetchone()[0] for name in ('clients','users','nodes') if name in tables}
        nodes = []
        if 'nodes' in tables:
            cols = {r[1] for r in db.execute('pragma table_info(nodes)')}
            fields = ('name','panel_version','config_dirty','status','last_heartbeat')
            if set(fields) <= cols:
                nodes = [dict(zip(fields, r)) for r in db.execute('select '+','.join(fields)+' from nodes order by name')]
            else: require(counts.get('nodes',0) == 0, 'Unsupported registered node schema')
        require(all(n['config_dirty'] == 0 for n in nodes), 'Registered node config requires reconciliation')
        return {'counts':counts, 'protocols':[list(r) for r in protocols], 'nodes': nodes,'identities':identity_digests(db,tables)}


def inventory_matches(old, new, heartbeat=True):
    if old['counts'] != new['counts'] or old['protocols'] != new['protocols'] or old.get('identities') != new.get('identities'): return False
    a={n['name']:n for n in old['nodes']}; b={n['name']:n for n in new['nodes']}
    if a.keys() != b.keys():return False
    for k in a:
        if a[k]['panel_version'] != b[k]['panel_version'] or b[k]['config_dirty'] != 0:return False
        if a[k]['status'] == 'online' and (b[k]['status'] != 'online' or heartbeat and b[k]['last_heartbeat'] <= a[k]['last_heartbeat']):return False
    return True


class Runtime:
    def __init__(self):
        self.uid=0; self.service='x-ui.service'; self.install=pathlib.Path('/usr/local/x-ui'); self.dbdir=pathlib.Path('/etc/x-ui')
        self.rootback=pathlib.Path('/root/life-panel-backups'); self.lock=self.rootback/'life-update.lock'
        self.panel=self.install/'x-ui'; self.updater=self.install/'life-panel-updater.py'; self.bin=self.install/'bin'; self.core=self.bin/'xray-linux-amd64'; self.coreconf=self.bin/'config.json'
        self.db=self.dbdir/'x-ui.db'; self.traffic=self.dbdir/'traffic-log.db'; self.status=self.dbdir/'update-status.json'
        self.marker=self.rootback/'life-update-active.json'

    def check_layout(self, supervised=False):
        require(platform.system()=='Linux' and platform.machine() in ('x86_64','amd64') and os.geteuid()==0, 'Supported platform is root Linux amd64')
        for p in (self.install,self.dbdir,self.rootback,self.bin):safe_ancestors(p)
        safe_dir(self.install); safe_dir(self.dbdir); safe_dir(self.bin)
        for f in (self.panel,self.core,self.coreconf,self.db): safe_regular(f)
        if not missing(self.traffic):safe_regular(self.traffic)
        else:require(missing(str(self.traffic)+'-wal') and missing(str(self.traffic)+'-shm'),'Traffic database missing but sidecars exist')
        if not missing(self.updater): safe_regular(self.updater)
        if not missing(self.status):safe_regular(self.status)
        if supervised:
            require(any(re.search(r'/life-panel-update[-a-zA-Z0-9]*\.service$', line) for line in pathlib.Path('/proc/self/cgroup').read_text().splitlines())
                    and not any(line.endswith('/x-ui.service') for line in pathlib.Path('/proc/self/cgroup').read_text().splitlines()), 'Use an independently supervised life-panel-update systemd unit')

    def show(self, key): return command(['systemctl','show',self.service,'-p',key,'--value'], timeout=15)

    def version(self):
        # Reject ordinary upstream x-ui even if its numerical version matches. The
        # legacy Life bridge and the new Life helper both contain these identifiers.
        markers=(b'Life VPN updates use separately verified offline release packages', b'Verified Life update helper is unavailable')
        with open(self.panel,'rb') as f:
            tail=b''; branded=False
            while True:
                block=f.read(1024*1024)
                if not block:break
                chunk=tail+block
                if any(m in chunk for m in markers):branded=True;break
                tail=chunk[-128:]
        require(branded,'Installed binary is not a recognized Life Panel release')
        return command([self.panel,'-v'])

    def unit_files(self):
        u=pathlib.Path(self.show('FragmentPath'))
        require(str(u) in ('/etc/systemd/system/x-ui.service','/usr/lib/systemd/system/x-ui.service','/lib/systemd/system/x-ui.service'), 'Unsupported systemd unit')
        raw=[str(u)]+self.show('DropInPaths').split()+re.findall(r'/[^\s()]+',self.show('EnvironmentFiles'))
        paths=sorted({pathlib.Path(p) for p in raw if not missing(p)})
        for p in paths: safe_regular(p)
        return paths

    def unit_checks(self):
        require(self.show('WorkingDirectory') == str(self.install) and self.show('User') in ('','root') and self.show('KillMode')=='mixed', 'Unsupported systemd identity')
        s=self.show('ExecStart')
        require('path='+str(self.panel)+' ;' in s and 'argv[]='+str(self.panel)+' ;' in s, 'Unsupported systemd ExecStart')
        return self.unit_files()

    def child_and_listeners(self,pid):
        children=set()
        for p in glob.glob(f'/proc/{pid}/task/*/children'):
            with contextlib.suppress(FileNotFoundError): children.update(pathlib.Path(p).read_text().split())
        cores=[]
        for p in children:
            with contextlib.suppress(FileNotFoundError):
                if os.readlink(f'/proc/{p}/exe') == str(self.core): cores.append(p)
        require(bool(cores),'Missing panel-managed Xray child')
        listeners=sorted({l.split()[3] for l in command(['ss','-H','-ltnp']).splitlines() if len(l.split())>3 and re.search(r'pid='+re.escape(pid)+r',',l)})
        require(bool(listeners),'No panel listener'); return listeners

    def running_pid(self):
        pid=self.show('MainPID'); require(self.show('ActiveState')=='active' and pid.isdecimal() and int(pid)>0,'Panel service not active')
        require(os.readlink(f'/proc/{pid}/exe')==str(self.panel) and os.readlink(f'/proc/{pid}/cwd')==str(self.install),'Panel process identity mismatch')
        return pid

    def env_checks(self,pid):
        env=dict(kv.split(b'=',1) for kv in pathlib.Path(f'/proc/{pid}/environ').read_bytes().split(b'\0') if b'=' in kv)
        require(not env.get(b'XUI_DB_DSN') and env.get(b'XUI_DB_TYPE',b'').lower() in (b'',b'sqlite',b'sqlite3'),'PostgreSQL requires separate maintenance')
        for key,p,default in ((b'XUI_DB_FOLDER',self.dbdir,'/etc/x-ui'),(b'XUI_BIN_FOLDER',self.bin,str(self.bin)),(b'XUI_NODE_TOKEN_KEY_FILE',self.dbdir/'node_token_key.json',str(self.dbdir/'node_token_key.json'))):
            actual=env.get(key,b'').decode() or default
            if not actual.startswith('/'):actual=str(self.install/actual)
            require(os.path.normpath(actual)==str(p),'Unsupported configured path')

    def core_test(self):
        cfg=decode_json(self.coreconf.read_bytes()); require(isinstance(cfg,dict),'Invalid Xray configuration')
        require(not any(str(o.get('protocol','')).lower()=='tuic' for k in ('inbounds','outbounds') for o in cfg.get(k,[]) if isinstance(o,dict)),'TUIC configuration needs separate maintenance')
        command([self.core,'run','-test','-config',self.coreconf],timeout=45,cwd=self.bin,env={**ENV,'XRAY_LOCATION_ASSET':str(self.bin)})

    def preflight(self):
        self.check_layout(True); units=self.unit_checks(); pid=self.running_pid(); self.env_checks(pid)
        self.core_test()
        current=self.version(); require(version(current)>=(3,3,0),'Only Life 3.3.0 or later can use this updater')
        return {'version':current,'pid':pid,'panelSha':filehash(self.panel),'coreSha':filehash(self.core),'coreVersion':command([self.core,'version']).splitlines()[0], 'listeners':self.child_and_listeners(pid),'units':{str(p):filehash(p) for p in units},'inventory':node_inventory(self.db),'trafficPresent':not missing(self.traffic)}

    def stopped(self):
        require(self.show('ActiveState')=='inactive' and self.show('MainPID')=='0','Service stop not confirmed')
        for f in glob.glob('/proc/[0-9]*/exe'):
            with contextlib.suppress(FileNotFoundError,PermissionError,ProcessLookupError):
                target=os.readlink(f); require(target not in {str(self.panel),str(self.core),str(self.panel)+' (deleted)',str(self.core)+' (deleted)'},'Old service process still running')

    def stop(self):
        command(['systemctl','stop',self.service],timeout=120); self.stopped()

    def start(self): command(['systemctl','start',self.service],timeout=120)

    def ready(self, old, target, panelsha, heartbeat=True, allow_old=False):
        try:
            pid=self.running_pid(); self.env_checks(pid); require(allow_old or pid!=old['pid'],'Old process still running')
            require(self.version()==target and filehash(self.panel)==panelsha and filehash(self.core)==old['coreSha'] and command([self.core,'version']).splitlines()[0]==old['coreVersion'],'New executable or preserved Xray identity mismatch')
            require({str(p):filehash(p) for p in self.unit_checks()}==old['units'],'Unit/configuration metadata changed')
            require(set(old['listeners'])<=set(self.child_and_listeners(pid)),'Previous listener missing')
            sql_integrity(self.db)
            if old.get('trafficPresent') or not missing(self.traffic):sql_integrity(self.traffic)
            self.core_test()
            require(inventory_matches(old['inventory'],node_inventory(self.db),heartbeat),'Database inventory or node heartbeat not ready')
            return True
        except (UpdateError,OSError,sqlite3.Error,ValueError,KeyError):return False

    def wait_ready(self,old,target,panelsha,heartbeat=True):
        end=time.monotonic()+180
        while time.monotonic()<end:
            if self.ready(old,target,panelsha,heartbeat):
                time.sleep(3)
                if self.ready(old,target,panelsha,heartbeat): return
            time.sleep(2)
        raise UpdateError('Panel/Xray/listener/database health check failed')

    def data_files(self):
        # Scoped to this panel's own canonical store; reject symlinks and unsafe paths.
        result={}
        for directory, dirs, files in os.walk(self.dbdir,followlinks=False):
            d=pathlib.Path(directory);safe_dir(d,self.uid)
            for name in dirs: safe_dir(d/name,self.uid)
            for name in files:
                f=d/name
                if f==self.status:continue
                safe_regular(f,self.uid); rel=f.relative_to(self.dbdir).as_posix()
                require(not any(part.startswith('.life-stage-') for part in pathlib.PurePosixPath(rel).parts),'Interrupted DB staging found')
                result['data/'+rel]=f
        return result

    def install_files(self):
        result={}
        special={self.panel,self.updater,self.core,self.coreconf}
        for directory, dirs, files in os.walk(self.install,followlinks=False):
            d=pathlib.Path(directory);safe_dir(d,self.uid)
            for name in dirs:safe_dir(d/name,self.uid)
            for name in files:
                f=d/name
                if f in special:continue
                safe_regular(f,self.uid);rel=f.relative_to(self.install).as_posix()
                require(not any(part.startswith('.life-stage-') for part in pathlib.PurePosixPath(rel).parts),'Interrupted panel staging found')
                result['install/'+rel]=f
        return result

    def paths(self):
        return {'panel':self.panel,'updater':self.updater,'core':self.core,'config':self.coreconf,**self.install_files(),**self.data_files(),'data/traffic-log.db':self.traffic}

    def space(self,package_size):
        n=sum(p.stat().st_size for p in self.paths().values() if not missing(p)); needed=3*n+2*package_size+128*1024*1024
        require(all(shutil.disk_usage(p).free>needed for p in (self.install,self.dbdir,self.rootback)),'Insufficient free disk for backup and staging')

    def set_status(self,run_id,state,msg):
        safe_atomic_bytes(self.status,json.dumps({'runId':run_id,'state':state,'exitCode':0 if state=='success' else (1 if state=='failed' else 0),'finishedAt':int(time.time()),'message':msg},separators=(',',':')).encode('utf-8'))


def new_backup(rt,label):
    return pathlib.Path(tempfile.mkdtemp(prefix=datetime.datetime.now(datetime.timezone.utc).strftime('%Y%m%dT%H%M%SZ')+'-'+label+'-',dir=rt.rootback))


def prepare_online(rt, parent):
    for src in (rt.db,rt.traffic):
        if src==rt.traffic and missing(src):
            require(missing(str(src)+'-wal') and missing(str(src)+'-shm'),'Traffic database missing but sidecars exist');continue
        online_backup(src,parent/(src.name+'.online-backup'))
    fsync_dir(parent)


def capture(rt, backup, old, target, digest):
    entries={}; rt.stopped()
    paths=rt.paths()
    # Snapshot all mutable DB files and the executable/config/core, even though core is not replaced.
    for i,(name,src) in enumerate(sorted(paths.items())):
        if missing(src): entries[name]=None;continue
        s=safe_regular(src,rt.uid);dst=backup/f'file-{i:06d}'
        with open(src,'rb') as r,open(dst,'xb') as w:shutil.copyfileobj(r,w,1024*1024);w.flush();os.fsync(w.fileno())
        h=filehash(dst); require(h==filehash(src),'Snapshot verification failed')
        entries[name]={'blob':dst.name,'sha256':h,'mode':stat.S_IMODE(s.st_mode),'uid':s.st_uid,'gid':s.st_gid}
    # Unit/env copies are retained privately but not actively changed or restored.
    for i,(path,digest_unit) in enumerate(sorted(old['units'].items())):
        dest=backup/f'unit-{i:06d}';shutil.copyfile(path,dest);os.chmod(dest,0o600);require(filehash(dest)==digest_unit,'Unit snapshot verification failed')
    record={'schema':1,'old':old,'target':target,'targetSha':digest,'entries':entries}
    safe_atomic_bytes(backup/'manifest.json',json.dumps(record,sort_keys=True,separators=(',',':')).encode('utf-8'))
    safe_atomic_bytes(backup/'manifest.sha256',(filehash(backup/'manifest.json')+'\n').encode('ascii'))
    # Verify a detached raw DB/WAL/SHM copy without touching pristine rollback bytes.
    with tempfile.TemporaryDirectory(dir=backup) as tmp:
        for src in (rt.db,rt.traffic):
            if src==rt.traffic and entries.get('data/traffic-log.db') is None:continue
            for suffix in ('','-wal','-shm'):
                key='data/'+src.name+suffix
                if entries.get(key):shutil.copyfile(backup/entries[key]['blob'],pathlib.Path(tmp)/(src.name+suffix))
            sql_integrity(pathlib.Path(tmp)/src.name)
    fsync_dir(backup);fsync_dir(rt.rootback)
    return record


def validate_snapshot(rt, backup):
    require(backup.parent==rt.rootback and not backup.is_symlink(),'Backup must be in the private backup directory')
    safe_dir(backup,rt.uid,True)
    for p in (backup/'manifest.json',backup/'manifest.sha256'):safe_regular(p,rt.uid)
    require((backup/'manifest.sha256').read_text(encoding='ascii')==filehash(backup/'manifest.json')+'\n','Backup manifest hash mismatch')
    r=decode_json((backup/'manifest.json').read_bytes());require(isinstance(r,dict) and set(r)=={'schema','old','target','targetSha','entries'} and r['schema']==1 and HEX.fullmatch(r['targetSha']),'Invalid backup manifest')
    version(r['old']['version']);version(r['target']);names(r['old']['version'])
    names_seen=set()
    for name,e in r['entries'].items():
        require(name in ('panel','updater','core','config') or name.startswith(('data/','install/')),'Invalid backup entry')
        if '/' in name:
            scope,raw=name.split('/',1);rel=pathlib.PurePosixPath(raw)
            require(not rel.is_absolute() and rel.parts and '..' not in rel.parts and rel.as_posix()==raw and not (scope=='data' and raw=='update-status.json') and not (scope=='install' and raw in ('x-ui','life-panel-updater.py','bin/xray-linux-amd64','bin/config.json')),'Invalid backup path')
        if e is None:require(name in ('updater','data/traffic-log.db'),'Invalid absent backup entry');continue
        require(isinstance(e,dict) and set(e)=={'blob','sha256','mode','uid','gid'} and re.fullmatch(r'file-[0-9]{6}',e['blob']) and e['blob'] not in names_seen and HEX.fullmatch(e['sha256']) and type(e['mode']) is int and 0<=e['mode']<=0o777 and not e['mode']&0o022 and e['uid']==rt.uid and type(e['gid']) is int,'Invalid backup metadata')
        names_seen.add(e['blob']);f=backup/e['blob'];safe_regular(f,rt.uid);require(filehash(f)==e['sha256'],'Backup file hash mismatch')
    require(all(r['entries'].get(k) is not None for k in ('panel','core','config','data/x-ui.db')) and 'data/traffic-log.db' in r['entries'],'Backup lacks essential files')
    return r


def restore(rt, backup):
    rt.stopped();r=validate_snapshot(rt,backup); entries=r['entries']; current=rt.paths()
    for name,e in sorted(entries.items()):
        dst=current.get(name)
        if dst is None:
            require(name.startswith(('data/','install/')),'Invalid restore path');scope,raw=name.split('/',1);base=rt.dbdir if scope=='data' else rt.install;dst=base/raw
            for d in reversed(dst.relative_to(base).parents):
                if str(d)=='.': continue
                p=base/d
                if missing(p):p.mkdir(mode=0o700);fsync_dir(p.parent)
                safe_dir(p,rt.uid)
        if not missing(dst):safe_regular(dst,rt.uid)
        if e is None:
            if not missing(dst):dst.unlink();fsync_dir(dst.parent)
        else:atomic_copy(backup/e['blob'],dst,e['mode'],e['uid'],e['gid'],e['sha256'])
    # Files newly created by the failed candidate inside this panel's own data store
    # must not survive rollback (WAL/SHM, new token state, migrations); never touch other paths.
    for name,dst in current.items():
        if name.startswith(('data/','install/')) and name not in entries and not missing(dst):
            safe_regular(dst,rt.uid); dst.unlink();fsync_dir(dst.parent)
    return r


def update_transaction(rt, stage, target, run_id):
    old=rt.preflight(); version(target); require(version(target)>version(old['version']),'Older panel cannot be installed')
    private_dir(rt.rootback,rt.uid);require(missing(rt.marker),'An interrupted update needs manual recovery')
    rt.space((stage/'x-ui').stat().st_size); backup=new_backup(rt,'update'); changed=False; stopped=False
    try:
        rt.set_status(run_id,'pending','Backing up databases and panel');prepare_online(rt,backup)
        # Re-read identity/counts immediately before stopping, preserve concurrent legitimate edits.
        newold=rt.preflight(); require(newold['pid']==old['pid'] and newold['panelSha']==old['panelSha'] and newold['coreSha']==old['coreSha'],'Running panel changed during preflight');old=newold
        safe_atomic_bytes(rt.marker,json.dumps({'backup':backup.name,'runId':run_id,'phase':'preparing'}).encode('utf-8'))
        rt.set_status(run_id,'pending','Stopping panel for verified backup'); stopped=True;rt.stop()
        old['inventory']=node_inventory(rt.db);old['trafficPresent']=not missing(rt.traffic)
        digest=filehash(stage/'x-ui');capture(rt,backup,old,target,digest);rt.core_test()
        safe_atomic_bytes(rt.marker,json.dumps({'backup':backup.name,'runId':run_id,'phase':'snapshot-ready'}).encode('utf-8'))
        changed=True; s=safe_regular(rt.panel,rt.uid)
        atomic_copy(stage/'x-ui',rt.panel,stat.S_IMODE(s.st_mode),s.st_uid,s.st_gid,digest)
        if not missing(rt.updater):safe_regular(rt.updater,rt.uid)
        atomic_copy(stage/'life-panel-updater.py',rt.updater,0o755,rt.uid,rt.uid,filehash(stage/'life-panel-updater.py'))
        rt.set_status(run_id,'pending','Starting updated panel and checking Xray/database');rt.start();rt.wait_ready(old,target,digest)
        # Commit only after native panel, previous listeners, Xray, DB and node checks.
        rt.marker.unlink();fsync_dir(rt.rootback)
        rt.set_status(run_id,'success','Verified update completed; rollback backup retained')
        return backup
    except BaseException as e:
        try:
            if changed:
                rt.set_status(run_id,'pending','Health check failed; restoring verified backup')
                rt.stop();restore(rt,backup)
            if stopped:
                if not changed and rt.ready(old,old['version'],old['panelSha'],False,True):pass
                else:
                    rt.start();rt.wait_ready(old,old['version'],old['panelSha'],False)
            if not missing(rt.marker):rt.marker.unlink();fsync_dir(rt.rootback)
            rt.set_status(run_id,'failed','Update failed; original panel restored' if stopped else 'Update rejected before stopping the panel')
        except BaseException:
            # Keep durable active marker and private backup; never guess at state or delete backup.
            if missing(rt.marker): safe_atomic_bytes(rt.marker,json.dumps({'backup':backup.name,'runId':run_id}).encode('utf-8'))
            with contextlib.suppress(Exception):rt.set_status(run_id,'failed','MANUAL_RECOVERY_REQUIRED; private backup retained')
            raise UpdateError('MANUAL_RECOVERY_REQUIRED; private backup retained') from e
        raise UpdateError('Update failed; original panel restored' if stopped else 'Update rejected before stopping the panel') from e


def rollback_transaction(rt, backup, run_id):
    target=validate_snapshot(rt,backup)
    # Recover an interrupted transaction only from its exact recorded backup. Otherwise
    # back up the currently running installation before deliberate historical rollback.
    recovery=None
    if not missing(rt.marker):
        m=decode_json(rt.marker.read_bytes());require(m.get('backup')==backup.name,'Another interrupted transaction is recorded');recovery=m
    current_backup=None; current=None; stopped=False; changed=False
    try:
        if not recovery:
            current=rt.preflight();require(current['version']==target['target'] and current['panelSha']==target['targetSha'],'Backup does not match the currently installed release')
            rt.space(rt.panel.stat().st_size);current_backup=new_backup(rt,'before-manual-rollback');prepare_online(rt,current_backup)
            current=rt.preflight();require(current['version']==target['target'] and current['panelSha']==target['targetSha'],'Panel changed during rollback preflight')
        stopped=True;rt.stop()
        if current:
            capture(rt,current_backup,current,target['old']['version'],target['old']['panelSha'])
            safe_atomic_bytes(rt.marker,json.dumps({'backup':current_backup.name,'runId':run_id}).encode('utf-8'))
        changed=True;rt.set_status(run_id,'pending','Restoring selected private backup');restore(rt,backup);rt.start();rt.wait_ready(target['old'],target['old']['version'],target['old']['panelSha'],False)
        if not missing(rt.marker):rt.marker.unlink();fsync_dir(rt.rootback)
        rt.set_status(run_id,'success','Verified rollback completed')
    except BaseException as e:
        if current and current_backup:
            try:
                if changed:rt.stop();restore(rt,current_backup)
                if stopped:rt.start();rt.wait_ready(current,current['version'],current['panelSha'],False)
                if not missing(rt.marker):rt.marker.unlink();fsync_dir(rt.rootback)
                rt.set_status(run_id,'failed','Rollback failed; current panel restored')
                raise UpdateError('Rollback failed; current panel restored') from e
            except UpdateError as err:
                if str(err)=='Rollback failed; current panel restored':raise
            except BaseException:pass
        with contextlib.suppress(Exception):rt.set_status(run_id,'failed','MANUAL_RECOVERY_REQUIRED; private backup retained')
        raise UpdateError('MANUAL_RECOVERY_REQUIRED; private backup retained') from e


def handle_signal(_signum,_frame):raise UpdateError('Update interrupted')


def main():
    os.umask(0o077)
    parser=argparse.ArgumentParser(description=__doc__);sub=parser.add_subparsers(dest='action',required=True)
    check=sub.add_parser('check');check.add_argument('--current',required=True)
    apply=sub.add_parser('apply');apply.add_argument('--run-id',required=True);apply.add_argument('--offline-dir',type=pathlib.Path);apply.add_argument('--version')
    rollback=sub.add_parser('rollback');rollback.add_argument('--run-id',required=True);rollback.add_argument('--backup',required=True)
    args=parser.parse_args();rt=Runtime()
    if args.action=='check':
        try:
            rt.check_layout();rt.unit_checks();rt.env_checks(rt.running_pid());require(missing(rt.marker),'An interrupted update needs manual recovery');require(rt.version()==args.current,'Installed version mismatch');node_inventory(rt.db)
            rel=discover(args.current); print(json.dumps({'channel':'life-stable','currentVersion':args.current,'latestVersion':rel[0] if rel else args.current,'updateAvailable':bool(rel),'supported':True,'status':'available' if rel else 'up-to-date'}));return
        except (UpdateError,OSError,ValueError,sqlite3.Error):
            print(json.dumps({'channel':'manual','currentVersion':args.current,'latestVersion':'','updateAvailable':False,'supported':False,'status':'unsupported','reason':'Life update check unavailable or unsupported installation. Use verified offline maintenance.'}));return
    require(re.fullmatch(r'[0-9]{1,20}',args.run_id),'Invalid run ID')
    signal.signal(signal.SIGTERM,handle_signal);signal.signal(signal.SIGINT,handle_signal)
    rt.check_layout(True);private_dir(rt.rootback)
    fd=os.open(rt.lock,os.O_CREAT|os.O_RDWR|os.O_NOFOLLOW,0o600)
    try:
        require(os.fstat(fd).st_uid==0 and stat.S_ISREG(os.fstat(fd).st_mode) and not os.fstat(fd).st_mode&0o077,'Unsafe lock file');fcntl.flock(fd,fcntl.LOCK_EX|fcntl.LOCK_NB)
        if args.action=='rollback':
            require(re.fullmatch(r'[A-Za-z0-9_-]+',args.backup),'Invalid backup name');rollback_transaction(rt,rt.rootback/args.backup,args.run_id);return
        rt.set_status(args.run_id,'pending','Verifying signed stable Life release')
        try:
            old=rt.preflight();require(missing(rt.marker),'An interrupted update needs manual recovery')
            with tempfile.TemporaryDirectory(prefix='.life-package-',dir=rt.rootback) as tmp:
                base=pathlib.Path(tmp);stage=base/'stage';stage.mkdir(mode=0o700)
                if args.offline_dir:
                    require(bool(args.version),'Offline package requires version');target=args.version
                    # Copy to private stage first (prevents changing bytes after verification).
                    for n in names(target):
                        p=args.offline_dir/n;safe_regular(p);size=p.stat().st_size;require(0<size<=(MAX_ARCHIVE if n==names(target)[0] else 4096),'Invalid offline package size');shutil.copyfile(p,base/n)
                else:
                    require(bool(args.version),'Select the exact verified stable release version');version(args.version)
                    release=discover(old['version']);require(release is not None,'No newer Life Panel release available');target,assets=release
                    require(target==args.version,'Stable release changed since selection; check again')
                    for n,url in assets.items():transfer(url,MAX_ARCHIVE if n==names(target)[0] else 4096,base/n,asset_redirect)
                a,h,s=(base/n for n in names(target));verify_package(a,h,s,target,old['version'],stage)
                update_transaction(rt,stage,target,args.run_id)
        except BaseException as e:
            # If no transaction has written its own terminal state, report validation failure.
            with contextlib.suppress(Exception):
                status=decode_json(rt.status.read_bytes())
                if status.get('runId')==args.run_id and status.get('state')=='pending':rt.set_status(args.run_id,'failed','Release verification or preflight failed; update not applied')
            raise
    finally:os.close(fd)

if __name__=='__main__':
    try:main()
    except (UpdateError,OSError,sqlite3.Error,ValueError,KeyError,TypeError) as e:
        print(str(e) if isinstance(e,UpdateError) else 'Life Panel maintenance failed; inspect private backup and service status',file=sys.stderr)
        sys.exit(1)
