#!/usr/bin/env python3
"""Root-owned blue/green controller. No database restore or arbitrary shell hooks."""
import argparse
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import time
import urllib.request

CONFIG = Path('/etc/anpin-deploy/config.json')
STATE = Path('/var/lib/anpin-deploy')

def run(*args):
    return subprocess.check_output(args, text=True, stderr=subprocess.STDOUT).strip()

def trusted_file(path):
    p = Path(path)
    s = p.stat()
    if s.st_uid != 0 or s.st_mode & (stat.S_IWGRP | stat.S_IWOTH) or p.is_symlink():
        raise ValueError(f'not a root-owned protected regular file: {p}')
    if not stat.S_ISREG(s.st_mode):
        raise ValueError(f'not a regular file: {p}')
    return p

def image_reference(repo, digest):
    if repo != 'ghcr.io/peterandhelen/anpin':
        raise ValueError('only configured GHCR repository accepted')
    if not re.fullmatch(r'sha256:[a-f0-9]{64}', digest):
        raise ValueError('immutable sha256 digest required')
    return repo + '@' + digest

def select_slot(current, slots):
    for name, port in slots.items():
        if current == f'server 127.0.0.1:{port};\n':
            return next(n for n in slots if n != name)
    raise ValueError('active upstream does not match exactly one configured slot; bootstrap manually')

def backup_receipt(path, scope, max_age):
    p = trusted_file(path)
    d = json.loads(p.read_text())
    if d.get('database_scope') != scope or d.get('restore_verified') is not True:
        raise ValueError('backup receipt scope/restore verification missing')
    age = time.time() - float(d['completed_at'])
    if age < 0 or age > max_age:
        raise ValueError('backup receipt expired or in future')
    if not re.fullmatch(r'[a-f0-9]{64}', d.get('sha256', '')):
        raise ValueError('backup checksum missing')
    if not d.get('backup_id'):
        raise ValueError('backup identifier missing')
    return hashlib.sha256(p.read_bytes()).hexdigest()

def health(port, attempts=15):
    for _ in range(attempts):
        try:
            with urllib.request.urlopen(f'http://127.0.0.1:{port}/health', timeout=5) as r:
                if r.status == 200 and json.load(r).get('status') == 'ok':
                    return
        except Exception:
            pass
        time.sleep(2)
    raise RuntimeError(f'health check failed on port {port}')

def atomic_write(path, data):
    p = Path(path)
    temp = p.with_name(p.name + '.anpin-tmp')
    fd = os.open(temp, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    try:
        with os.fdopen(fd, 'w') as f:
            f.write(data)
            f.flush()
            os.fsync(f.fileno())
        os.replace(temp, p)
    finally:
        temp.unlink(missing_ok=True)

def deploy(digest, source_sha, migration_ack):
    if os.geteuid() != 0:
        raise ValueError('must run as root with preinstalled controller/config')
    cfg = json.loads(trusted_file(CONFIG).read_text())
    image = image_reference(cfg['image_repository'], digest)
    if not re.fullmatch(r'[a-f0-9]{40}', source_sha):
        raise ValueError('full source commit required')
    if cfg.get('production_enabled') is not True or not migration_ack:
        raise ValueError('production disabled or explicit migration acknowledgement missing')
    if cfg.get('mixed_version_compatibility_verified') is not True:
        raise ValueError('old/new schema and background-job compatibility must be reviewed first')
    receipt = backup_receipt(cfg['backup_receipt'], cfg['database_scope'], min(int(cfg['backup_max_age_seconds']), 86400))
    slots = cfg['slots']
    if set(slots) != {'blue', 'green'} or len(set(slots.values())) != 2:
        raise ValueError('exactly two distinct blue/green ports required')
    if any(type(p) is not int or not 1024 <= p <= 65535 for p in slots.values()):
        raise ValueError('invalid slot ports')
    app_cfg = trusted_file(cfg['app_config'])
    upstream = trusted_file(cfg['nginx_upstream_file'])
    previous = upstream.read_text()
    slot = select_slot(previous, slots)
    active_port = next(p for p in slots.values() if previous == f'server 127.0.0.1:{p};\n')
    name = 'anpin-' + slot
    # Defense in depth: verify on the host too; cert identity is fixed by root config.
    run('/usr/local/bin/cosign', 'verify', '--certificate-identity-regexp', cfg['signing_identity_regexp'],
        '--certificate-oidc-issuer', 'https://token.actions.githubusercontent.com', image)
    run('docker', 'pull', image)
    labels = json.loads(run('docker', 'image', 'inspect', image))[0]['Config'].get('Labels') or {}
    if labels.get('org.opencontainers.image.revision') != source_sha:
        raise ValueError('image source revision mismatch')
    # No mutation until all trust, backup and compatibility checks passed.
    health(active_port, attempts=3)
    subprocess.run(['docker', 'rm', '-f', name], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    STATE.mkdir(mode=0o700, parents=True, exist_ok=True)
    data = STATE / slot
    data.mkdir(mode=0o700, exist_ok=True)
    atomic_write(data / 'config.yaml', app_cfg.read_text())
    (data / '.installed').touch(mode=0o600)
    switched = False
    try:
        run('docker', 'run', '-d', '--name', name, '--restart', 'unless-stopped', '--cpus', '2', '--memory', '3g',
            '--security-opt', 'no-new-privileges:true', '--network', cfg['docker_network'],
            '-p', f'127.0.0.1:{slots[slot]}:8080', '-v', f'{data}:/app/data',
            '-e', 'AUTO_SETUP=false', image)
        health(slots[slot], attempts=60)
        atomic_write(upstream, f'server 127.0.0.1:{slots[slot]};\n')
        switched = True
        run('nginx', '-t')
        run('systemctl', 'reload', 'nginx')
        # Keep old application alive for rollback and existing streams.
        for _ in range(3):
            health(slots[slot], attempts=3)
            time.sleep(5)
        public_url = cfg['public_health_url']
        if not public_url.startswith('https://'):
            raise ValueError('public health URL must use HTTPS')
        with urllib.request.urlopen(public_url, timeout=15) as r:
            if r.status != 200 or json.load(r).get('status') != 'ok':
                raise RuntimeError('public health check failed')
        record = {'digest': digest, 'source_sha': source_sha, 'active_slot': slot,
                  'previous_upstream': previous, 'backup_receipt_sha256': receipt, 'deployed_at': time.time()}
        atomic_write(STATE / 'last-deployment.json', json.dumps(record, indent=2) + '\n')
        print(json.dumps(record))
    except Exception:
        if switched:
            # If restoration fails, surface it and leave both apps available for operator recovery.
            atomic_write(upstream, previous)
            run('nginx', '-t')
            run('systemctl', 'reload', 'nginx')
        subprocess.run(['docker', 'stop', '--time', '60', name], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        raise

if __name__ == '__main__':
    p = argparse.ArgumentParser()
    p.add_argument('--digest', required=True)
    p.add_argument('--source-sha', required=True)
    p.add_argument('--ack-migrations', action='store_true')
    args = p.parse_args()
    STATE.mkdir(mode=0o700, parents=True, exist_ok=True)
    with open(STATE / 'deploy.lock', 'a') as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        deploy(args.digest, args.source_sha, args.ack_migrations)
