#!/usr/bin/env python3
"""Isolated preview only. Root-owned config; Unix socket exposes check/update only."""
import concurrent.futures
import datetime
import hashlib
import http.server
import json
import os
from pathlib import Path
import re
import socketserver
import subprocess
import threading
import time
import urllib.request

CONFIG = Path('/etc/anpin-preview-updater.json')
STATE = Path('/var/lib/anpin-preview-updater')
SOCKET = Path('/run/anpin-preview-updater/control.sock')
REPO = 'peterandhelen/anpin'
IMAGE = 'ghcr.io/' + REPO
TAG = re.compile(r'^v(\d+)\.(\d+)\.(\d+)-anpin\.(\d+)$')
lock = threading.Lock()
cache_lock = threading.Lock()
cache = None
cache_at = 0
pool = concurrent.futures.ThreadPoolExecutor(max_workers=1)

def command(*args):
    return subprocess.check_output(args, text=True, stderr=subprocess.STDOUT, timeout=600).strip()

def fetch(url):
    req = urllib.request.Request(url, headers={'User-Agent':'Anpin-Custom-Updater','Accept':'application/vnd.github+json'})
    with urllib.request.urlopen(req, timeout=30) as r:
        return json.load(r)

def latest(force=False):
    global cache, cache_at
    with cache_lock:
        if not force and cache is not None and time.time()-cache_at < 120:
            return cache
        releases = fetch(f'https://api.github.com/repos/{REPO}/releases?per_page=30')
        releases = [r for r in releases if not r.get('draft') and not r.get('prerelease') and TAG.fullmatch(r.get('tag_name','')) and any(a['name']=='release-manifest.json' for a in r.get('assets',[]))]
        if not releases:
            cache = None
            cache_at = time.time()
            return None
        release = max(releases, key=lambda r: tuple(map(int,TAG.fullmatch(r['tag_name']).groups())))
        asset = next(a for a in release['assets'] if a['name']=='release-manifest.json')
        expected=f'https://github.com/{REPO}/releases/download/{release["tag_name"]}/release-manifest.json'
        if asset['browser_download_url'] != expected:
            raise ValueError('invalid manifest URL')
        manifest = fetch(expected)
        if manifest.get('schema')!=1 or manifest.get('image_repository')!=IMAGE or manifest.get('tag')!=release['tag_name'] or manifest.get('isolated_validation')!='passed':
            raise ValueError('invalid or unvalidated manifest')
        if not re.fullmatch(r'sha256:[a-f0-9]{64}',manifest.get('digest','')) or not re.fullmatch(r'[a-f0-9]{40}',manifest.get('source_sha','')):
            raise ValueError('invalid digest or commit')
        cache={'release':release,'manifest':manifest}
        cache_at=time.time()
        return cache

def save(value):
    STATE.mkdir(mode=0o700, parents=True, exist_ok=True)
    temp=STATE/'status.tmp'
    temp.write_text(json.dumps(value))
    os.chmod(temp,0o600)
    temp.replace(STATE/'status.json')

def status():
    try:return json.loads((STATE/'status.json').read_text())
    except FileNotFoundError:return {'state':'idle'}

def phase(state,message,**extra):
    save({'state':state,'message':message,'updated_at':time.time(),**extra})

def config():
    s=CONFIG.stat()
    if s.st_uid!=0 or s.st_mode & 0o022 or CONFIG.is_symlink():raise ValueError('untrusted configuration')
    cfg=json.loads(CONFIG.read_text())
    if cfg.get('isolated_preview_only') is not True:raise ValueError('preview isolation acknowledgement missing')
    network=json.loads(command('docker','network','inspect',cfg['network']))[0]
    if network['Internal'] is not True:raise ValueError('preview network must be internal')
    # Never accept the production-connected standby path.
    if not str(Path(cfg['data_dir']).resolve()).startswith('/opt/sub2api-custom-upgrade/tests/empty/'):
        raise ValueError('only isolated fixture data is supported')
    db=json.loads(command('docker','inspect',cfg['postgres_container']))[0]
    if list(db['NetworkSettings']['Networks']) != [cfg['network']]:raise ValueError('database is not isolated')
    return cfg

def wait_health(ip):
    for _ in range(90):
        try:
            with urllib.request.urlopen(f'http://{ip}:8080/health',timeout=3) as r:
                if json.load(r).get('status')=='ok':return
        except Exception:pass
        time.sleep(2)
    raise RuntimeError('candidate health timeout')

