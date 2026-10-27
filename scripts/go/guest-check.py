#!/usr/bin/env python3
"""Executed only in disposable remote test guests; Python is a test tool."""
import http.cookiejar
import json
import os
import pathlib
import pty
import select
import subprocess
import sys
import time
import urllib.error
import urllib.request

HOME = pathlib.Path(os.environ.get('CLASHTX_HOME', '/root/.clashtx'))

def run(*args, good=True, env=None):
    r = subprocess.run(args, text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=300, env=env)
    if good and r.returncode:
        raise AssertionError(f'{args}: {r.stdout}')
    if not good and r.returncode == 0:
        raise AssertionError(f'expected failure: {args}')
    return r.stdout

def api(path, method='GET', data=None, expected=200, authenticated=True):
    raw = None if data is None else json.dumps(data).encode()
    req = urllib.request.Request('http://127.0.0.1:7887'+path, raw, method=method)
    req.add_header('Content-Type', 'application/json')
    if authenticated and method != 'GET': req.add_header('X-CSRF-Token', csrf)
    client = logged if authenticated else anonymous
    try:
        response = client.open(req, timeout=90)
    except urllib.error.HTTPError as exc:
        response = exc
    assert response.code == expected, (path, response.code, response.read())
    body=response.read()
    return json.loads(body) if body and response.headers.get('Content-Type','').startswith('application/json') else body

if len(sys.argv) > 1 and sys.argv[1] == 'boot':
    for _ in range(120):
        status=json.loads(run('clashtx','status'))
        if status['active']:
            try:
                urllib.request.build_opener(urllib.request.ProxyHandler({})).open('http://127.0.0.1:7887/',timeout=2)
                break
            except Exception: pass
        time.sleep(1)
    assert status['active'] and status['enabled'] and status['web_enabled'], status
    assert (HOME/'config/config.json').exists()
    print('PASS: reboot restored core, Web, identity and caller home')
    sys.exit(0)

assert 'Mihomo' in run('clashtx','version')
assert json.loads(run('clashtx','status'))['active'] is False
assert json.loads(run('clashtx','status'))['enabled'] is False
run('clashtx','start')
assert json.loads(run('clashtx','status'))['active']
# A different --home for this UID must never stop or replace the active instance.
if pathlib.Path('/run/systemd/system').exists():
    for action in ['start','stop','restart']:
        run('clashtx','--home','/tmp/other-clashtx-home',action,good=False)
        assert json.loads(run('clashtx','status'))['active']
