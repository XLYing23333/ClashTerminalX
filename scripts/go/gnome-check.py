#!/usr/bin/env python3
"""Real gsettings/D-Bus integration in an isolated remote container."""
import http.cookiejar
import json
import pathlib
import subprocess
import time
import urllib.request

version=(pathlib.Path('/work/internal/app/VERSION').read_text().strip())
evidence=pathlib.Path('/work/build/evidence');evidence.mkdir(parents=True,exist_ok=True)
subprocess.run(['dpkg','-i',f'/work/dist/clashtx_{version}_amd64.deb'],check=True)
subprocess.run(['useradd','-m','tester'],check=True)
uid=subprocess.check_output(['id','-u','tester'],text=True).strip()
subprocess.run(['mkdir','-p','/run/user/'+uid],check=True)
subprocess.run(['chown','tester:tester','/run/user/'+uid],check=True)
subprocess.run(['chmod','700','/run/user/'+uid],check=True)
address='unix:path=/run/user/'+uid+'/bus'
subprocess.run(['runuser','-u','tester','--','dbus-daemon','--session','--address='+address,'--fork','--print-pid'],check=True)
base=['clashtx','--owner-uid',uid]
subprocess.run(base+['mode','system'],check=True)
def setting(schema,key):
    return subprocess.check_output(['runuser','-u','tester','--','env','DBUS_SESSION_BUS_ADDRESS='+address,'XDG_RUNTIME_DIR=/run/user/'+uid,'gsettings','get',schema,key],text=True).strip()
assert setting('org.gnome.system.proxy','mode')=="'manual'"
web=subprocess.Popen(base+['ui','--port','7888'],stdout=subprocess.DEVNULL)
client=urllib.request.build_opener(urllib.request.ProxyHandler({}),urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
csrf=''
def api(path,data):
    r=urllib.request.Request('http://127.0.0.1:7888'+path,json.dumps(data).encode(),headers={'Content-Type':'application/json','X-CSRF-Token':csrf})
    return json.load(client.open(r,timeout=60))
try:
    for _ in range(60):
        try:
            csrf=api('/api/auth/login',{'password':'7897'})['csrf_token'];break
        except Exception:time.sleep(.2)
    assert csrf
    api('/api/proxy/apply',{'host':'127.0.0.1','port':7899,'no_proxy':'localhost'})
    assert setting('org.gnome.system.proxy.http','port')=='7899'
    api('/api/proxy/disable',{})
    assert setting('org.gnome.system.proxy','mode')=="'none'"
    assert not pathlib.Path('/home/tester/.clashtx/config/proxy.env').exists()
    pathlib.Path('/work/build/evidence/gnome-results.json').write_text(json.dumps({'result':'pass','checks':['caller-session','enable','port-settings','disable','shell-environment']},indent=2)+'\n')
    print('PASS: caller gsettings through private D-Bus session')
finally:
    web.terminate();web.wait(timeout=10)
