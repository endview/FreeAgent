"""Local administrator only. Never proxy the Owner TCP listener."""
import argparse
import fcntl
import grp
import hashlib
import http.client
import ipaddress
import json
import os
from pathlib import Path
import re
import socket
import ssl
import subprocess
import sys
import tempfile
import time
from urllib.parse import urlsplit

CADDY = '/usr/bin/caddy'


def require(ok, message):
    if not ok:
        raise ValueError(message)


def call(*args, answer=None):
    return subprocess.run(args, check=True, input=answer, text=True, capture_output=True, timeout=45).stdout


def write(path, text, mode=0o600):
    with tempfile.NamedTemporaryFile(mode='w', dir=path.parent, delete=False) as out:
        out.write(text)
        out.flush()
        os.fsync(out.fileno())
    os.chmod(out.name, mode)
    os.replace(out.name, path)


def endpoint(origin, bind, port=None):
    url = urlsplit(origin)
    require(url.scheme == 'https' and url.netloc and origin == 'https://' + url.netloc
            and re.fullmatch(r'[a-z0-9.-]+(?::[0-9]+)?', url.netloc), '请指定不含路径的 HTTPS 域名或 IP')
    host = url.hostname
    require(host not in ('0.0.0.0','localhost') and not host.startswith('-'), '不能使用监听地址作为访问域名')
    if port is None:
        port = url.port if url.port is not None else 8443
    require(1024 <= port <= 65535 and url.port in (None,port), 'HTTPS 端口无效或冲突')
    return f'https://{host}:{port}', str(ipaddress.IPv4Address(bind)), port


def gateway_config(host, bind, sock, cred):
    return f"""{{
    admin off
    auto_https off
    servers {{
        protocols h1 h2
    }}
}}
{host} {{
    bind {bind}
    tls {cred}/chain.pem {cred}/key.pem
    reverse_proxy unix/{sock} {{
        header_up X-FreeAgent-Client-IP {{remote_host}}
        header_up X-FreeAgent-Proxy-Proto https
        header_up -X-FreeAgent-Key
        header_up -X-FreeAgent-Attach
        header_up -X-FreeAgent-WebUI
        header_up -X-FreeAgent-Web-Session
        header_up -X-FreeAgent-Web-Challenge
        flush_interval -1
    }}
}}
"""

def verify_tls(origin, address, port):
    host = urlsplit(origin).hostname
    target = '127.0.0.1' if address == '0.0.0.0' else address
    context = ssl.create_default_context()
    with socket.create_connection((target,port),timeout=3) as conn:
        with context.wrap_socket(conn,server_hostname=host) as stream:
            stream.sendall(f"GET /api/settings HTTP/1.1\r\nHost: {host}:{port}\r\nConnection: close\r\n\r\n".encode())
            response = http.client.HTTPResponse(stream)
            response.begin()
            require(response.status in (401,403), '未通过匿名请求拒绝检查')


