#!/usr/bin/env python3
"""Real fly binary, fresh HOME/FLY_HOME, private ports and controlled local endpoints.
No real subscription, system proxy, browser profile or external website is used.
"""
import argparse
import contextlib
import hashlib
import http.client
import http.server
import json
import os
from pathlib import Path
import select
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time
import urllib.parse

ROOT = Path(__file__).resolve().parents[2]


def require(condition, message):
    if not condition:
        raise AssertionError(message)


def free_port():
    with socket.socket() as sock:
        sock.bind(('127.0.0.1', 0))
        return sock.getsockname()[1]


class Handler(http.server.BaseHTTPRequestHandler):
    protocol_version = 'HTTP/1.1'

    def log_message(self, *args):
        pass

    def reply(self, body, status=200, content_type='text/plain'):
        if isinstance(body, str):
            body = body.encode()
        self.send_response(status)
        self.send_header('Content-Length', str(len(body)))
        self.send_header('Content-Type', content_type)
        self.send_header('Connection', 'close')
        self.end_headers()
        if self.command != 'HEAD':
            try:
                self.wfile.write(body)
            except (BrokenPipeError, ConnectionResetError):
                pass  # the proxy dropped the client, as closing all connections asks
        self.close_connection = True


@contextlib.contextmanager
def serve(handler):
    server = http.server.ThreadingHTTPServer(('127.0.0.1', 0), handler)
    server.daemon_threads = True
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        yield server
    finally:
        server.shutdown()
        server.server_close()
        thread.join(timeout=2)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--binary', default=str(ROOT / 'fly'))
    parser.add_argument('--install', action='store_true', help='also exercise make install into a private directory')
    args = parser.parse_args()
    binary = Path(args.binary).resolve()
    require(binary.is_file(), 'build fly first')
    with tempfile.TemporaryDirectory(prefix='fly-clean-room-') as temporary:
        workspace = Path(temporary)
        if args.install:
            subprocess.run(['make', 'install', 'DEST=' + str(workspace / 'bin')], cwd=ROOT, check=True)
            binary = workspace / 'bin' / 'fly'
        home, data = workspace / 'home', workspace / 'data'
        home.mkdir()
        env = {'HOME': str(home), 'FLY_HOME': str(data), 'PATH': '/usr/bin:/bin:/usr/sbin:/sbin', 'LANG': 'C', 'LC_ALL': 'C'}
        proxy_port, admin_port = free_port(), free_port()
        while admin_port == proxy_port:
            admin_port = free_port()

        def cli(*arguments, success=True):
            result = subprocess.run([str(binary), *arguments], env=env, capture_output=True, text=True, timeout=130)
            if success:
                require(result.returncode == 0, 'CLI failed: ' + result.stdout + result.stderr)
            else:
                require(result.returncode != 0, 'invalid CLI operation succeeded')
            return result.stdout + result.stderr

        def api(path, method='GET', payload=None):
            connection = http.client.HTTPConnection('127.0.0.1', admin_port, timeout=100)
            body = None if payload is None else json.dumps(payload)
            connection.request(method, '/api/' + path, body, {'Content-Type': 'application/json'})
            response = connection.getresponse()
            content = response.read()
            code = response.status
            connection.close()
            try:
                result = json.loads(content)
            except ValueError:
                result = content.decode()
            return code, result

        def verify_listeners():
            if not shutil.which('lsof'):
                print('NOTE: process listener inventory skipped because lsof is unavailable')
                return
            record = json.loads((data / 'fly.pid').read_text())
            output = subprocess.check_output(['lsof', '-nP', '-a', '-p', str(record['pid']), '-iTCP', '-sTCP:LISTEN', '-Fn'], text=True)
            listeners = {line[1:] for line in output.splitlines() if line.startswith('n')}
            require(listeners == {'127.0.0.1:' + str(admin_port), '127.0.0.1:' + str(proxy_port)}, 'unexpected listener: ' + str(listeners))
            # A subscription may carry a DNS block; its listener must never open.
            record = json.loads((data / 'fly.pid').read_text())
            output = subprocess.check_output(['lsof', '-nP', '-a', '-p', str(record['pid']), '-iUDP', '-Fn'], text=True)
            names = {line[1:] for line in output.splitlines() if line.startswith('n')}
            require(not any(name.endswith(':5353') for name in names), 'the subscription DNS listener was opened: ' + str(names))

        def wait_ready(expected=True):
            deadline = time.monotonic() + 35
            latest = None
            while time.monotonic() < deadline:
                try:
                    code, latest = api('info')
                    if code == 200 and latest['ready'] == expected and not latest['starting']:
                        return latest
                except (OSError, http.client.HTTPException):
                    pass
                time.sleep(0.1)
            raise AssertionError('server readiness failed: ' + str(latest))

        class Target(Handler):
            def do_GET(self):
                if self.path == '/slow':
                    time.sleep(0.8)  # long enough to be seen in flight
                self.reply('controlled-target')

        counters = {'A': 0, 'B': 0}
        bodies = {}
        allowed_destination = ''

        def relay(name):
            class Relay(Handler):
                def do_GET(self):
                    # Explicit backup proxy for an otherwise unreachable subscription URL.
                    if name == 'B' and self.path.startswith('http://127.0.0.1:1/sub-b'):
                        self.reply(bodies['B'])
                    else:
                        self.reply('controlled destination only', 502)

                def do_CONNECT(self):
                    if self.path != allowed_destination:
                        self.reply('controlled destination only', 502)
                        return
                    host, port = self.path.rsplit(':', 1)
                    remote = socket.create_connection((host, int(port)), timeout=3)
                    counters[name] += 1
                    self.send_response(200)
                    self.end_headers()
                    self.close_connection = True
                    try:
                        while True:
                            ready, _, _ = select.select([self.connection, remote], [], [], 3)
                            if not ready:
                                return
                            for source in ready:
                                content = source.recv(65536)
                                if not content:
                                    return
                                (remote if source is self.connection else self.connection).sendall(content)
                    except OSError:
                        return
                    finally:
                        remote.close()
            return Relay

        offline = False

        class Source(Handler):
            def do_GET(self):
                path = urllib.parse.urlsplit(self.path).path
                if offline:
                    self.reply('subscription service offline', 503)
                elif path == '/a':
                    self.reply(bodies['A'])
                elif path == '/invalid':
                    self.reply('<!doctype html><title>Account login</title>')
                elif path == '/broken-rules':
                    self.reply(bodies['broken'])
                elif path in ('/rules-a', '/rules-b'):
                    if self.headers.get('X-Provider-Key') != 'demo':
                        self.reply('auth required', 401)
                    else:
                        self.reply('payload:\n- DOMAIN,' + ('a' if path.endswith('a') else 'b') + '.example.org\n')
                else:
                    self.reply('not found', 404)

        started = False
        try:
            with serve(Target) as target, serve(relay('A')) as relay_a, serve(relay('B')) as relay_b, serve(Source) as source:
                allowed_destination = '127.0.0.1:' + str(target.server_port)
                target_url = 'http://' + allowed_destination + '/probe'
                source_url = 'http://127.0.0.1:' + str(source.server_port)
                backup_url = 'http://127.0.0.1:' + str(relay_b.server_port)

                def profile(name, port, suffix):
                    return f'''mixed-port: 9000
external-controller: 127.0.0.1:9090
allow-lan: true
tun: {{enable: true}}
proxies:
- {{name: node-{name}, type: http, server: 127.0.0.1, port: {port}}}
rule-providers:
  sample:
    type: http
    behavior: classical
    url: {source_url}/rules-{suffix}
    header: {{X-Provider-Key: [demo]}}
    interval: 3600
rules:
- RULE-SET,sample,DIRECT
- MATCH,ProviderGroup
'''
                bodies['A'] = profile('A', relay_a.server_port, 'a')
                bodies['B'] = profile('B', relay_b.server_port, 'b')
                bodies['broken'] = bodies['A'].replace('MATCH,ProviderGroup', 'INVALID-RULE,example.org,ProviderGroup')
                cli('init', '--port', str(proxy_port), '--admin', '127.0.0.1:' + str(admin_port))
                cli('start')
                started = True
                info = wait_ready(False)
                require(info['needs_subscription'] and info['nodes'] == 0, 'fresh HOME borrowed personal configuration')
                require(not (home / '.fly').exists(), 'FLY_HOME was ignored')
                require('已在运行' in cli('start'), 'duplicate start did not reuse owned daemon')
                print('PASS: fresh HOME, FLY_HOME, no environment proxy, first-run GUI and duplicate start')

                code, _ = api('subscription', 'POST', {'url': source_url + '/a?token=demo-secret'})
                require(code == 200, 'valid source A rejected')
                info = wait_ready()
                require(info['nodes'] == 1 and info['proxy_port'] == proxy_port, 'subscription overrode listener configuration')
                verify_listeners()
                code, page = api('rule-providers/sample?q=a.example&offset=0&limit=100')
                require(code == 200 and page['items'] == ['DOMAIN,a.example.org'], 'authenticated rule resource is not readable')
                print('PASS: source A, ignored extra listeners/TUN, authenticated rule download and provider search')

                def http_proxy(path='/probe'):
                    connection = http.client.HTTPConnection('127.0.0.1', proxy_port, timeout=5)
                    connection.request('GET', target_url.rsplit('/', 1)[0] + path, headers={'Connection': 'close'})
                    response = connection.getresponse()
                    body = response.read()
                    status = response.status
                    connection.close()
                    return status, body

                def socks_proxy():
                    def exact(sock, size):
                        out = b''
                        while len(out) < size:
                            chunk = sock.recv(size - len(out))
                            if not chunk:
                                raise AssertionError('SOCKS reply truncated')
                            out += chunk
                        return out
                    with socket.create_connection(('127.0.0.1', proxy_port), timeout=5) as sock:
                        sock.sendall(b'\x05\x01\x00')
                        require(exact(sock, 2) == b'\x05\x00', 'SOCKS5 greeting failed')
                        sock.sendall(b'\x05\x01\x00\x01' + socket.inet_aton('127.0.0.1') + target.server_port.to_bytes(2, 'big'))
                        reply = exact(sock, 4)
                        require(reply[:2] == b'\x05\x00', 'SOCKS connect failed')
                        if reply[3] == 1:
                            exact(sock, 6)
                        elif reply[3] == 4:
                            exact(sock, 18)
                        else:
                            exact(sock, exact(sock, 1)[0] + 2)
                        sock.sendall(('GET /probe HTTP/1.1\r\nHost: ' + allowed_destination + '\r\nConnection: close\r\n\r\n').encode())
                        content = b''
                        while True:
                            part = sock.recv(65536)
                            if not part:
                                break
                            content += part
                        require(b'200 OK' in content and b'controlled-target' in content, 'SOCKS forwarding failed')

                require(http_proxy() == (200, b'controlled-target'), 'HTTP proxy did not reach controlled target')
                socks_proxy()
                require(counters['A'] >= 2, 'requests silently bypassed the selected subscription node')
                print('PASS: HTTP and SOCKS5 forwarding through the real configured upstream')

                # Who is using fly: a request in flight is listed with the program
                # that made it, here this script. Nothing is stopped unless asked.
                def slow_request(outcome):
                    try:
                        outcome.append(http_proxy('/slow'))
                    except (OSError, http.client.HTTPException) as error:
                        outcome.append(error)
                outcome = []
                thread = threading.Thread(target=slow_request, args=(outcome,))
                thread.start()
                deadline, seen, view = time.monotonic() + 3, None, {}
                while time.monotonic() < deadline and not seen:
                    code, view = api('connections')
                    require(code == 200 and isinstance(view['connections'], list) and isinstance(view['clients'], list), 'connections are not reported as lists')
                    seen = next((item for item in view['connections'] if allowed_destination in item['destination'] + item['host']), None)
                    time.sleep(0.05)
                require(seen and view['active'] >= 1 and view['clients'], 'a request in flight is not reported: ' + str(view))
                if sys.platform == 'darwin':
                    require(seen['process'].lower().startswith('python'), 'the request is not attributed to the program that made it: ' + seen['process'])
                thread.join(5)
                require(outcome and outcome[0] == (200, b'controlled-target'), 'the slow request did not complete: ' + str(outcome))
                if sys.platform == 'darwin':
                    require(any(name.lower().startswith('python') for name in api('info')[1]['other_clients']), 'other_clients does not name the program')
                    require('python' in cli('connections').lower() and '正在使用 fly' in cli('status'), 'CLI does not report who is using fly')
                else:
                    print('NOTE: program attribution not asserted on ' + sys.platform)
                outcome = []
                thread = threading.Thread(target=slow_request, args=(outcome,))
                thread.start()
                time.sleep(0.4)
                code, closed = api('connections', 'DELETE')
                require(code == 200 and closed['ok'] and closed['closed'] >= 1, 'closing all connections left the request in flight open')
                thread.join(5)
                require(outcome and outcome[0] != (200, b'controlled-target'), 'the closed request still completed')
                code, view = api('connections')
                require(view['active'] == 0 and view['clients'] == [], 'closed connections are still reported: ' + str(view))
                code, _ = api('connections', 'DELETE')
                require(code == 200, 'closing with nothing open is not allowed')
                code, findings = api('doctor')
                require(code == 200 and [f['check'] for f in findings['findings']] == ['system-proxy', 'env-proxy', 'fake-ip'], 'doctor findings: ' + str(findings))
                require(all(f['level'] in ('ok', 'info', 'warning') and f['title'] for f in findings['findings']), 'incomplete doctor finding')
                require(next(f for f in findings['findings'] if f['check'] == 'env-proxy')['level'] == 'ok', 'an environment without proxy variables was reported otherwise')
                print('PASS: who uses fly is attributed and reported, closing on request, environment checks')

                old_url = api('subscription')[1]['url']
                for path in ('/invalid', '/broken-rules'):
                    code, error = api('subscription', 'POST', {'url': source_url + path + '?token=never-print-this'})
                    require(code >= 400, 'invalid replacement accepted')
                    require('never-print-this' not in str(error), 'private URL leaked in error')
                    require(api('subscription')[1]['url'] == old_url, 'failed replacement lost source A')
                    require(http_proxy()[0] == 200, 'failed replacement broke active forwarding')
                output = cli('init', '--url', source_url + '/invalid?token=never-print-this', success=False)
                require('never-print-this' not in output and api('subscription')[1]['url'] == old_url, 'CLI bypassed transactional validation')
                print('PASS: bad HTML, invalid core rules and invalid CLI replacement preserve working source')

                code, _ = api('subscription', 'POST', {'url': 'http://127.0.0.1:1/sub-b', 'download_proxy': backup_url})
                require(code == 200, 'backup-download source B rejected')
                info = wait_ready()
                require(info['download_route'] == '备用代理', 'backup download route not reported')
                require('node-B' in api('proxies')[1]['proxies'] and 'node-A' not in api('proxies')[1]['proxies'], 'source switch reused old nodes')
                require(http_proxy()[0] == 200 and counters['B'] > 0, 'source B upstream not used')
                code, _ = api('routing', 'PUT', {'user_rules': [{'match': 'ip_cidr', 'value': '127.0.0.1/32', 'action': 'reject'}]})
                require(code == 200 and http_proxy()[0] != 200, 'reject override did not reject')
                code, _ = api('routing', 'PUT', {'user_rules': [{'match': 'domain', 'value': 'bad,value', 'action': 'direct'}]})
                require(code >= 400 and http_proxy()[0] != 200, 'invalid rule edit destroyed the saved reject rule')
                code, _ = api('routing', 'PUT', {'user_rules': [{'match': 'ip_cidr', 'value': '127.0.0.1/32', 'action': 'direct'}]})
                before = counters['B']
                require(code == 200 and http_proxy()[0] == 200 and counters['B'] == before, 'direct override did not bypass upstream')
                print('PASS: fallback download, new source identity, editable reject/direct rules and invalid-edit rollback')

                # Several saved subscriptions: add, list, switch, a refused add,
                # update all, remove; the running one is only ever one of them.
                spare = 'proxies:\n- {name: spare-node, type: http, server: 127.0.0.1, port: ' + str(relay_a.server_port) + '}\nrules:\n- MATCH,DIRECT\n'
                code, _ = api('profiles', 'POST', {'name': 'spare', 'content': spare, 'refresh_hours': 0})
                require(code == 200, 'adding a second subscription failed')
                listed = api('profiles')[1]['profiles']
                require(len(listed) == 2 and [p['name'] for p in listed if p['current']] == ['spare'], 'the added subscription is not the only current one: ' + str(listed))
                first = next(p for p in listed if not p['current'])
                info = wait_ready()
                require(info['profile']['name'] == 'spare' and 'spare-node' in api('proxies')[1]['proxies'] and 'node-B' not in api('proxies')[1]['proxies'], 'switching kept the previous nodes')
                require(http_proxy()[0] == 200, 'the added subscription does not forward')
                code, _ = api('profiles', 'POST', {'name': 'refused', 'url': source_url + '/invalid'})
                require(code >= 400 and len(api('profiles')[1]['profiles']) == 2, 'a refused subscription was saved')
                require('spare' in cli('sub', 'list') and 'node-B' not in api('proxies')[1]['proxies'], 'listing lost a subscription')
                cli('sub', 'use', first['id'])
                wait_ready()
                require('node-B' in api('proxies')[1]['proxies'] and 'spare-node' not in api('proxies')[1]['proxies'], 'switching back did not restore the nodes')
                cli('update', '--all')
                wait_ready()
                cli('sub', 'rm', 'spare')
                listed = api('profiles')[1]['profiles']
                require(len(listed) == 1 and listed[0]['current'] and http_proxy()[0] == 200, 'removing an unused subscription disturbed the running one')
                print('PASS: several saved subscriptions, switching both ways, refused add, update all, remove')

                # A subscription's own DNS and proxy group are adopted, and the
                # DNS listener it asks for is not opened.
                adopting = f'''mixed-port: 9000
dns:
  enable: true
  listen: 0.0.0.0:5353
  nameserver:
  - 1.1.1.1
proxy-groups:
- {{name: pick, type: select, proxies: [dns-node, DIRECT]}}
proxies:
- {{name: dns-node, type: http, server: 127.0.0.1, port: {relay_a.server_port}}}
rules:
- MATCH,pick
'''
                code, _ = api('profiles', 'POST', {'name': 'adopted', 'content': adopting, 'refresh_hours': 0})
                require(code == 200, 'a subscription with its own DNS and group was refused')
                info = wait_ready()
                require(info['adopted']['dns'] is True and info['adopted']['groups'] == 1 and 'mixed-port' in info['adopted']['ignored'], 'adopted settings are not reported: ' + str(info.get('adopted')))
                require('pick' in api('proxies')[1]['proxies'], 'the subscription group is missing')
                # The saved user rule sends the local target direct; set it aside
                # to see the subscription's own group carry the request.
                rules = api('routing')[1]['user_rules']
                require(api('routing', 'PUT', {'user_rules': []})[0] == 200, 'the user rules cannot be set aside')
                try:
                    before = counters['A']
                    require(http_proxy()[0] == 200 and counters['A'] > before, 'a request through the subscription group did not use its node')
                finally:
                    require(api('routing', 'PUT', {'user_rules': rules})[0] == 200, 'the user rules cannot be restored')
                verify_listeners()
                cli('sub', 'use', first['id'])
                wait_ready()
                cli('sub', 'rm', 'adopted')
                require('node-B' in api('proxies')[1]['proxies'] and 'pick' not in api('proxies')[1]['proxies'], 'leaving the adopted subscription kept its group')
                print('PASS: subscription DNS and group adopted, still only the two loopback listeners')
                verify_listeners()

                offline = True
                cli('stop')
                started = False
                cli('start')
                started = True
                info = wait_ready()
                require(info['last_err'] and 'node-B' in api('proxies')[1]['proxies'], 'offline startup used an unrelated source cache')
                require(api('routing')[1]['user_rules'][0]['action'] == 'direct', 'restart lost user overrides')
                require(api('rule-providers/sample')[0] == 200, 'offline restart lost rule resource cache')
                require(http_proxy()[0] == 200, 'subscription service outage broke cached forwarding')
                print('PASS: offline subscription restart with matching node/rule caches and persistent overrides')

                content = 'proxies:\n- {name: imported-node, type: http, server: 127.0.0.1, port: ' + str(relay_b.server_port) + '}\nrules:\n- MATCH,DIRECT\n'
                code, _ = api('subscription', 'POST', {'content': content})
                require(code == 200, 'local import failed')
                info = wait_ready()
                require(info['imported'] and not info['needs_subscription'] and info['nodes'] == 1, 'import is presented as missing subscription')
                cli('restart')
                require(wait_ready()['imported'] and http_proxy()[0] == 200, 'local import cannot restart offline')
                for name in ('fly.yaml', 'rules.yaml'):
                    require((data / name).stat().st_mode & 0o777 == 0o600, 'private state permissions incorrect')
                cached = list((data / 'subscriptions').glob('*.json'))
                require(len(cached) >= 3 and all(path.stat().st_mode & 0o777 == 0o600 for path in cached), 'source caches are not isolated/private')
                verify_listeners()
                print('PASS: local file offline restart, private source caches, expected loopback listeners')
                cli('stop')
                started = False
                require(not (data / 'fly.pid').exists(), 'stop left an active PID record')
                print('PASS: CLI start/stop/restart and cleanup of the owned instance')
                # Checking for an upgrade never changes anything, and a directory
                # that is not the source is refused.
                digest = hashlib.sha256(binary.read_bytes()).hexdigest()
                output = cli('upgrade', '--check', '--dir', str(workspace), success=False)
                require(hashlib.sha256(binary.read_bytes()).hexdigest() == digest, 'fly upgrade --check changed the program')
                # Offline, the environment checks also look at the ports fly would take.
                require('配置的端口都空闲' in cli('doctor'), 'the offline environment check did not find the ports free')
                with socket.socket() as blocker:
                    blocker.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
                    blocker.bind(('127.0.0.1', proxy_port))
                    blocker.listen(1)
                    require('端口已被占用' in cli('doctor'), 'the offline environment check missed a taken port')
        finally:
            if started:
                cli('stop')
    print('CLEAN-ROOM ACCEPTANCE PASSED')


if __name__ == '__main__':
    main()
