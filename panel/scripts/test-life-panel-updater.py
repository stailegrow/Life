#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
"""Isolated fixture tests. No systemd, production databases or server network."""
import base64, hashlib, importlib.util, io,json,os,pathlib,shutil,sqlite3,subprocess,tarfile,tempfile,unittest
from unittest import mock
spec=importlib.util.spec_from_file_location('updater',pathlib.Path(__file__).with_name('life-panel-updater.py'));u=importlib.util.module_from_spec(spec);spec.loader.exec_module(u)


def run(*argv):return subprocess.check_output([str(a) for a in argv],stderr=subprocess.DEVNULL)

def fixture_elf(path,v):
    src=path.with_suffix('.c');src.write_text(f'#include <stdio.h>\nint main(void){{puts("{v}"); return 0;}}\n');run('cc','-Os','-o',path,src);src.unlink()


def create_db(p,main=True):
    db=sqlite3.connect(p);db.execute('pragma journal_mode=wal');db.execute('pragma wal_autocheckpoint=0')
    if main:
        db.executescript('create table inbounds(id integer primary key,protocol text,enable integer);insert into inbounds values(1,"vless",1);create table clients(id integer primary key,email text);insert into clients values(1,"synthetic-user");create table users(id integer primary key);insert into users values(1);create table nodes(id integer primary key,name text,panel_version text,config_dirty integer,status text,last_heartbeat integer);')
    else:db.executescript('create table traffic(counter integer);insert into traffic values(10);')
    db.commit();return db


class FakeRuntime(u.Runtime):
    def __init__(self, base):
        self.uid=os.getuid();self.install=base/'panel';self.dbdir=base/'db';self.bin=self.install/'bin';self.rootback=base/'backups';self.rootback.mkdir(mode=0o700);self.install.mkdir();self.dbdir.mkdir();self.bin.mkdir()
        self.panel=self.install/'x-ui';self.updater=self.install/'life-panel-updater.py';self.core=self.bin/'xray-linux-amd64';self.coreconf=self.bin/'config.json';self.db=self.dbdir/'x-ui.db';self.traffic=self.dbdir/'traffic-log.db';self.status=self.dbdir/'update-status.json';self.marker=self.rootback/'life-update-active.json';self.unit=base/'x-ui.service'
        self.core.write_bytes(b'old-xray');self.coreconf.write_text('{}');self.unit.write_text('fixture unit');(self.bin/'geoip.dat').write_bytes(b'fixtures');(self.dbdir/'state.key').write_bytes(b'private fixture token')
        fixture_elf(self.panel,'3.3.0');os.chmod(self.panel,0o755);self.dbs=[create_db(self.db),create_db(self.traffic,False)];self.active=True;self.pid=1;self.fail_new=False;self.start_calls=0
    def version(self):return run(self.panel,'-v').decode().strip()
    def preflight(self):
        if not self.active:raise u.UpdateError('fixture inactive')
        return {'version':self.version(),'pid':str(self.pid),'panelSha':u.filehash(self.panel),'coreSha':u.filehash(self.core),'coreVersion':'Xray fixture','listeners':['127.0.0.1:12345'],'units':{str(self.unit):u.filehash(self.unit)},'inventory':u.node_inventory(self.db)}
    def stop(self):
        for d in self.dbs:d.close()
        self.dbs=[];self.active=False
    def stopped(self):u.require(not self.active,'not stopped')
    def start(self):
        self.active=True;self.pid+=1;self.start_calls+=1
        if self.fail_new and self.version()=='3.4.0':
            with sqlite3.connect(self.db) as c:c.execute('delete from clients');c.execute('create table bad_migration(n integer)');c.execute('insert into bad_migration values(1)')
            (self.dbdir/'new-token.key').write_bytes(b'new')
            (self.bin/'unexpected').write_bytes(b'extra')
    def core_test(self):pass
    def wait_ready(self,old,target,panelsha,heartbeat=True):
        u.require(self.active and self.version()==target and u.filehash(self.panel)==panelsha and u.filehash(self.core)==old['coreSha'],'fixture identity not ready')
        u.require(u.inventory_matches(old['inventory'],u.node_inventory(self.db),heartbeat),'fixture data validation failed')
        u.sql_integrity(self.db);u.sql_integrity(self.traffic)
    def ready(self,*args,**kwargs):return False
    def space(self,package_size):pass