def worker(candidate):
    old_proxy=None
    candidate_name=None
    switched=False
    try:
        cfg=config();m=candidate['manifest'];tag=m['tag'];ref=IMAGE+'@'+m['digest']
        phase('verifying','正在验证定制镜像签名',target=tag)
        identity=f'https://github.com/{REPO}/.github/workflows/anpin-release.yml@refs/tags/{tag}'
        command('/usr/local/bin/cosign','verify','--certificate-identity',identity,'--certificate-oidc-issuer','https://token.actions.githubusercontent.com',ref)
        phase('pulling','正在拉取已验证的定制镜像',target=tag)
        command('docker','pull',ref)
        labels=json.loads(command('docker','image','inspect',ref))[0]['Config'].get('Labels') or {}
        if labels.get('org.opencontainers.image.revision')!=m['source_sha']:raise ValueError('source revision mismatch')
        phase('backing_up','正在备份隔离测试数据库',target=tag)
        backup=STATE/(datetime.datetime.now(datetime.timezone.utc).strftime('%Y%m%dT%H%M%SZ')+'.dump')
        with backup.open('xb') as out:
            subprocess.run(['docker','exec',cfg['postgres_container'],'pg_dump','-U','sub2api','-d','sub2api','-Fc'],stdout=out,stderr=subprocess.PIPE,check=True,timeout=300)
        backup.chmod(0o600)
        proxy=Path(cfg['nginx_config']);old_proxy=proxy.read_text()
        match=re.search(r'proxy_pass http://(10\.254\.170\.\d+):8080;',old_proxy)
        if not match:raise ValueError('unknown active preview upstream')
        active=match.group(1)
        if active not in cfg['candidate_ips']:raise ValueError('active IP is not in configured slots')
        ip=next(i for i in cfg['candidate_ips'] if i!=active and i!='10.254.170.4')
        candidate_name='anpin-preview-slot-'+ip.rsplit('.',1)[1]
        subprocess.run(['docker','rm','-f',candidate_name],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
        phase('starting','正在启动候选版本，检查迁移与健康状态',target=tag)
        command('docker','run','-d','--name',candidate_name,'--restart','unless-stopped','--network',cfg['network'],'--ip',ip,
                '--cpus','2','--memory','3g','--security-opt','no-new-privileges:true','-v',cfg['data_dir']+':/app/data',
                '-v',str(SOCKET.parent)+':/run/anpin-preview-updater',
                '-e','AUTO_SETUP=false','-e','ANPIN_UPDATE_SOCKET='+str(SOCKET),ref)
        wait_health(ip)
        phase('switching','候选健康检查通过，正在切换测试站',target=tag)
        replacement=old_proxy.replace('proxy_pass http://'+active+':8080;','proxy_pass http://'+ip+':8080;')
        proxy.write_text(replacement);switched=True
        command('nginx','-t');command('systemctl','reload','nginx')
        for _ in range(3):wait_health(ip);time.sleep(2)
        phase('succeeded','更新成功，请刷新页面',target=tag,source_sha=m['source_sha'],digest=m['digest'])
    except Exception as exc:
        recovery=''
        if switched:
            try:
                Path(cfg['nginx_config']).write_text(old_proxy)
                command('nginx','-t');command('systemctl','reload','nginx')
            except Exception:
                recovery='；入口恢复失败，需管理员检查'
        # Do not stop a potentially live candidate if upstream recovery failed.
        if candidate_name and not recovery:
            subprocess.run(['docker','stop','--time','30',candidate_name],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
        phase('failed','更新失败，未完成切换或已回切旧入口'+recovery,error=str(exc)[:2000])
    finally:lock.release()

class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self,*args):pass
    def reply(self,code,value):
        body=json.dumps(value).encode();self.send_response(code);self.send_header('Content-Type','application/json');self.send_header('Content-Length',str(len(body)));self.end_headers();self.wfile.write(body)
    def do_GET(self):
        try:
            if self.path=='/status':return self.reply(200,status())
            if self.path not in ('/check','/check?force=true'):return self.reply(404,{'error':'not found'})
            candidate=latest(self.path.endswith('force=true'))
            return self.reply(200,{'candidate':candidate,'deployment':status()})
        except Exception as e:return self.reply(502,{'error':str(e)[:1000]})
    def do_POST(self):
        if self.path!='/update':return self.reply(404,{'error':'not found'})
        if not lock.acquire(blocking=False):return self.reply(409,{'error':'已有更新任务正在执行'})
        try:
            config();candidate=latest(True)
            if not candidate:raise ValueError('仓库尚未发布可安装的定制版本')
            phase('queued','更新任务已提交',target=candidate['manifest']['tag'])
            pool.submit(worker,candidate)
            return self.reply(202,{'state':'queued'})
        except Exception as e:
            lock.release();return self.reply(400,{'error':str(e)[:1000]})

class Server(socketserver.ThreadingMixIn,socketserver.UnixStreamServer):
    daemon_threads=True

if __name__=='__main__':
    STATE.mkdir(mode=0o700,parents=True,exist_ok=True)
    SOCKET.parent.mkdir(mode=0o755,parents=True,exist_ok=True)
    SOCKET.parent.chmod(0o755)
    SOCKET.unlink(missing_ok=True)
    if status().get('state') not in ('idle','succeeded','failed'):
        phase('failed','更新服务曾重启，任务状态未知；请检查实际运行版本后重试')
    server=Server(str(SOCKET),Handler)
    # Access is limited to explicitly mounted trusted admin application containers.
    SOCKET.chmod(0o666)
    server.serve_forever()
