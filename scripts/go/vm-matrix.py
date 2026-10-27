#!/usr/bin/env python3
"""Run inside the project-owned remote QEMU tooling container, one VM at a time."""
import json
import os
import pathlib
import shlex
import subprocess
import sys
import time
import urllib.request

ROOT=pathlib.Path('/work')
STATE=ROOT/'build/vm'
STATE.mkdir(parents=True,exist_ok=True)
KEY=STATE/'id_ed25519'
if not KEY.exists(): subprocess.run(['ssh-keygen','-q','-t','ed25519','-N','','-f',str(KEY)],check=True)
PUBLIC=(STATE/'id_ed25519.pub').read_text().strip()
SSH=['ssh','-i',str(KEY),'-o','StrictHostKeyChecking=no','-o','UserKnownHostsFile=/dev/null','-o','LogLevel=ERROR','-o','ConnectTimeout=5','-p','2222','root@127.0.0.1']
SCP=['scp','-O','-i',str(KEY),'-o','StrictHostKeyChecking=no','-o','UserKnownHostsFile=/dev/null','-o','LogLevel=ERROR','-P','2222']
VERSION=(ROOT/'internal/app/VERSION').read_text().strip()
RESULTS=ROOT/'build/evidence/vm-results.json'
results=json.loads(RESULTS.read_text()) if RESULTS.exists() else []

def ssh(command,check=True,timeout=300):
    r=subprocess.run(SSH+[command],stdout=subprocess.PIPE,stderr=subprocess.STDOUT,text=True,timeout=timeout)
    if check and r.returncode:raise RuntimeError(command+'\n'+r.stdout)
    return r.stdout,r.returncode

def ready(vm,deadline=360):
    end=time.time()+deadline
    while time.time()<end:
        if vm.poll() is not None:raise RuntimeError('QEMU exited before boot')
        try:
            _,code=ssh('test -f /var/lib/cloud/instance/boot-finished',False,15)
            if code==0:return
        except subprocess.TimeoutExpired:pass
        time.sleep(3)
    raise RuntimeError('guest boot timed out')

def image_url(distro,arch):
    if distro=='debian12':return f'https://cloud.debian.org/images/cloud/bookworm/latest/debian-12-genericcloud-{arch}.qcow2'
    if distro=='debian13':return f'https://cloud.debian.org/images/cloud/trixie/latest/debian-13-genericcloud-{arch}.qcow2'
    version=distro.removeprefix('ubuntu')
    return f'https://cloud-images.ubuntu.com/releases/{version}/release/ubuntu-{version}-server-cloudimg-{arch}.img'

