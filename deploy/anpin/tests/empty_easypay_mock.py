"""Isolated EasyPay HTTP fixture: never log merchant secrets or signatures."""
import hashlib
import json
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, urlsplit

PID, KEY = os.environ['MOCK_PID'], os.environ['MOCK_KEY']
orders = {}
events = []

class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def reply(self, code, data):
        body = json.dumps(data).encode()
        self.send_response(code)
        self.send_header('Content-Type', 'application/json')
        self.send_header('Content-Length', str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        if self.path == '/health':
            return self.reply(200, {'ok': True})
        if self.path == '/events':
            return self.reply(200, events)
        self.reply(404, {'code': -1})

    def do_POST(self):
        raw = self.rfile.read(int(self.headers.get('Content-Length', 0)))
        path = urlsplit(self.path).path
        if path == '/control':
            row = json.loads(raw)
            orders[row['out_trade_no']] = row
            return self.reply(200, {'ok': True})
        p = {k: v[0] for k, v in parse_qs(raw.decode()).items()}
        order = p.get('out_trade_no', '')
        events.append({'path': path, 'out_trade_no': order})
        if p.get('pid') != PID:
            return self.reply(403, {'code': -1})
        if path == '/api.php':
            if p.get('key') != KEY:
                return self.reply(403, {'code': -1})
            row = orders.get(order)
            if row is None:
                return self.reply(200, {'code': -1, 'msg': 'order not found'})
            return self.reply(200, {'code': 1, 'trade_status': row.get('trade_status', 'TRADE_SUCCESS'), 'money': row['money'], 'trade_no': row['trade_no']})
        if path == '/mapi.php':
            base = '&'.join(f'{k}={p[k]}' for k in sorted(p) if k not in ('sign', 'sign_type') and p[k]) + KEY
            if p.get('sign') != hashlib.md5(base.encode()).hexdigest():
                return self.reply(403, {'code': -1})
            trade = 'mock-' + order
            orders[order] = {'out_trade_no': order, 'money': p['money'], 'trade_no': trade, 'trade_status': 'WAIT_BUYER_PAY'}
            return self.reply(200, {'code': 1, 'trade_no': trade, 'payurl': '/pay/' + order, 'qrcode': '/pay/' + order})
        self.reply(404, {'code': -1})

ThreadingHTTPServer(('0.0.0.0', 18080), Handler).serve_forever()
