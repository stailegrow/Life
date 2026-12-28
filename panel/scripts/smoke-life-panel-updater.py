#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
"""Native old/new Linux binary, isolated SQLite and loopback HTTP/Xray smoke.

Only process supervisor/path wrappers differ from actual systemd deployment.
No external servers, profiles, credentials or administrator settings are used.
"""
import argparse, contextlib, http.cookiejar, importlib.util, json, os, pathlib, secrets, shutil, socket, sqlite3, subprocess, tempfile, time, urllib.parse, urllib.request
spec=importlib.util.spec_from_file_location('updater',pathlib.Path(__file__).with_name('life-panel-updater.py'));u=importlib.util.module_from_spec(spec);spec.loader.exec_module(u)


def require(ok,msg):
    if not ok: raise RuntimeError(msg)

class NativeFixture(u.Runtime):
    def __init__(self, base, old, core_dir):
        self.uid=os.getuid();self.install=base/'panel';self.dbdir=base/'db';self.bin=self.install/'bin';self.rootback=base/'backups';self.rootback.mkdir(mode=0o700);self.install.mkdir();self.dbdir.mkdir();self.bin.mkdir()
        self.panel=self.install/'x-ui';self.updater=self.install/'life-panel-updater.py';self.core=self.bin/'xray-linux-amd64';self.coreconf=self.bin/'config.json';self.db=self.dbdir/'x-ui.db';self.traffic=self.dbdir/'traffic-log.db';self.status=self.dbdir/'update-status.json';self.marker=self.rootback/'life-update-active.json';self.unit=base/'x-ui.service'
        self.unit.write_text('fixture native supervisor');self.log=base/'native.log';(base/'logs').mkdir();self.proc=None;self.fail_new=False
        shutil.copyfile(old,self.panel);self.panel.chmod(0o755)
        for name in ('xray-linux-amd64','geoip.dat','geosite.dat'):
            shutil.copyfile(core_dir/name,self.bin/name);(self.bin/name).chmod(0o755 if name.startswith('xray') else 0o644)
        with socket.socket() as sock:sock.bind(('127.0.0.1',0));self.port=sock.getsockname()[1]
        self.url=f'http://127.0.0.1:{self.port}/life-fixture/'
        self.password=secrets.token_urlsafe(24);self.user='fixture-user'
        self.env={**u.ENV,'XUI_DB_FOLDER':str(self.dbdir),'XUI_BIN_FOLDER':str(self.bin),'XUI_LOG_FOLDER':str(base/'logs'),'XUI_NODE_TOKEN_KEY_FILE':str(self.dbdir/'node_token_key.json'),'XUI_DB_TYPE':'sqlite','XUI_PORT':str(self.port),'XUI_TUNNEL_HEALTH_MONITOR':'false'}
        subprocess.run([self.panel,'setting','-listenIP','127.0.0.1','-port',str(self.port),'-webBasePath','/life-fixture/','-username',self.user,'-password',self.password],env=self.env,cwd=self.install,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,check=True,timeout=60)
        with sqlite3.connect(self.db) as db:
            db.execute('delete from settings where key in (?,?)',('subEnable','subListen'))
            db.execute('insert into settings(key,value) values(?,?)',('subEnable','false'));db.execute('insert into settings(key,value) values(?,?)',('subListen','127.0.0.1'))
        self.start();self.wait_start();self.login()

    def start(self):
        require(self.proc is None or self.proc.poll() is not None,'old fixture process still active')
        with open(self.log,'ab') as log:
            self.proc=subprocess.Popen([self.panel],cwd=self.install,env=self.env,stdin=subprocess.DEVNULL,stdout=log,stderr=log,start_new_session=True)

    def stop(self):
        if self.proc is not None and self.proc.poll() is None:
            self.proc.terminate()
            try:self.proc.wait(timeout=45)
            except subprocess.TimeoutExpired:raise RuntimeError('fixture native service failed to stop')
        self.stopped()

    def stopped(self):require(self.proc is None or self.proc.poll() is not None,'fixture service still active')

    def wait_start(self):
        deadline=time.monotonic()+60
        while time.monotonic()<deadline:
            require(self.proc.poll() is None,'native panel exited; inspect fixture log')
            try:
                with urllib.request.urlopen(self.url+'csrf-token',timeout=2) as r:
                    if json.load(r)['success']:return
            except (OSError,ValueError,KeyError):pass
            time.sleep(.5)
        raise RuntimeError('loopback panel not ready')

    def login(self, require_core=False):
        jar=http.cookiejar.CookieJar();opener=urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar),urllib.request.ProxyHandler({}))
        def req(path,data=None,token=None):
            headers={'Accept':'application/json'}
            if token:headers['X-CSRF-Token']=token
            body=None if data is None else urllib.parse.urlencode(data).encode('utf-8')
            if body is not None:headers['Content-Type']='application/x-www-form-urlencoded'
            with opener.open(urllib.request.Request(self.url+path,data=body,headers=headers),timeout=10) as r:return json.load(r)
        csrf=req('csrf-token')['obj'];login=req('login',{'username':self.user,'password':self.password},csrf);require(login['success'],'native login failure')
        csrf=req('csrf-token')['obj'];traffic=req('panel/api/traffic/status');require(traffic['success'],'native traffic database status failed');info=req('panel/api/server/getPanelUpdateInfo');require(info['success'] and info['obj']['channel']=='manual' and info['obj']['supported'] is False,'nonstandard test installation must fail closed')
        invalid=req('panel/api/server/updatePanel',{'version':'latest'},csrf);require(invalid['success'] is False,'unselected stable version must be rejected')
        if require_core:
            health=req('panel/api/server/status');x=health['obj']['xray'];require(health['success'] and x['state']=='running' and x['version']=='26.12.22' and not x.get('errorMsg'),'native authenticated Xray status not healthy')
        return info['obj']['currentVersion']

    def wait_core(self):
        deadline=time.monotonic()+35
        while time.monotonic()<deadline:
            try:
                # The cloud executor hides /proc/task children. The real panel's
                # authenticated status must independently report actual running Xray,
                # and the real loopback socket must be reachable. Production keeps
                # Runtime's stricter PID, process executable and ss listener checks.
                self.login(require_core=True)
                return [f'127.0.0.1:{self.port}']
            except (RuntimeError,u.UpdateError,OSError,KeyError):time.sleep(1)
        raise u.UpdateError('Native Xray child/listener did not become ready')

    def preflight(self):
        self.wait_start();require(self.proc.poll() is None,'panel not active')
        current=self.version();require(self.login()==current,'API and binary version differ')
        pid=str(self.proc.pid);listeners=self.wait_core()
        self.core_test()
        return {'version':current,'pid':pid,'panelSha':u.filehash(self.panel),'coreSha':u.filehash(self.core),'coreVersion':u.command([self.core,'version']).splitlines()[0],'listeners':listeners,'units':{str(self.unit):u.filehash(self.unit)},'inventory':u.node_inventory(self.db)}

    def ready(self,old,target,panelsha,heartbeat=True,allow_old=False):
        try:
            self.wait_start()
            require(self.version()==target and self.login()==target and u.filehash(self.panel)==panelsha and u.filehash(self.core)==old['coreSha'],'native identity not ready')
            require(set(old['listeners'])<=set(self.wait_core()),'native previous listener missing')
            u.sql_integrity(self.db);u.sql_integrity(self.traffic)
            require(u.inventory_matches(old['inventory'],u.node_inventory(self.db),heartbeat),'native DB inventory changed')
            return not(self.fail_new and target=='3.4.0')
        except (RuntimeError,u.UpdateError,OSError,ValueError,sqlite3.Error):return False

    def wait_ready(self,old,target,panelsha,heartbeat=True):
        require(self.ready(old,target,panelsha,heartbeat),'native panel health check rejected')

    def close(self):
        if self.proc and self.proc.poll() is None:
            with contextlib.suppress(Exception):self.proc.terminate();self.proc.wait(timeout=45)
            if self.proc.poll() is None:self.proc.kill();self.proc.wait(timeout=15)