def provision(args, unit, user, manager):
    service = unit+'-https'
    require(re.fullmatch(r'[a-z_][a-z0-9_-]{1,23}',unit), '直连服务名过长')
    base = Path('/etc/freeagent')
    definition = Path('/etc/systemd/system')/(service+'.service')
    record = base/(service+'.json')
    config = base/(service+'.caddy')
    state = Path('/var/lib')/unit/'data/Harness-pg-v1/config.json'
    previous = json.loads(state.read_text())['public_web']
    saved = json.loads(record.read_text()) if record.exists() else {}
    group = unit+'-public'
    sock = f'/run/{group}/web.sock'
    require((not saved and not (previous['enabled'] or previous['origin'])) or
            (saved and previous['origin'] == saved['origin'] and previous['socket']==sock),
            '已有反代或地址不一致，未改变现有入口。')
    for path in (definition,config):
        require(not path.is_symlink() and ((not saved and not path.exists()) or
                (saved and path.is_file() and hashlib.sha256(path.read_bytes()).hexdigest()==saved[path.name])),
                '发现未登记或被手动修改的网关文件')
    if args.disable_direct:
        require(saved and not args.direct_https, '未找到本服务管理的直连入口')
        if not args.check:
            call('systemctl','disable','--now',service)
            call(manager,'public','disable',answer='y\n')
        return

    origin, bind, port = endpoint(args.public_origin or '',args.https_bind,args.https_port)
    require(not saved or saved['origin']==origin,'更改已登记域名须先核对原代理配置')
    require(Path(CADDY).is_file(), '需要 /usr/bin/caddy，本机入口保留')
    for path in (args.tls_cert, args.tls_key_file):
        require(path and re.fullmatch(r'/[A-Za-z0-9_./-]+',path) and Path(path).is_file() and
                Path(path).stat().st_uid==0 and not Path(path).stat().st_mode & 0o022,'证书或密钥路径、属主或权限不安全')
    require(not Path(args.tls_key_file).stat().st_mode & 0o007, '私钥不能对其他用户开放')
    pair = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    pair.load_cert_chain(args.tls_cert,args.tls_key_file,password=lambda:b'')
    hostname = urlsplit(origin).hostname
    try:
        ipaddress.ip_address(hostname)
        verify = '-verify_ip'
    except ValueError:
        verify = '-verify_hostname'
    call('openssl','verify','-purpose','sslserver',verify,hostname,'-untrusted',args.tls_cert,args.tls_cert)
    if not saved:
        with socket.socket() as probe:
            probe.bind((bind,port))
    if args.check:
        print(f'证书检查通过：{origin}，拟监听 {bind}:{port}。未修改防火墙。')
        return
    runtime = f'/etc/systemd/system/{unit}.service.d'
    dropin = Path(runtime)/'freeagent-direct.conf'
    require(not Path(runtime).is_symlink() and not dropin.is_symlink(), '不能使用链接目录')
    special = f'[Service]\nRuntimeDirectory={group}\nSupplementaryGroups={group}\n'
    if dropin.exists():
        require(dropin.read_text()==special, '当前服务另有运行目录设置')
    active = subprocess.run(['systemctl','is-active','--quiet',unit]).returncode == 0
    if active and (not previous['enabled'] or not dropin.exists()):
        require(args.first_start,'请在空闲时停止本机服务，再执行配置。')
    try:
        grp.getgrnam(group)
        require(saved or dropin.exists(), '专用代理组已存在，请核对已有代理')
    except KeyError:
        call('groupadd','--system',group)
    Path(runtime).mkdir(exist_ok=True)
    write(dropin,special,0o644)
    service_text=f"""[Unit]
After={unit}.service
Requires={unit}.service
PartOf={unit}.service
[Service]
DynamicUser=yes
RuntimeDirectory={service}
RuntimeDirectoryMode=0700
Environment=HOME=/run/{service}
SupplementaryGroups={group}
LoadCredential=chain.pem:{args.tls_cert}
LoadCredential=key.pem:{args.tls_key_file}
LoadCredential=Caddyfile:{config}
ExecStartPre=/usr/bin/openssl x509 -in %d/chain.pem -noout -checkend 0
ExecStartPre={CADDY} validate --config %d/Caddyfile --adapter caddyfile
ExecStart={CADDY} run --config %d/Caddyfile --adapter caddyfile
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
Restart=on-failure
[Install]
WantedBy=multi-user.target
"""
    old = {path:path.read_text() if path.exists() else None for path in (definition,config,record)}
    previously_running = bool(saved and subprocess.run(['systemctl','is-active','--quiet',service]).returncode==0)
    try:
        write(config,gateway_config(origin,bind,sock,f'/run/credentials/{service}.service'))
        write(definition,service_text,0o644)
        call('systemctl','daemon-reload')
        if not previous['enabled']:
            call(manager,'public','enable','--origin',origin,'--socket',sock,'--socket-group',group,answer='y\n')
            call('systemctl','restart',unit)
        for i in range(100):
            if Path(sock).is_socket(): break
            time.sleep(.2)
        require(Path(sock).is_socket(),'受限 socket 未就绪')
        call('systemctl','restart',service)
        for i in range(25):
            try:
                verify_tls(origin,bind,port)
                break
            except OSError:
                if i==24: raise
                time.sleep(.2)
        write(record,json.dumps({'origin':origin,**{p.name:hashlib.sha256(p.read_bytes()).hexdigest() for p in (definition,config)}}))
        call('systemctl','enable',service)
    except Exception:
        call('systemctl','disable','--now',service)
        for path,content in old.items():
            if content is None:
                path.unlink(missing_ok=True)
            else:
                write(path,content,0o644 if path==definition else 0o600)
        call('systemctl','daemon-reload')
        if not previous['enabled']:
            call(manager,'public','configure','--policy-json',json.dumps(previous),answer='y\n')
        if previously_running:
            call('systemctl','start',service)
        raise
    print(f'HTTPS：{origin}/（本机验证通过；外部可达性待核对，未修改防火墙）',file=sys.stderr)

def main():
    unit, user, manager = sys.argv[1:4]
    parser = argparse.ArgumentParser(allow_abbrev=False)
    parser.add_argument('--direct-https',action='store_true')
    parser.add_argument('--disable-direct',action='store_true')
    parser.add_argument('--check',action='store_true')
    parser.add_argument('--public-origin')
    parser.add_argument('--https-bind',default='0.0.0.0')
    parser.add_argument('--https-port',type=int)
    parser.add_argument('--tls-cert')
    parser.add_argument('--tls-key-file')
    args = parser.parse_args(sys.argv[4:])
    args.first_start = False
    require(os.geteuid()==0 and re.fullmatch(r'[a-z_][a-z0-9_-]{1,30}',unit),'需要本机管理员权限')
    if not args.direct_https and not args.disable_direct:
        require(len(sys.argv)==4 or args.check and len(sys.argv)==5, '请明确指定 --direct-https 或 --disable-direct')
        print(call(manager,'public','status'))
        return
    with open('/run/freeagent-install-'+unit+'.lock','a') as lock:
        fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
        provision(args,unit,user,manager)


if __name__=='__main__':
    try:
        main()
    except (ValueError, OSError, subprocess.SubprocessError) as error:
        sys.exit(str(error) if isinstance(error,ValueError) else 'HTTPS 配置失败，请核对证书、服务、socket 和网关日志。')
