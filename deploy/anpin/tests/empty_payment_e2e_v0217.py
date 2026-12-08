"""Real HTTP payment/fulfillment E2E, restricted to the isolated empty stack."""
import hashlib
import json
import pathlib
import secrets
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
import sidecar_v0217 as env

ROOT = pathlib.Path(__file__).resolve().parent
NETWORK = env.PREFIX + '-empty'
APP, PG, MOCK = (NETWORK + '-' + x for x in ('app', 'pg', 'easypay-mock'))
BASE = 'http://' + env.IPS['empty'] + ':8080'
MOCK_IP = '10.254.180.5'
PASSWORD, PID, PKEY = secrets.token_urlsafe(24), secrets.token_hex(10), secrets.token_hex(20)
TAG = 'v0217-e2e-' + secrets.token_hex(5)
KEYS = ['payment_enabled', 'payment_visible_method_alipay_source', 'min_recharge_amount', 'max_recharge_amount']
users, tiers, providers = [], [], []
requests = []
original_settings = None
report = {'status': 'failed', 'scope': 'isolated empty only', 'checks': {}}

def docker(*args, **kw):
    return env.docker(*args, **kw).strip()

def sql(query):
    return env.sql(PG, query).strip()

def quote(value):
    return "'" + str(value).replace("'", "''") + "'"

def insert(query):
    rows = [x for x in sql(query).splitlines() if x.isdigit()]
    assert len(rows) == 1, 'insert did not return one ID'
    return int(rows[0])

def http(base, path, method='GET', data=None, token=None, form=False):
    headers = {}
    body = None
    if data is not None:
        headers['Content-Type'] = 'application/x-www-form-urlencoded' if form else 'application/json'
        body = (urllib.parse.urlencode(data) if form else json.dumps(data)).encode()
    if token:
        headers['Authorization'] = 'Bearer ' + token
    try:
        with urllib.request.urlopen(urllib.request.Request(base + path, data=body, headers=headers, method=method), timeout=20) as r:
            status, raw = r.status, r.read().decode()
    except urllib.error.HTTPError as e:
        status, raw = e.code, e.read().decode()
    try:
        payload = json.loads(raw)
    except ValueError:
        payload = raw
    if base == BASE:
        requests.append({'method': method, 'path': path, 'status': status})
    return status, payload

def request(path, *args, **kw):
    return http(BASE, path, *args, **kw)

def mock(path, data=None):
    code, result = http('http://' + MOCK_IP + ':18080', path, 'POST' if data else 'GET', data)
    assert code == 200, 'mock HTTP failure'
    return result

def restart():
    docker('restart', APP)
    env.wait_app('empty', APP)

def login(email):
    code, payload = request('/api/v1/auth/login', 'POST', {'email': email, 'password': PASSWORD})
    assert code == 200, ('login', code)
    return payload['data']['access_token']

def callback(order, money, trade=None, **extra):
    p = {'pid': PID, 'out_trade_no': order['out_trade_no'], 'trade_no': trade or order['trade_no'], 'type': 'alipay', 'money': money, 'trade_status': 'TRADE_SUCCESS', 'sign_type': 'MD5'}
    p.update(extra)
    base = '&'.join(f'{k}={p[k]}' for k in sorted(p) if k not in ('sign', 'sign_type') and p[k]) + PKEY
    p['sign'] = hashlib.md5(base.encode()).hexdigest()
    return request('/api/v1/payment/webhook/easypay', 'POST', p, form=True)

def state(uid):
    return json.loads(sql(f"SELECT row_to_json(t) FROM (SELECT balance,total_recharged,membership_tier_id,membership_tier_name FROM users WHERE id={uid}) t"))

def order_row(oid):
    return json.loads(sql(f"SELECT row_to_json(t) FROM (SELECT amount,pay_amount,status,payment_trade_no,out_trade_no FROM payment_orders WHERE id={oid}) t"))

def create(amount, token, expected):
    code, payload = request('/api/v1/payment/orders', 'POST', {'amount': amount, 'payment_type': 'alipay', 'order_type': 'balance'}, token)
    assert code == 200, ('create order', code, payload)
    data = payload['data']
    row = order_row(int(data['order_id']))
    assert (row['amount'], row['pay_amount'], row['status']) == (*expected, 'PENDING'), row
    return {'id': int(data['order_id']), 'out_trade_no': data['out_trade_no'], 'trade_no': row['payment_trade_no']}

