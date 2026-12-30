#!/usr/bin/env python3
"""Exercise the release bootstrap on a disposable systemd runner, never a production host."""
import argparse
import hashlib
import http.client
import http.cookies
import ssl
import importlib.util
from types import SimpleNamespace
import json
import os
import pty
from pathlib import Path
import pwd
import re
import secrets
import select
import shutil
import socket
import subprocess
import tempfile
import tarfile
import time

from release_package import render_installer


def interactive(args, script, tmp):
    # Shell input is a pipe. Only the controlling terminal can answer the prompt.
    pid, master = pty.fork()
    if pid == 0:
        os.chdir(tmp)
        with tempfile.TemporaryFile() as pipe:
            pipe.write(script)
            pipe.seek(0)
            os.dup2(pipe.fileno(), 0)
            os.execvp(args[0], args)
        os._exit(1)
    output = bytearray()
    answered = False
    network = False
    try:
        while select.select([master], [], [], 60)[0]:
            try:
                block = os.read(master, 4096)
            except OSError:
                break
            if not block:
                break
            output.extend(block)
            if b'[Y/n]' in output and not answered:
                os.write(master, b'\n')
                answered = True
            if b'[y/N]' in output and not network:
                os.write(master,b'\n')
                network = True
    finally:
        os.close(master)
        _, status = os.waitpid(pid, 0)
    assert status == 0 and output.count(b'[Y/n]') == 1 and output.count(b'[y/N]') == 1
    passwords = re.findall('初始密码：([A-Za-z0-9_-]{32})', output.decode())
    assert len(passwords) == 1 and b'127.0.0.1:18765/' in output
    print('PASS: WebUI by default, no direct listener and one-time admin password')
    return passwords[0]


def login(port, password):
    headers = {'X-FreeAgent-WebUI':'1', 'Origin':f'http://127.0.0.1:{port}', 'Content-Type':'application/json'}

    def api(path, body=None):
        conn = http.client.HTTPConnection('127.0.0.1', port, timeout=4)
        try:
            conn.request('POST' if body else 'GET', '/api/'+path,
                         json.dumps(body) if body else None, headers)
            result = conn.getresponse()
            assert result.status == 200, (path, result.status)
            for key in ('X-FreeAgent-Web-Challenge','X-FreeAgent-Web-Session'):
                if result.getheader(key):
                    headers[key] = result.getheader(key)
            return json.load(result)
        finally:
            conn.close()

    assert not api('public/session')['authenticated']
    result = api('public/login', {'username':'admin', 'password':password})
    assert result['authenticated']
    headers['X-FreeAgent-CSRF'] = result['csrf']
    assert api('settings')


def exercise(archive, script, tmp, webui, resume=False, gateway=None):
    name = 'fa-qa-' + secrets.token_hex(6)
    prefix, state = Path('/opt')/name, Path('/var/lib')/name
    manager = Path('/usr/local/bin')/name
    unit = Path('/etc/systemd/system')/(name+'.service')
    env = Path('/etc/freeagent')/(name+'.env')
    lock = Path('/run')/('freeagent-install-'+name+'.lock')
    password_file = tmp/'initial'
    files = (manager, unit, env, env.with_suffix('.env.example'), lock)
    if any(os.path.lexists(p) for p in (*files, prefix, state)) or any(u.pw_name == name for u in pwd.getpwall()):
        raise RuntimeError('test name collision')
    with socket.socket() as probe:
        probe.bind(('127.0.0.1',0))
        port = probe.getsockname()[1]
    args = ['sh','-s','--','--archive',str(archive),'--deps=check','--unit',name,'--user',name,
            '--prefix',str(prefix),'--manager',str(manager),'--port',str(port)]
    args += ['--webui','--admin-password-file',str(password_file)] if webui else ['--no-webui']

    def install(*flags, expected=0):
        result = subprocess.run([*args,*flags], input=script, capture_output=True, cwd=tmp, timeout=110)
        if password_file.exists() and password_file.stat().st_size:
            assert password_file.read_bytes().strip() not in result.stdout + result.stderr
        if result.returncode != expected:
            raise RuntimeError(result.stderr.decode(errors='replace')[-1100:])
        return result.stdout

    had_config = env.parent.exists()
    try:
        database = state/'data/Harness-pg-v1/postgres.json'
        if resume:
            assert hashlib.file_digest(archive.open('rb'),'sha256').hexdigest() == (
                '47679839f589830c4b5c5f70998e5c1eddf4e3d52a4fdb41bb6bf86c4b11324e')
            with tarfile.open(archive) as bundle:
                bundle.extractall(tmp, filter='data')
            package = tmp / archive.name.removesuffix('.tar.gz')
            old = subprocess.run(['python3',package/'deploy/install-server.py','--package',package,
                                  *args[6:]], cwd=tmp, capture_output=True, timeout=60)
            assert old.returncode and b'/data: permission denied' in old.stderr
            original = json.loads(database.read_bytes())['core_id']
            assert json.loads(install('--check'))['changes_made'] is False
        else:
            assert json.loads(install('--check'))['changes_made'] is False
            assert not any(os.path.lexists(p) for p in (*files, prefix, state))
        if webui and not resume:
            password = interactive(args[:-3], script, tmp)
            assert not password_file.exists()
        else:
            assert json.loads(install())['started']
        if resume:
            assert json.loads(database.read_bytes())['core_id'] == original
            print('PASS: recovered original dev.5 permission failure with the same Core')
        assert env.stat().st_mode & 0o777 == 0o600
        assert password_file.exists() == resume
        script_status = json.loads(install('--check'))
        assert script_status['phase'] == 'ready' and script_status['active']
        if webui:
            if resume:
                password = password_file.read_text().strip()
            login(port, password)
        if gateway:
            check_gateway(tmp,name,manager,password,gateway)
        install()
        subprocess.run(['systemctl','restart',name], check=True)
        for attempt in range(60):
            check = subprocess.run([manager,'owner','status'], capture_output=True)
            if check.returncode == 0 and json.loads(check.stdout).get('running'):
                break
            time.sleep(.25)
        else:
            raise RuntimeError('Owner unavailable after restart')
        if webui:
            login(port, password)
        subprocess.run(['systemctl','stop',name], check=True)
        install(expected=1)
        assert not json.loads(install('--check'))['active']
        print('PASS: native install, re-run, restart and intentional stop; WebUI:', webui)
    finally:
        if gateway:
            service=name+'-https'
            definition=unit.parent/(service+'.service')
            if definition.exists():
                subprocess.run(['systemctl','disable','--now',service],capture_output=True)
                definition.unlink()
            drop=unit.parent/(name+'.service.d/freeagent-direct.conf')
            if drop.exists():
                drop.unlink()
                drop.parent.rmdir()
            for suffix in ('.caddy','.json'):
                (env.parent/(service+suffix)).unlink(missing_ok=True)
            subprocess.run(['groupdel',name+'-public'],capture_output=True)
        if unit.exists():
            subprocess.run(['systemctl','disable','--now',name],check=True)
        for path in files:
            path.unlink(missing_ok=True)
        if not had_config and env.parent.exists() and not any(env.parent.iterdir()):
            env.parent.rmdir()
        subprocess.run(['systemctl','daemon-reload'],check=True)
        if any(u.pw_name == name for u in pwd.getpwall()):
            subprocess.run(['userdel',name],check=True)
        for path in (prefix, state):
            if path.exists() and path.resolve() == path and path.name == name:
                shutil.rmtree(path)