run('clashtx','stop')
assert not json.loads(run('clashtx','status'))['active']
run('clashtx','mode','system')
assert (HOME/'config/proxy.env').stat().st_mode & 0o777 == 0o600
run('clashtx','start')
run('clashtx','restart')
run('clashtx','ui','--password','', good=False)
web=subprocess.Popen(['clashtx','ui'], stdout=open('/tmp/clashtx-web.log','w'), stderr=subprocess.STDOUT)
fixture_dir=pathlib.Path('/tmp/clashtx-fixture'); fixture_dir.mkdir(exist_ok=True)
fixture=(fixture_dir/'subscription.yaml')
fixture.write_text('''proxies:
  - name: 中文节点
    type: http
    server: 127.0.0.1
    port: 29999
proxy-groups:
  - name: 测试组
    type: select
    proxies: [中文节点, DIRECT]
rules:
  - MATCH,DIRECT
''')
provider=subprocess.Popen([sys.executable,'-m','http.server','29998','--bind','127.0.0.1','--directory',str(fixture_dir)],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
anonymous=urllib.request.build_opener(urllib.request.ProxyHandler({}))
logged=urllib.request.build_opener(urllib.request.ProxyHandler({}),urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
csrf=''
try:
    for _ in range(100):
        try:
            anonymous.open('http://127.0.0.1:7887/',timeout=1);break
        except Exception: time.sleep(.2)
    api('/api/dashboard',expected=401,authenticated=False)
    csrf=api('/api/auth/login','POST',{'password':'7897'},authenticated=False)['csrf_token']
    # The initial anonymous opener has no cookie jar. Authenticate the managed opener too.
    csrf=api('/api/auth/login','POST',{'password':'7897'},authenticated=True)['csrf_token']
    assert api('/api/dashboard')['active']
    assert api('/api/auth/session')['csrf_token']==csrf
    api('/api/auth/logout','POST',{},expected=401,authenticated=False)
    api('/api/subscriptions','POST',{'name':'中文订阅','url':'http://127.0.0.1:29998/subscription.yaml'})
    from urllib.parse import quote
    name=quote('中文订阅',safe='')
    api('/api/subscriptions/'+name+'/activate','POST',{})
    assert api('/api/subscriptions')[0]['active']
    nodes=api('/api/nodes')
    assert any(g['name']=='测试组' for g in nodes['groups']), nodes
    api('/api/nodes/group','POST',{'group':'测试组'})
    api('/api/nodes/select','POST',{'group':'测试组','node':'中文节点'})
    assert json.loads((HOME/'config/config.json').read_text())['selected_nodes']['测试组']=='中文节点'
    api('/api/service/restart','POST',{})
    for _ in range(60):
        if any(g['name']=='测试组' and g['now']=='中文节点' for g in api('/api/nodes')['groups']): break
        time.sleep(.1)
    else: raise AssertionError('selected node was not restored after restart')
    api('/api/sort','POST',{'sort_mode':'a-z'})
    for mode in ['global','direct','rule']: api('/api/mode','POST',{'mode':mode})
    api('/api/subscriptions/'+name+'/refresh','POST',{})
    assert api('/api/subscriptions/refresh-all','POST',{})['success_count']==1
    before=(HOME/'config/config.json').read_bytes()
    fixture.write_text('<html>invalid subscription</html>')
    api('/api/subscriptions/'+name+'/refresh','POST',{},expected=400)
    assert before==(HOME/'config/config.json').read_bytes()
    api('/api/nodes/test','POST',{'node':'中文节点'},expected=400)
    api('/api/nodes/test-all/start','POST',{})
    for _ in range(60):
        progress=api('/api/nodes/test-all/status')
        if not progress['running']:break
        time.sleep(.2)
    assert not progress['running'] and progress['result']['total']>=1, progress
    assert set(api('/api/traffic'))=={'up','down'}
    assert api('/openapi.json')['openapi']=='3.0.3'
    api('/api/proxy/disable','POST',{})
    api('/api/proxy/apply','POST',{'host':'127.0.0.1','port':7897,'no_proxy':'localhost,127.0.0.1'})
    api('/api/proxy/enable','POST',{})
    # Real TUN operates entirely inside the disposable VM/container namespace.
    if pathlib.Path('/dev/net/tun').exists():
        api('/api/network/mode','POST',{'mode':'tun'})
        network=api('/api/network');assert network['tun']['enabled'] and not network['proxy']['enabled']
        tun=run('ip','-d','-j','link','show')
        assert any('mihomo' in x['ifname'].lower() or x.get('linkinfo',{}).get('info_kind')=='tun' for x in json.loads(tun)), tun
        api('/api/network/mode','POST',{'mode':'system'})
        assert api('/api/network')['proxy']['enabled']
    else:
        snapshot=(HOME/'config/config.json').read_bytes()
        api('/api/network/mode','POST',{'mode':'tun'},expected=400)
        assert snapshot==(HOME/'config/config.json').read_bytes()
    # A bad JS script must preserve the prior active configuration.
    script=HOME/'config/global_script.js'
    script.write_text('function main(c) { while(true) {} }')
    before=(HOME/'config/mihomo.yaml').read_bytes()
    api('/api/mode','POST',{'mode':'global'},expected=400)
    assert before==(HOME/'config/mihomo.yaml').read_bytes()
    script.write_text("function main(c){ c['log-level']='debug'; return c; }")
    api('/api/mode','POST',{'mode':'rule'})
    assert 'log-level: warning' in (HOME/'config/mihomo.yaml').read_text()
    script.unlink()
    run('clashtx','logs','clean')
    # Exercise all four pages and a Unicode subscription form through a PTY.
    master,slave=pty.openpty()
    import fcntl,struct,termios
    fcntl.ioctl(slave,termios.TIOCSWINSZ,struct.pack('HHHH',30,100,0,0))
    tui=subprocess.Popen(['clashtx'],stdin=slave,stdout=slave,stderr=slave,env={**os.environ,'TERM':'xterm-256color'})
    os.close(slave); output=bytearray()
    def drain(seconds):
        deadline=time.time()+seconds
        while time.time()<deadline:
            ready,_,_=select.select([master],[],[],.1)
            if ready:
                try: output.extend(os.read(master,65536))
                except OSError:break
    drain(2)
    for key in [b'2',b'3',b'a','终端订阅'.encode(),b'\t',b'http://127.0.0.1:29998/subscription.yaml',b'\x1b',b'4',b'r',b'q']:
        os.write(master,key);drain(.4)
    tui.wait(timeout=15);os.close(master)
    assert tui.returncode==0,output[-2000:]
    text=output.decode(errors='replace')
    assert 'ClashTerminalX' in text and '终端订阅' in text, text[-2000:]
    # Save trace for visual inspection outside the application runtime.
    pathlib.Path('/tmp/clashtx-tui.trace').write_bytes(output)
    api('/api/subscriptions/'+name,'DELETE')
    api('/api/auth/logout','POST',{})
    api('/api/auth/session',expected=401)
finally:
    web.terminate();web.wait(timeout=15)
    provider.terminate();provider.wait(timeout=10)
run('clashtx','stop')
# Port collision must not affect the existing listener.
import socket
listener=socket.socket();listener.bind(('127.0.0.1',19090));listener.listen()
run('clashtx','start',good=False)
assert listener.fileno()>0
listener.close()
print('PASS: CLI, Web contracts, subscriptions, nodes, rollback, authentication, TUI and network')
