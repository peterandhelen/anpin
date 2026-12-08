import json
import pathlib
import secrets
import sys
import urllib.error
import urllib.parse
import urllib.request

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
import sidecar_v0217 as env

MODE = "empty"
PG = f"{env.PREFIX}-{MODE}-pg"
BASE = f"http://{env.IPS[MODE]}:8080"
ADMIN_EMAIL = f"v0217-admin-{secrets.token_hex(5)}@example.test"
USER_EMAIL = f"v0217-user-{secrets.token_hex(5)}@example.test"
PASSWORD = "V0216-" + secrets.token_urlsafe(18)
results = []


def request(path, method="GET", data=None, token=None, form=False):
    headers = {}
    body = None
    if data is not None:
        if form:
            headers["Content-Type"] = "application/x-www-form-urlencoded"
            body = urllib.parse.urlencode(data).encode()
        else:
            headers["Content-Type"] = "application/json"
            body = json.dumps(data).encode()
    if token:
        headers["Authorization"] = "Bearer " + token
    req = urllib.request.Request(BASE + path, data=body, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=15) as response:
            status, raw = response.status, response.read().decode()
    except urllib.error.HTTPError as exc:
        status, raw = exc.code, exc.read().decode()
    try:
        payload = json.loads(raw)
    except json.JSONDecodeError:
        payload = raw
    results.append({"method": method, "path": path, "status": status})
    return status, payload


def token_for(email):
    status, payload = request("/api/v1/auth/login", "POST", {"email": email, "password": PASSWORD})
    assert status == 200, (status, payload)
    return payload["data"]["access_token"]


def q(value):
    return value.replace("'", "''")


env.sql(PG, "CREATE EXTENSION IF NOT EXISTS pgcrypto")
env.sql(PG, "DELETE FROM users WHERE username IN ('v0217-admin','v0217-user') AND email LIKE 'v0217-%@example.test'")
raw_ids = env.sql(
    PG,
    "INSERT INTO users(email,password_hash,role,username,status,balance) VALUES "
    f"('{q(ADMIN_EMAIL)}',crypt('{q(PASSWORD)}',gen_salt('bf')),'admin','v0217-admin','active',1000),"
    f"('{q(USER_EMAIL)}',crypt('{q(PASSWORD)}',gen_salt('bf')),'user','v0217-user','active',1000) RETURNING id",
).splitlines()
ids = [value for value in raw_ids if value.isdigit()]
assert len(ids) == 2, raw_ids
admin_id, user_id = map(int, ids)
tier_ids = []
try:
    admin = token_for(ADMIN_EMAIL)
    user = token_for(USER_EMAIL)
    status, payload = request(
        "/api/v1/admin/compliance/accept",
        "POST",
        {"phrase": "我已阅读、理解并同意 Sub2API 部署与运营合规承诺", "language": "zh"},
        admin,
    )
    assert status == 200, (status, payload)

    for path in (
        "/api/v1/user/membership/my-info",
        "/api/v1/user/membership/tiers",
        "/api/v1/payment/config",
        "/api/v1/payment/limits",
        "/api/v1/payment/orders/my",
        "/api/v1/admin/membership/tiers",
    ):
        status, payload = request(path, token=user if path.startswith("/api/v1/user/") or "/payment/" in path else admin)
        assert status == 200, (path, status, payload)

    for key, threshold, multiplier in (("v0217-silver", 50, 1.05), ("v0217-gold", 125, 1.10)):
        data = {
            "name": key,
            "tier_key": key,
            "threshold_cny": threshold,
            "recharge_multiplier": multiplier,
            "icon": "badge",
            "color": "#123456",
            "sort_order": threshold,
            "enabled": True,
            "description": "isolated v0.2.17 fixture",
        }
        status, payload = request("/api/v1/admin/membership/tiers", "POST", data, admin)
        assert status == 200, (status, payload)
        tier_ids.append(int(payload["data"]["id"]))

    env.sql(PG, f"UPDATE users SET total_recharged=100,membership_tier_id=NULL,membership_tier_name='',membership_tier_manual=false,membership_exempt=false WHERE id={user_id}")
    status, payload = request("/api/v1/user/membership/my-info", token=user)
    assert status == 200, (status, payload)
    info = payload["data"]
    assert info["current_tier"]["tier_key"] == "v0217-silver", info
    assert float(info["current_tier"]["recharge_multiplier"]) == 1.05, info
    assert info["next_tier"]["tier_key"] == "v0217-gold", info

    created = {
        "name": "v0217-crud",
        "tier_key": "v0217-crud",
        "threshold_cny": 900,
        "recharge_multiplier": 1.3,
        "icon": "badge",
        "color": "#654321",
        "sort_order": 900,
        "enabled": True,
        "description": "create",
    }
    status, payload = request("/api/v1/admin/membership/tiers", "POST", created, admin)
    assert status == 200, (status, payload)
    crud_id = int(payload["data"]["id"])
    tier_ids.append(crud_id)
    created["recharge_multiplier"] = 1.35
    created["description"] = "updated"
    status, payload = request(f"/api/v1/admin/membership/tiers/{crud_id}", "PUT", created, admin)
    assert status == 200, (status, payload)
    row = env.sql(PG, f"SELECT recharge_multiplier,description FROM membership_tiers WHERE id={crud_id}").strip()
    assert row == "1.3500|updated", row
    status, payload = request(f"/api/v1/admin/membership/tiers/{crud_id}", "DELETE", token=admin)
    assert status == 200 and env.sql(PG, f"SELECT enabled FROM membership_tiers WHERE id={crud_id}").strip() == "f"

    snapshot = f"SELECT balance,total_recharged,(SELECT count(*) FROM payment_orders),(SELECT count(*) FROM payment_orders WHERE status='completed') FROM users WHERE id={user_id}"
    before = env.sql(PG, snapshot).strip()
    status, payload = request(
        "/api/v1/payment/webhook/easypay",
        "POST",
        {
            "pid": "invalid",
            "out_trade_no": "v0217-nonexistent",
            "trade_no": "fake-trade",
            "trade_status": "TRADE_SUCCESS",
            "money": "9999.00",
            "sign": "invalid",
            "sign_type": "MD5",
        },
        form=True,
    )
    after = env.sql(PG, snapshot).strip()
    assert before == after, {"before": before, "after": after}

    report = {
        "status": "passed",
        "request_count": len(results),
        "membership": {
            "current_tier": "v0217-silver",
            "next_tier": "v0217-gold",
            "effective_multiplier": 1.05,
            "total_recharged": 100,
        },
        "tier_crud": {"updated": row, "disabled": True},
        "invalid_callback": {"http_status": status, "database_unchanged": True},
        "requests": results,
    }
    pathlib.Path(__file__).with_name("empty-business-result.json").write_text(json.dumps(report, indent=2, ensure_ascii=False))
    print(json.dumps(report, ensure_ascii=False))
finally:
    if tier_ids:
        env.sql(PG, "DELETE FROM membership_tiers WHERE id IN (" + ",".join(map(str, tier_ids)) + ")")
    env.sql(PG, f"DELETE FROM users WHERE id IN ({admin_id},{user_id}) AND email IN ('{q(ADMIN_EMAIL)}','{q(USER_EMAIL)}')")
    remaining = env.sql(PG, f"SELECT count(*) FROM users WHERE id IN ({admin_id},{user_id})").strip()
    assert remaining == "0", remaining