def check_gateway(tmp,name,manager,password,gateway):
    path=Path('/opt')/name/'current/deploy/web_gateway.py'
    spec=importlib.util.spec_from_file_location('gateway',path)
    adapter=importlib.util.module_from_spec(spec)
    spec.loader.exec_module(adapter)
    adapter.CADDY=str(gateway.resolve(strict=True))
    cert=str(tmp/'chain.pem')
    key=str(tmp/'key.pem')
    subprocess.run(['openssl','req','-new','-x509','-nodes','-newkey','rsa:2048','-keyout',key,'-out',cert,'-subj','/CN=127.0.0.1','-addext','subjectAltName=IP:127.0.0.1','-days','1'],check=True,capture_output=True)
    os.environ['SSL_CERT_FILE']=cert
    with socket.socket() as s:
        s.bind(('127.0.0.1',0))
        port=s.getsockname()[1]
    args=SimpleNamespace(first_start=True,check=False,disable_direct=False,direct_https=True,https_bind='127.0.0.1',https_port=port,public_origin=f'https://127.0.0.1:{port}',tls_cert=cert,tls_key_file=key)
    print('TEMP SERVICE',name)
    adapter.provision(args,name,name,str(manager))
    cookies={}
    def request(endpoint,body=None):
        c=http.client.HTTPSConnection('127.0.0.1',port,timeout=4,context=ssl.create_default_context(cafile=cert))
        c.request('POST' if body else 'GET','/api/'+endpoint, json.dumps(body) if body else None,{'Content-Type':'application/json','Origin':args.public_origin,'Cookie':'; '.join(k+'='+v for k,v in cookies.items())})
        response=c.getresponse()
        assert response.status==200,(endpoint,response.status)
        for k,v in response.getheaders():
            if k.lower()=='set-cookie':
                for key,cookie in http.cookies.SimpleCookie(v).items():cookies[key]=cookie.value
        result=json.load(response)
        c.close()
        return result
    assert not request('public/session')['authenticated']
    assert request('public/login',dict(username='admin',password=password))['authenticated']
    assert request('settings')
    args.disable_direct=True
    args.direct_https=False
    adapter.provision(args,name,name,str(manager))
    print('PASS: isolated gateway TLS, public login, settings and disable direct')


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--archive',type=Path,required=True)
    parser.add_argument('--sha256',required=True)
    parser.add_argument('--resume-dev5',action='store_true')
    parser.add_argument('--caddy',type=Path,help='also test HTTPS with this trusted system Caddy binary')
    args = parser.parse_args()
    archive = args.archive.resolve(strict=True)
    script = render_installer(archive.name.removeprefix('FreeAgent-').removesuffix('-linux-amd64-portable.tar.gz'), args.sha256)
    if os.geteuid() != 0 or not __debug__:
        raise SystemExit('Requires root on an isolated test runner with assertions enabled')
    for enabled in (False, True):
        with tempfile.TemporaryDirectory(prefix='fa-systemd-test-') as folder:
            exercise(archive, script, Path(folder), enabled, gateway=args.caddy if enabled else None)
    if args.resume_dev5:
        with tempfile.TemporaryDirectory(prefix='fa-systemd-test-') as folder:
            exercise(archive, script, Path(folder), True, True)