def pay(order, money, uid, balance, total, tier):
    mock('/control', {'out_trade_no': order['out_trade_no'], 'money': money, 'trade_no': order['trade_no']})
    code, payload = callback(order, money)
    assert code == 200 and payload == 'success', ('callback', code, payload)
    row, user = order_row(order['id']), state(uid)
    assert row['status'] == 'COMPLETED' and row['payment_trade_no'] == order['trade_no'], row
    assert (user['balance'], user['total_recharged'], user['membership_tier_id']) == (balance, total, tier), user
    actions = sql(f"SELECT action FROM payment_audit_logs WHERE order_id={quote(order['id'])} ORDER BY id").splitlines()
    assert 'ORDER_PAID' in actions, actions
    return {'order': row, 'user': user, 'audit_actions': actions}

def cleanup():
    errors = []
    def attempt(label, fn):
        try:
            fn()
        except Exception:
            errors.append(label)
    if users:
        ids = ','.join(map(str, users))
        attempt('compliance fixture deletion', lambda: sql('DELETE FROM settings WHERE key IN (' + ','.join(quote('admin_compliance_acknowledgement:' + str(i)) for i in users) + ')'))
        attempt('fixture deletion', lambda: sql(f"BEGIN; DELETE FROM payment_audit_logs WHERE order_id IN (SELECT id::text FROM payment_orders WHERE user_id IN ({ids})); DELETE FROM payment_orders WHERE user_id IN ({ids}); DELETE FROM redeem_codes WHERE used_by IN ({ids}); DELETE FROM users WHERE id IN ({ids}); COMMIT"))
    if providers:
        attempt('provider deletion', lambda: sql('DELETE FROM payment_provider_instances WHERE id IN (' + ','.join(map(str, providers)) + ')'))
    if tiers:
        attempt('tier deletion', lambda: sql('DELETE FROM membership_tiers WHERE id IN (' + ','.join(map(str, tiers)) + ')'))
    if original_settings is not None:
        statements = ['BEGIN', 'DELETE FROM settings WHERE key IN (' + ','.join(map(quote, KEYS)) + ')']
        for row in original_settings:
            columns = ','.join(quote(c) for c in row)
            statements.append('INSERT INTO settings SELECT * FROM json_populate_record(NULL::settings,' + quote(json.dumps(row)) + ')')
        statements.append('COMMIT')
        attempt('settings restoration', lambda: sql(';'.join(statements)))
        attempt('empty app restart', restart)
        def verify_settings():
            assert read_settings() == original_settings
        attempt('settings readback', verify_settings)
    attempt('mock removal', lambda: docker('rm', '-f', MOCK))
    def verify():
        counts = sql("SELECT (SELECT count(*) FROM users WHERE email LIKE " + quote(TAG + '%') + ")+(SELECT count(*) FROM membership_tiers WHERE tier_key LIKE " + quote(TAG + '%') + ")+(SELECT count(*) FROM payment_provider_instances WHERE name=" + quote(TAG) + ')')
        assert counts == '0', counts
        if users:
            ids = ','.join(map(str, users))
            assert sql(f'SELECT count(*) FROM payment_orders WHERE user_id IN ({ids})') == '0'
            assert sql('SELECT count(*) FROM settings WHERE key IN (' + ','.join(quote('admin_compliance_acknowledgement:' + str(i)) for i in users) + ')') == '0'
        assert not docker('ps', '-a', '--filter', 'name=^/' + MOCK + '$', '--format', '{{.Names}}')
        assert request('/health')[0] == 200
    attempt('cleanup readback', verify)
    return {'passed': not errors, 'errors': errors}

def read_settings():
    return json.loads(sql('SELECT COALESCE(json_agg(t ORDER BY key),\'[]\'::json) FROM (SELECT * FROM settings WHERE key IN (' + ','.join(map(quote, KEYS)) + ')) t'))