def run_case(distro,arch):
    label=distro+'-'+arch
    folder=STATE/label;folder.mkdir(exist_ok=True)
    image=folder/'base.qcow2'
    if not image.exists():
        print('Downloading',label,flush=True)
        subprocess.run(['curl','-fsSL','--retry','3','--max-time','600',image_url(distro,arch),'-o',str(image)],check=True)
    disk=folder/'disk.qcow2'
    if disk.exists():disk.unlink()
    subprocess.run(['qemu-img','create','-q','-f','qcow2','-F','qcow2','-b',str(image),str(disk)],check=True)
    subprocess.run(['qemu-img','resize','-q',str(disk),'6G'],check=True)
    userdata=folder/'user-data'
    userdata.write_text(f'''#cloud-config
hostname: clashtx-validation
manage_etc_hosts: true
disable_root: false
ssh_pwauth: false
users:
  - name: root
    shell: /bin/bash
    lock_passwd: true
    ssh_authorized_keys: ['{PUBLIC}']
  - name: tester
    shell: /bin/bash
    lock_passwd: true
    sudo: ALL=(ALL) NOPASSWD:ALL
    ssh_authorized_keys: ['{PUBLIC}']
''')
    metadata=folder/'meta-data'
    if not metadata.exists(): metadata.write_text('instance-id: '+label+'-'+str(time.time())+'\nlocal-hostname: clashtx-validation\n')
    seed=folder/'seed.img'
    subprocess.run(['cloud-localds',str(seed),str(userdata),str(metadata)],check=True)
    net=['-netdev','user,id=n0,hostfwd=tcp:127.0.0.1:2222-:22','-device','virtio-net-pci,netdev=n0']
    base=['-m','512','-smp','1','-display','none','-monitor','none','-chardev','socket,id=console,path='+str(folder/'serial.sock')+',server=on,wait=off,logfile='+str(folder/'console.log'),'-serial','chardev:console','-drive',f'file={disk},format=qcow2,if=virtio','-drive',f'file={seed},format=raw,if=virtio']+net
    if arch=='amd64':cmd=['qemu-system-x86_64','-accel','kvm','-cpu','host']+base
    else:cmd=['qemu-system-aarch64','-machine','virt,acpi=off','-cpu','cortex-a72','-accel','tcg','-bios','/usr/share/qemu-efi-aarch64/QEMU_EFI.fd']+base
    logfile=open(folder/'qemu.log','w')
    vm=subprocess.Popen(cmd,stdout=logfile,stderr=subprocess.STDOUT)
    outcome={'distro':distro,'arch':arch,'image':image_url(distro,arch),'started':time.strftime('%Y-%m-%dT%H:%M:%SZ',time.gmtime())}
    try:
        ready(vm,1200 if arch=='arm64' else 240)
        deb=ROOT/f'dist/clashtx_{VERSION}_{arch}.deb'
        subprocess.run(SCP+[str(deb),str(ROOT/'scripts/go/guest-check.py'),'root@127.0.0.1:/root/'],check=True,timeout=180)
        out,_=ssh(f'dpkg -i /root/clashtx_{VERSION}_{arch}.deb && python3 /root/guest-check.py',timeout=3600)
        (folder/'checks.log').write_text(out);print(label,out,flush=True)
        subprocess.run(SCP+['root@127.0.0.1:/tmp/clashtx-tui.trace',str(folder/'tui.trace')],check=True,timeout=60)
        # Validate sudo caller paths separately, and use that same account for boot.
        command="runuser -u tester -- sudo clashtx doctor"
        out,_=ssh(command);doctor=json.loads(out);uid=doctor['uid'];assert doctor['home']=='/home/tester/.clashtx',doctor
        ssh('runuser -u tester -- sudo clashtx start && runuser -u tester -- sudo clashtx mode system && runuser -u tester -- sudo clashtx autostart enable --web && runuser -u tester -- sudo clashtx stop')
        ssh('systemctl poweroff',False,30)
        vm.wait(timeout=120)
        vm=subprocess.Popen(cmd,stdout=logfile,stderr=subprocess.STDOUT)
        ready(vm,1200 if arch=='arm64' else 240)
        out,_=ssh("runuser -u tester -- sudo env CLASHTX_HOME=/home/tester/.clashtx python3 /root/guest-check.py boot",timeout=120)
        print(label,out,flush=True)
        # Upgrade must preserve enabled state and configuration; purge keeps user data.
        ssh(f'dpkg -i /root/clashtx_{VERSION}_{arch}.deb && systemctl is-enabled clashtx-core@{uid}.service',timeout=180)
        out,_=ssh('runuser -u tester -- sudo clashtx status')
        assert json.loads(out)['active'],out
        ssh(f'test -f /home/tester/.clashtx/config/config.json && dpkg --purge clashtx && test -f /home/tester/.clashtx/config/config.json && ! systemctl is-active --quiet clashtx-core@{uid}.service',timeout=180)
        outcome.update(result='pass',checks=['install','core','web','subscriptions','nodes','rollback','auth','TUI','TUN','sudo-home','cold-boot','upgrade','purge'])
    except Exception as exc:
        outcome.update(result='fail',error=str(exc))
        print(label,'FAIL',exc,flush=True)
        try:
            out,_=ssh("cat /tmp/clashtx-web.log; tail -60 /root/.clashtx/cache/logs/mihomo.log; systemctl --no-pager status 'clashtx-*'",False,30)
            (folder/'failure.log').write_text(out);print(out,flush=True)
        except Exception:pass
    finally:
        if vm.poll() is None:
            vm.terminate()
            try:vm.wait(timeout=15)
            except subprocess.TimeoutExpired:vm.kill();vm.wait()
        logfile.close()
        results[:]=[r for r in results if not(r['distro']==distro and r['arch']==arch)]+[outcome]
        RESULTS.write_text(json.dumps(results,indent=2)+'\n')
        # Keep images and traces after a failed check so it can be diagnosed.
        if outcome['result']=='pass':disk.unlink();image.unlink()
    return outcome['result']=='pass'

cases=[(d,a) for d in ['debian12','ubuntu22.04'] for a in ['amd64','arm64']]
if len(sys.argv)>1:cases=[tuple(x.split(':')) for x in sys.argv[1:]]
for distro,arch in cases:
    if not run_case(distro,arch):sys.exit(1)
