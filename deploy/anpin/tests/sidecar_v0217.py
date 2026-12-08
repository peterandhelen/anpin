import json
import os
import pathlib
import shlex
import subprocess
import sys
import time
import urllib.error
import urllib.request

BASE = pathlib.Path(__file__).resolve().parent
IMAGE = os.environ.get("ANPIN_TEST_IMAGE", "sub2api:0.2.27-anpin.1")
PREFIX = "anpin-delivery-ci"
SUBNETS = {"empty": "10.254.180.0/28", "snapshot": "10.254.181.0/28"}
IPS = {"empty": "10.254.180.4", "snapshot": "10.254.181.4"}
PORTS = {"empty": 38817, "snapshot": 38818}
DUMP = pathlib.Path(os.environ.get("ANPIN_TEST_DUMP", "/nonexistent/snapshot.dump"))


def docker(*args, check=True):
    command = shlex.join(["docker", *args])
    result = subprocess.run(["docker", *args], capture_output=True, text=True)
    if check and result.returncode:
        raise RuntimeError(result.stderr or result.stdout)
    return result.stdout


def sql(pg, query):
    return docker("exec", pg, "psql", "-U", "sub2api", "-d", "sub2api", "-v", "ON_ERROR_STOP=1", "-Atc", query)


def request(mode, path):
    url = f"http://{IPS[mode]}:8080{path}"
    try:
        with urllib.request.urlopen(url, timeout=10) as response:
            return response.status, response.read().decode()
    except urllib.error.HTTPError as exc:
        return exc.code, exc.read().decode()


def wait_pg(pg):
    for _ in range(60):
        try:
            sql(pg, "SELECT 1")
            return
        except Exception:
            time.sleep(1)
    raise RuntimeError("isolated PostgreSQL readiness timeout")


def wait_app(mode, app):
    for _ in range(120):
        try:
            status, body = request(mode, "/health")
            if status == 200 and json.loads(body).get("status") == "ok":
                return status, body
        except Exception:
            pass
        if docker("inspect", app, "--format", "{{.State.Running}}", check=False).strip() != "true":
            break
        time.sleep(1)
    raise RuntimeError(docker("logs", app, check=False)[-12000:])


def cleanup(mode):
    network = f"{PREFIX}-{mode}"
    for suffix in ("easypay-mock", "app", "redis", "pg"):
        docker("rm", "-f", "-v", f"{network}-{suffix}", check=False)
    docker("network", "rm", network, check=False)


def run(mode):
    network = f"{PREFIX}-{mode}"
    pg = f"{network}-pg"
    redis = f"{network}-redis"
    app = f"{network}-app"
    output = BASE / mode
    data = output / "data"
    output.mkdir(parents=True, exist_ok=True)
    data.mkdir(parents=True, exist_ok=True)
    cleanup(mode)
    docker("network", "create", "--internal", "--subnet", SUBNETS[mode], network)
    docker("run", "-d", "--name", pg, "--network", network, "--cpus", "1", "--memory", "2g", "-e", "POSTGRES_USER=sub2api", "-e", "POSTGRES_PASSWORD=sidecar-only-password", "-e", "POSTGRES_DB=sub2api", "postgres:18-alpine")
    docker("run", "-d", "--name", redis, "--network", network, "--cpus", "0.5", "--memory", "256m", "redis:7-alpine")
    wait_pg(pg)
    before = []
    if mode == "snapshot":
        if not DUMP.is_file():
            raise RuntimeError(f"missing existing dump: {DUMP}")
        docker("cp", str(DUMP), f"{pg}:/tmp/live.dump")
        listing = docker("exec", pg, "pg_restore", "-l", "/tmp/live.dump")
        (output / "restore-list.txt").write_text(listing)
        excluded = {"ops_system_logs", "ops_error_logs", "audit_logs"}
        business_listing = "\n".join(
            line
            for line in listing.splitlines()
            if not (
                " TABLE DATA public " in line
                and any(f" TABLE DATA public {table} " in line for table in excluded)
            )
        ) + "\n"
        (output / "restore-business-list.txt").write_text(business_listing)
        docker("cp", str(output / "restore-business-list.txt"), f"{pg}:/tmp/restore-business-list.txt")
        docker("exec", pg, "pg_restore", "-U", "sub2api", "-d", "sub2api", "--no-owner", "--no-privileges", "--exit-on-error", "-L", "/tmp/restore-business-list.txt", "/tmp/live.dump")
        before = sql(pg, "SELECT filename||'|'||checksum FROM schema_migrations ORDER BY filename").splitlines()
        tables = set(sql(pg, "SELECT tablename FROM pg_tables WHERE schemaname='public'").splitlines())
        if "accounts" in tables:
            sql(pg, "UPDATE accounts SET status='disabled'")
        if "payment_provider_instances" in tables:
            sql(pg, "UPDATE payment_provider_instances SET enabled=false")
    config = f"""server:\n  host: 0.0.0.0\n  port: 8080\n  mode: release\ndatabase:\n  host: {pg}\n  port: 5432\n  user: sub2api\n  password: sidecar-only-password\n  dbname: sub2api\n  sslmode: disable\n  max_open_conns: 5\n  max_idle_conns: 2\nredis:\n  host: {redis}\n  port: 6379\n  password: \"\"\n  db: 0\njwt:\n  secret: sidecar-only-jwt-secret-32-bytes-minimum-20261018\n  expire_hour: 24\ntimezone: Asia/Shanghai\n"""
    (data / "config.yaml").write_text(config)
    (data / ".installed").write_text("isolated package test")
    docker("run", "-d", "--name", app, "--network", network, "--ip", IPS[mode], "--cpus", "2", "--memory", "3g", "-p", f"127.0.0.1:{PORTS[mode]}:8080", "-v", f"{data}:/app/data", "-e", "AUTO_SETUP=false", IMAGE)
    health = wait_app(mode, app)
    after = sql(pg, "SELECT filename||'|'||checksum FROM schema_migrations ORDER BY filename").splitlines()
    if before and not set(before).issubset(after):
        raise AssertionError("historical migration ledger changed")
    result = {
        "mode": mode,
        "image_id": docker("inspect", app, "--format", "{{.Image}}").strip(),
        "network": docker("inspect", app, "--format", "{{.HostConfig.NetworkMode}}").strip(),
        "restart_count": int(docker("inspect", app, "--format", "{{.RestartCount}}").strip()),
        "health": health,
        "setup": request(mode, "/setup/status"),
        "root": request(mode, "/"),
        "membership_unauthenticated": request(mode, "/api/v1/user/membership/my-info"),
        "ledger_before_count": len(before),
        "ledger_after_count": len(after),
    }
    (output / "app.log").write_text(docker("logs", app, check=False))
    (output / "ledger-before.txt").write_text("\n".join(before) + "\n")
    (output / "ledger-after.txt").write_text("\n".join(after) + "\n")
    (output / "result.json").write_text(json.dumps(result, indent=2, ensure_ascii=False))
    print(json.dumps(result, ensure_ascii=False))


if __name__ == "__main__":
    if len(sys.argv) != 3 or sys.argv[1] not in {"run", "cleanup"} or sys.argv[2] not in SUBNETS:
        raise SystemExit("usage: sidecar_v0217.py <run|cleanup> <empty|snapshot>")
    if sys.argv[1] == "cleanup":
        cleanup(sys.argv[2])
    else:
        run(sys.argv[2])