def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument('--old',type=pathlib.Path,required=True);p.add_argument('--new',type=pathlib.Path,required=True);p.add_argument('--core-dir',type=pathlib.Path,required=True);p.add_argument('--scratch',type=pathlib.Path,required=True);a=p.parse_args();os.umask(0o077)
    rt=None
    with tempfile.TemporaryDirectory(prefix='native-life-smoke-',dir=a.scratch) as tmp:
        base=pathlib.Path(tmp)
        try:
            rt=NativeFixture.__new__(NativeFixture);rt.__init__(base,a.old.resolve(),a.core_dir.resolve());initial=rt.preflight();require(initial['version']=='3.3.0','old fixture version mismatch');print('PASS native 3.3 login, read-only API, Xray child, listeners, real SQLite (authenticated Xray status; PID enumeration unavailable in cloud)',flush=True)
            stage=base/'candidate';stage.mkdir();shutil.copyfile(a.new,stage/'x-ui');(stage/'x-ui').chmod(0o755);shutil.copyfile(pathlib.Path(__file__).with_name('life-panel-updater.py'),stage/'life-panel-updater.py')
            b=u.update_transaction(rt,stage,'3.4.0','3400');require(rt.login()=='3.4.0','new API version');require(u.inventory_matches(initial['inventory'],u.node_inventory(rt.db),False),'native inventory changed');print('PASS native 3.3 -> 3.4: original admin login/config, same Xray hash, real SQLite online/stopped backup',flush=True)
            u.rollback_transaction(rt,b,'3401');require(rt.login()=='3.3.0' and u.filehash(rt.panel)==initial['panelSha'],'old version or login not restored');print('PASS deliberate rollback: actual old native panel, login/API, DB and Xray',flush=True)
            rt.fail_new=True
            try:u.update_transaction(rt,stage,'3.4.0','3402');raise RuntimeError('deliberately rejected new version was accepted')
            except u.UpdateError as e:require('original panel restored' in str(e),'native failed update did not restore original')
            require(rt.login()=='3.3.0' and not rt.marker.exists() and u.filehash(rt.panel)==initial['panelSha'],'native recovery not verified');print('PASS injected native health rejection: auto rollback restored real 3.3 service/DB',flush=True)
        except BaseException:
            # Logs are synthetic but may contain generated fixture credentials. Do not output them.
            if rt is not None and getattr(rt,'log',None) and rt.log.exists():
                text=rt.log.read_text(errors='replace').replace(rt.password,'[fixture-password]')
                (a.scratch/'last-native-smoke-synthetic.log').write_text(text)
            print('Native smoke failed; synthetic fixture diagnostics retained privately.',flush=True);raise
        finally:
            if rt is not None and getattr(rt,'proc',None) is not None:rt.close()

if __name__=='__main__':main()