class Tests(unittest.TestCase):
  def setUp(self):self.tmp=tempfile.TemporaryDirectory();self.base=pathlib.Path(self.tmp.name)
  def tearDown(self):self.tmp.cleanup()
  def release(self,v,**kwargs):
    return {'tag_name':'panel-v'+v,'draft':False,'prerelease':False,'assets':[{'name':n,'state':'uploaded','size':500,'browser_download_url':u.exact_asset(v,n)} for n in u.names(v)],**kwargs}
  def test_feed_exact_and_numeric(self):
    releases=[self.release('3.4.0'),self.release('3.10.0'),{'tag_name':'windows-v99.0.0'},self.release('99.0.0',draft=True),self.release('90.0.0',prerelease=True)]
    self.assertEqual(u.select_release(releases,'3.3.0')[0],'3.10.0');self.assertIsNone(u.select_release(releases,'3.10.0'))
  def test_feed_incomplete_and_duplicate_fail(self):
    with self.assertRaises(u.UpdateError):u.select_release([self.release('3.4.0'),self.release('3.9.9',assets=[])],'3.3.0')
    with self.assertRaises(u.UpdateError):u.select_release([self.release('3.4.0'),self.release('3.4.0')],'3.3.0')
    bad=self.release('3.4.0');bad['assets'][0]['browser_download_url']='https://evil.invalid/'+bad['assets'][0]['name']
    with self.assertRaises(u.UpdateError):u.select_release([bad],'3.3.0')
  def test_bounded_paginated_feed(self):
    page1=[{'tag_name':f'windows-v4.0.{i}'} for i in range(100)];page2=[self.release('3.4.0')]
    with mock.patch.object(u,'transfer',side_effect=[json.dumps(page1).encode(),json.dumps(page2).encode()]) as transfer:
        self.assertEqual(u.discover('3.3.0')[0],'3.4.0');self.assertEqual(transfer.call_count,2)
    with mock.patch.object(u,'transfer',return_value=json.dumps(page1).encode()):
        with self.assertRaises(u.UpdateError):u.discover('3.3.0')
  def test_unsafe_redirects(self):
    self.assertTrue(u.asset_redirect('https://release-assets.githubusercontent.com/abc?token=test'));self.assertFalse(u.asset_redirect('https://release-assets.githubusercontent.com.evil.invalid/x'));self.assertFalse(u.asset_redirect('http://release-assets.githubusercontent.com/x'));self.assertFalse(u.asset_redirect('https://a@objects.githubusercontent.com/x'))
  def package(self,extra=None,wrong_product=False,wrong_arch=False):
    p=self.base/'x-ui';fixture_elf(p,'3.4.0');s=b'#!/usr/bin/env python3\n';data=p.read_bytes();m={'schema':1,'product':u.PRODUCT,'version':'3.4.0','architecture':'arm64' if wrong_arch else 'amd64','platform':'linux','files':{k:{'size':len(v),'sha256':hashlib.sha256(v).hexdigest()} for k,v in {'x-ui':data,'life-panel-updater.py':s}.items()}}
    name,hname,sname=u.names('3.4.0');archive=self.base/name;sha=self.base/hname;sig=self.base/sname
    with tarfile.open(archive,'w:gz') as t:
      for n,b in [('manifest.json',json.dumps(m).encode()),('x-ui',data),('life-panel-updater.py',s)]+([extra] if extra else []):
        i=tarfile.TarInfo(n);i.size=len(b);t.addfile(i,io.BytesIO(b))
    digest=u.filehash(archive);sha.write_text(digest+'  '+name+'\n');key=self.base/'ephemeral-test-key.pem';public=self.base/'ephemeral-test-pub.der';msg=self.base/'message'
    run('openssl','genpkey','-algorithm','ed25519','-out',key);run('openssl','pkey','-in',key,'-pubout','-outform','DER','-out',public)
    msg.write_text(f'LifeVPN-update-v1\n{"lifevpn-windows" if wrong_product else u.PRODUCT}\n3.4.0\n{digest}\n');run('openssl','pkeyutl','-sign','-inkey',key,'-rawin','-in',msg,'-out',sig)
    pin=base64.b64encode(public.read_bytes()[-32:]).decode();stage=self.base/'staging';stage.mkdir();return archive,sha,sig,pin,stage
  def verify(self,args,current='3.3.0',production=False):
    a,h,s,pin,stage=args;return u.verify_package(a,h,s,'3.4.0',current,stage,pin=u.PIN if production else pin)
  def test_signed_package(self):self.assertRegex(self.verify(self.package()),r'^[0-9a-f]{64}$')
  def test_wrong_signer(self):
    with self.assertRaises(u.UpdateError):self.verify(self.package(),production=True)
  def test_wrong_product_signature(self):
    with self.assertRaises(u.UpdateError):self.verify(self.package(wrong_product=True))
  def test_wrong_arch_manifest(self):
    with self.assertRaises(u.UpdateError):self.verify(self.package(wrong_arch=True))
  def test_signed_path_traversal(self):
    with self.assertRaises(u.UpdateError):self.verify(self.package(extra=('../escaped',b'oops')))
    self.assertFalse((self.base/'escaped').exists())
  def test_signed_duplicate_file(self):
    with self.assertRaises(u.UpdateError):self.verify(self.package(extra=('x-ui',b'oops')))
  def test_corrupt_package(self):
    args=self.package();args[0].write_bytes(args[0].read_bytes()+b'x')
    with self.assertRaises(u.UpdateError):self.verify(args)
  def test_unsigned_package(self):
    args=self.package();args[2].write_bytes(b'')
    with self.assertRaises(u.UpdateError):self.verify(args)
  def test_equal_older_rejected(self):
    with self.assertRaises(u.UpdateError):self.verify(self.package(),current='3.4.1')
  def stage(self):
    s=self.base/'stage';s.mkdir();fixture_elf(s/'x-ui','3.4.0');(s/'life-panel-updater.py').write_bytes(b'fake updater');return s
  def test_upgrade_330_success_and_manual_rollback(self):
    rt=FakeRuntime(self.base);stage=self.stage();old=u.filehash(rt.panel);olddata=u.node_inventory(rt.db);self.assertTrue(pathlib.Path(str(rt.db)+'-wal').exists());b=u.update_transaction(rt,stage,'3.4.0','100');self.assertEqual(rt.version(),'3.4.0');self.assertEqual(olddata,u.node_inventory(rt.db));self.assertEqual(u.filehash(rt.core),hashlib.sha256(b'old-xray').hexdigest());self.assertEqual(json.loads(rt.status.read_text())['state'],'success');self.assertTrue((b/'x-ui.db.online-backup').exists());self.assertTrue((b/'traffic-log.db.online-backup').exists());self.assertFalse(rt.marker.exists());self.assertEqual(b.stat().st_mode&0o777,0o700)
    u.rollback_transaction(rt,b,'101');self.assertEqual(rt.version(),'3.3.0');self.assertEqual(old,u.filehash(rt.panel));self.assertFalse(rt.updater.exists());self.assertEqual(olddata,u.node_inventory(rt.db));self.assertEqual(len(list(rt.rootback.iterdir())),2)
  def test_failed_health_restores_full_db_and_executables(self):
    rt=FakeRuntime(self.base);stage=self.stage();old=u.filehash(rt.panel);olddata=u.node_inventory(rt.db);rt.fail_new=True
    with self.assertRaisesRegex(u.UpdateError,'original panel restored'):u.update_transaction(rt,stage,'3.4.0','102')
    self.assertEqual(u.filehash(rt.panel),old);self.assertEqual(u.node_inventory(rt.db),olddata);self.assertFalse(rt.updater.exists());self.assertFalse((rt.dbdir/'new-token.key').exists());self.assertFalse((rt.bin/'unexpected').exists());self.assertEqual((rt.dbdir/'state.key').read_bytes(),b'private fixture token');self.assertEqual((rt.bin/'geoip.dat').read_bytes(),b'fixtures');self.assertEqual(json.loads(rt.status.read_text())['state'],'failed');self.assertFalse(rt.marker.exists())
  def test_corrupt_backup_rejected_before_restore(self):
    rt=FakeRuntime(self.base);b=u.update_transaction(rt,self.stage(),'3.4.0','103');m=json.loads((b/'manifest.json').read_text());(b/m['entries']['panel']['blob']).write_bytes(b'bad')
    with self.assertRaises(u.UpdateError):u.rollback_transaction(rt,b,'104')
    self.assertEqual(rt.version(),'3.4.0');self.assertTrue(rt.active)
  def test_interrupted_transaction_rejected(self):
    rt=FakeRuntime(self.base);rt.marker.write_text('{}')
    with self.assertRaises(u.UpdateError):u.update_transaction(rt,self.stage(),'3.4.0','105')
    self.assertEqual(rt.version(),'3.3.0');self.assertTrue(rt.active)
  def test_fresh_no_existing_panel_refused(self):
    rt=FakeRuntime(self.base);rt.stop();rt.panel.unlink()
    with self.assertRaises(u.UpdateError):u.update_transaction(rt,self.stage(),'3.4.0','106')
    self.assertFalse(rt.panel.exists())
  def test_equal_counts_modified_identity_detected(self):
    rt=FakeRuntime(self.base);old=u.node_inventory(rt.db)
    with sqlite3.connect(rt.db) as d:d.execute('update clients set email="other-fixture" where id=1')
    self.assertFalse(u.inventory_matches(old,u.node_inventory(rt.db),False));rt.stop()
  def test_missing_optional_traffic_backup(self):
    rt=FakeRuntime(self.base);rt.dbs[1].close();rt.dbs=rt.dbs[:1];rt.traffic.unlink()
    b=u.new_backup(rt,'optional-fixture');u.prepare_online(rt,b);self.assertTrue((b/'x-ui.db.online-backup').exists());self.assertFalse((b/'traffic-log.db.online-backup').exists());rt.stop()
  def test_tuic_rejected_before_stop(self):
    rt=FakeRuntime(self.base)
    with sqlite3.connect(rt.db) as d:d.execute('insert into inbounds values(2,"tuic",1)')
    with self.assertRaises(u.UpdateError):u.update_transaction(rt,self.stage(),'3.4.0','107')
    self.assertTrue(rt.active)

if __name__=='__main__':unittest.main(verbosity=2)