try:
    assert docker('inspect', APP, '--format', '{{.HostConfig.NetworkMode}}') == NETWORK
    report['image_id'] = docker('inspect', APP, '--format', '{{.Image}}')
    original_settings = read_settings()
    docker('rm', '-f', MOCK, check=False)
    docker('run', '-d', '--name', MOCK, '--network', NETWORK, '--ip', MOCK_IP, '--cpus', '0.5', '--memory', '128m', '-e', 'MOCK_PID=' + PID, '-e', 'MOCK_KEY=' + PKEY, '-v', str(ROOT / 'empty_easypay_mock.py') + ':/mock.py:ro', 'python:3.12-alpine', 'python', '/mock.py')
    for n in range(30):
        try:
            mock('/health')
            break
        except Exception:
            time.sleep(0.2)
    else:
        raise AssertionError('mock readiness timeout')
    sql('CREATE EXTENSION IF NOT EXISTS pgcrypto')
    for role in ('admin', 'user'):
        email = TAG + '-' + role + '@example.test'
        users.append(insert("INSERT INTO users(email,password_hash,role,username,status,balance,total_recharged,membership_exempt,membership_tier_manual) VALUES (" + quote(email) + ',crypt(' + quote(PASSWORD) + ",gen_salt('bf'))," + quote(role) + ',' + quote(TAG) + ",'active',0,0,false,false) RETURNING id"))
    for label, threshold, multiplier in [('silver', 50, 1.05), ('gold', 100, 1.10)]:
        tiers.append(insert('INSERT INTO membership_tiers(name,tier_key,threshold_cny,recharge_multiplier,sort_order,enabled) VALUES (' + quote(TAG + '-' + label) + ',' + quote(TAG + '-' + label) + f',{threshold},{multiplier},{threshold},true) RETURNING id'))
    config = {'pid': PID, 'pkey': PKEY, 'apiBase': 'http://' + MOCK + ':18080', 'notifyUrl': BASE + '/api/v1/payment/webhook/easypay', 'returnUrl': BASE + '/', 'paymentMode': 'qrcode', 'strictUpstreamVerify': 'true'}
    providers.append(insert("INSERT INTO payment_provider_instances(provider_key,name,config,supported_types,enabled,payment_mode,sort_order) VALUES ('easypay'," + quote(TAG) + ',' + quote(json.dumps(config)) + ",'alipay',true,'qrcode',0) RETURNING id"))
    sql("INSERT INTO settings(key,value) VALUES ('payment_enabled','true'),('payment_visible_method_alipay_source','easypay_alipay'),('min_recharge_amount','1'),('max_recharge_amount','10000') ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value")
    restart()
    admin, user = login(TAG + '-admin@example.test'), login(TAG + '-user@example.test')
    code, _ = request('/api/v1/admin/compliance/accept', 'POST', {'phrase': '我已阅读、理解并同意 Sub2API 部署与运营合规承诺', 'language': 'zh'}, admin)
    assert code == 200, ('compliance', code)
    uid = users[1]
    assert state(uid)['total_recharged'] == 0
    first = create(60, user, (60, 60))
    report['checks']['first_payment'] = pay(first, '60.00', uid, 60, 60, tiers[0])
    second = create(40, user, (42, 40))
    report['checks']['threshold_payment'] = pay(second, '40.00', uid, 102, 100, tiers[1])
    before = state(uid)
    code, payload = callback(second, '40.00')
    assert code == 200 and payload == 'success' and state(uid) == before
    report['checks']['replay_unchanged'] = True
    third = create(100, user, (110, 100))
    report['checks']['next_order_multiplier'] = order_row(third['id'])
    mock('/control', {'out_trade_no': third['out_trade_no'], 'money': '100.00', 'trade_no': third['trade_no']})
    for label, money, extra in [('bad_amount', '99.00', {}), ('forged_merchant', '100.00', {'pid': 'forged-merchant'}), ('forged_trade', '100.00', {'trade_no': 'forged-trade-' + secrets.token_hex(8)})]:
        code, payload = callback(third, money, **extra)
        assert code >= 400 and payload != 'success', (label, code, payload)
        assert state(uid) == before and order_row(third['id'])['status'] == 'PENDING', label
        report['checks'][label] = {'http_status': code, 'user_and_order_unchanged': True}
    unknown = 'forged-order-' + secrets.token_hex(8)
    code, payload = callback(third, '100.00', out_trade_no=unknown)
    assert code >= 400 and payload != 'success' and state(uid) == before
    assert sql('SELECT count(*) FROM payment_orders WHERE out_trade_no=' + quote(unknown)) == '0'
    report['checks']['unknown_order'] = {'http_status': code, 'no_credit_or_order_created': True, 'note': 'Official v0.2.17 upstream confirmation rejects this unknown order before fulfillment.'}
    events = mock('/events')
    for order in (first, second):
        assert any(e['path'] == '/api.php' and e['out_trade_no'] == order['out_trade_no'] for e in events), 'strict upstream query missing'
    assert sum(e['path'] == '/mapi.php' for e in events) == 3, events
    report['mock_events'] = events
    report['status'] = 'passed'
except Exception as exc:
    # Exceptions from HTTP/SQL might contain credentials; record only safe assertion text.
    report['error_type'] = type(exc).__name__
    report['error'] = str(exc) if isinstance(exc, AssertionError) else 'Execution failed; inspect local script and isolated stack'
finally:
    report['cleanup'] = cleanup()
    if not report['cleanup']['passed']:
        report['status'] = 'failed'
    report['requests'] = requests
    (ROOT / 'empty-payment-e2e-result.json').write_text(json.dumps(report, indent=2, ensure_ascii=False))
    print(json.dumps(report, indent=2, ensure_ascii=False))

sys.exit(0 if report['status'] == 'passed' else 1)
