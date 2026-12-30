#!/usr/bin/env python3
"""Explicit Debian/systemd installation. Never removes user data or overwrites unknown units."""
import argparse
import hashlib
import http.client
import json
import os
from pathlib import Path
try:
    import pwd
    import grp
except ImportError:  # --help and package-verification tests also work on Windows.
    pwd = grp = None
import re
import secrets
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import uuid
sys.dont_write_bytecode = True  # Keep an extracted, checksummed release clean.
from server_environment import read_environment

INSTALL_ROOT = Path('/opt')
MANAGER_ROOT = Path('/usr/local/bin')
UNIT_ROOT = Path('/etc/systemd/system')
STATE_ROOT = Path('/var/lib')
RUNTIME_ROOT = Path('/run')
CONFIG_ROOT = Path('/etc/freeagent')
SERVICE_PATH = '/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin'
# Set only in the standalone install.sh built alongside a clean release.
PINNED_RELEASE = None
MANAGER_SOURCE = None


def environment_settings(state):
    return {'FREEAGENT_DATA_DIR': str(state/'data/Harness-pg-v1'),
            'FREEAGENT_KEYS_FILE': str(state/'keys.json'),
            'XDG_CACHE_HOME': str(state/'cache'), 'HOME': str(state), 'PATH': SERVICE_PATH}


def environment_path(args):
    return CONFIG_ROOT / (args.unit + '.env')


def configure_environment(args, fixed, *, create=False):
    path = environment_path(args)
    if CONFIG_ROOT.is_symlink() or (CONFIG_ROOT.exists() and
            (not CONFIG_ROOT.is_dir() or CONFIG_ROOT.stat().st_uid != 0 or CONFIG_ROOT.stat().st_mode & 0o077)):
        refuse('配置目录权限不安全。', '请核对 ' + str(CONFIG_ROOT) + '，应由 root 管理，权限 0700。')
    if not os.path.lexists(path):
        if not create:
            return fixed
        CONFIG_ROOT.mkdir(mode=0o700, exist_ok=True)
        sample = ('# FreeAgent: managed paths. No passwords or keys.\n' +
                  ''.join(f'{key}={value}\n' for key, value in fixed.items()) +
                  'NO_PROXY=localhost,127.0.0.1,::1\n# HTTPS_PROXY=http://127.0.0.1:7890\n')
        atomic_text(path, sample, 0o600)
        if not os.path.lexists(path.with_suffix('.env.example')):
            atomic_text(path.with_suffix('.env.example'), sample, 0o600)
    try:
        return read_environment(path, fixed)
    except (ValueError, OSError):
        refuse('环境文件内容或权限无效：' + str(path), '请核对示例和文件权限（root:root 0600），不要在环境文件中填写密钥。')


def refuse(message, action):
    raise SystemExit(message + '\nNext: ' + action)


def ensure_dependencies(args):
    tools = {'tar': 'tar', 'gzip': 'gzip', 'env': 'coreutils', 'runuser': 'util-linux',
             'useradd': 'passwd'}
    if not getattr(args, 'archive', None):
        tools['curl'] = 'curl'
    if args.public_proxy_user:
        tools.update(groupadd='passwd', usermod='passwd')
    missing = sorted({package for tool, package in tools.items() if not shutil.which(tool)})
    if not missing:
        return
    packages = ' '.join(missing)
    if (args.check or getattr(args, 'deps', 'auto') == 'check' or not shutil.which('apt-get')
            or not Path('/etc/debian_version').is_file()
            or not Path('/etc/debian_version').read_text().startswith('12.')):
        refuse('缺少部署依赖：' + packages, '请先安装依赖：apt-get install ' + packages)
    print('正在补齐 Debian 基础依赖：' + packages, file=sys.stderr)
    run('apt-get', '-o', 'DPkg::Lock::Timeout=15', '-o', 'Acquire::Retries=1',
        'install', '-y', '--no-remove', '--no-install-recommends', *missing,
        stdout=sys.stderr, env={**os.environ, 'DEBIAN_FRONTEND': 'noninteractive'})
    if not all(shutil.which(tool) for tool in tools):
        refuse('依赖安装后仍无法找到所需命令。', '请检查系统 PATH 和软件源。')


def check_storage(state, prefix, manifest, fresh):
    # The archive is already extracted. Count the additional release copy and
    # initial database reserve together on hosts sharing one filesystem.
    volumes = {}
    for path, size in ((prefix, sum(entry['bytes'] for entry in manifest['files'])),
                       (state, (1 << 30) if fresh else 0)):
        base = next(p for p in (path, *path.parents) if p.is_dir())
        device = base.stat().st_dev
        volumes[device] = volumes.get(device, 0) + size
        if shutil.disk_usage(base).free < volumes[device]:
            refuse(f'磁盘空间不足：{base}', '释放空间后重试，首次安装需为数据额外预留 1 GiB。')
        if hasattr(os, 'statvfs'):
            fs = os.statvfs(base)
            if fs.f_flag & os.ST_RDONLY or (path == prefix and fs.f_flag & os.ST_NOEXEC):
                refuse('挂载限制阻止安装：' + str(base), '请检查只读或 noexec 挂载选项。')


def installation_path(value, root):
    path = Path(value).absolute()
    if '..' in path.parts or not path.is_relative_to(root) or path == root:
        refuse('Invalid installation path: ' + str(path), 'Choose an absolute path below ' + str(root) + ' without .. components.')
    for part in (path, *path.parents):
        if part.is_symlink():
            refuse('Installation path contains a symbolic link: ' + str(part), 'Choose a real directory/path; no installation files were changed.')
    systemd(path)
    return path


def verify_package(package, *, instance_state=None):
    # Only installed copies may have the exact managed link, never a source archive.
    link = package / 'data'
    linked = instance_state is not None and link.is_symlink()
    if linked and (link.readlink() != instance_state or not instance_state.is_dir()
                   or instance_state.resolve() != instance_state):
        refuse('Unexpected installed data link.', 'Review the instance-state path before retrying.')
    if (not linked and os.path.lexists(link)) or os.path.lexists(package / 'workspace'):
        refuse('Package already contains user data.', 'Extract a clean release into a new directory; keep the current data where it is.')
    manifest_path = package / 'manifest.json'
    if manifest_path.is_symlink() or not manifest_path.is_file() or manifest_path.stat().st_size > 1 << 20:
        refuse('Unsafe or oversized package manifest.', 'Extract a fresh portable release into a new directory.')
    manifest = json.loads(manifest_path.read_text())
    if (manifest['target'] != 'linux/amd64' or manifest['source_dirty'] is not False
            or not re.fullmatch(r'v[0-9][A-Za-z0-9.+-]*', manifest['candidate'])
            or not re.fullmatch(r'[0-9a-f]{40}', manifest['source_base_commit'])
            or not manifest['data_format'] == 'Harness-pg-v1'):
        refuse('Package is not a clean Linux amd64 release.', 'Download the Linux portable release and verify its published SHA-256.')
    if not isinstance(manifest['files'], list) or not 1 <= len(manifest['files']) <= 2048:
        refuse('Invalid package file inventory.', 'Extract a fresh portable release.')
    hashes = {}
    for record in manifest['files']:
        name = record['path']
        if (not isinstance(name, str) or '\\' in name or any(ord(c) < 32 for c in name)
                or Path(name).is_absolute() or '..' in Path(name).parts or Path(name).as_posix() != name
                or name in hashes or name in ('manifest.json', 'SHA256SUMS.txt')):
            refuse('Unsafe or duplicate payload path.', 'Extract a fresh portable release.')
        path = package / name
        if not path.resolve().is_relative_to(package) or not path.is_file() or path.is_symlink():
            refuse('Missing or unsafe package file: ' + name, 'Extract the complete portable release without changing its files.')
        if not re.fullmatch(r'[0-9a-f]{64}', record['sha256']) or path.stat().st_size != record['bytes']:
            refuse('Package size or digest metadata differs: ' + name, 'Download and verify the release again.')
        with path.open('rb') as source:
            hashes[name] = hashlib.file_digest(source, 'sha256').hexdigest()
        if hashes[name] != record['sha256']:
            refuse('Package integrity failure: ' + name, 'Download and verify the release again.')
    if not {'FreeAgent', 'bin/freeagent'}.issubset(hashes):
        refuse('Package does not declare its required executables.', 'Use the complete Linux portable release.')
    expected = set(hashes) | {'manifest.json', 'SHA256SUMS.txt'}
    actual = set()
    for count, path in enumerate(package.rglob('*'), 1):
        if linked and path == link:
            continue
        if count > 8192:
            refuse('Package inventory exceeds the portable release limit.', 'Use a clean extracted portable release.')
        if path.is_symlink() or not (path.is_dir() or path.is_file()):
            refuse('Package contains a link or special file.', 'Use a clean extracted portable release.')
        if path.is_file():
            actual.add(path.relative_to(package).as_posix())
    if actual != expected:
        refuse('Package contains missing or additional files/user data.', 'Extract a clean release into a new directory; keep existing user data in its current location.')
    hashes['manifest.json'] = hashlib.sha256(manifest_path.read_bytes()).hexdigest()
    checksums = package / 'SHA256SUMS.txt'
    if checksums.stat().st_size > 1 << 20:
        refuse('Oversized package checksum list.', 'Extract a fresh portable release.')
    declared = {}
    for line in checksums.read_text().splitlines():
        digest, name = line.split('  ', 1)
        if name in declared:
            refuse('Duplicate package checksum entry.', 'Extract a fresh portable release.')
        declared[name] = digest
    if declared != hashes:
        refuse('Package checksum list differs from its payload.', 'Download and verify the release again.')
    return manifest


def check_incomplete_install(prefix, target, state, manifest, account):
    # A failed first setup has no receipt. Do not adopt an arbitrary prefix.
    releases = prefix / 'releases'
    data = state / 'data' / manifest['data_format']
    if (account is None or not target.is_dir() or set(prefix.iterdir()) != {releases}
            or set(releases.iterdir()) != {target}
            or not all(p.is_file() and not p.is_symlink() and p.stat().st_uid == account.pw_uid
                       for p in (data/'config.json', data/'postgres.json'))
            or os.path.lexists(data/'postgresql/postmaster.pid')):
        refuse('Cannot verify an interrupted first installation.',
               'Use --resume only with the original package, stopped database and matching service identity.')
    for path in (prefix, releases, target, *target.rglob('*')):
        if path == target/'data' and path.is_symlink():
            continue  # verify_package checks the exact link destination.
        if path.is_symlink() or path.stat().st_uid != 0 or path.stat().st_mode & 0o022:
            refuse('Unsafe ownership or permissions on installed files.',
                   'Review the interrupted installation; no files were changed.')


def installed_port(state, fallback):
    path = state/'data/Harness-pg-v1/config.json'
    if not path.is_file() or path.is_symlink() or path.stat().st_size > 16<<20:
        refuse('无法读取已有服务配置。', '请先核对 ' + str(path))
    port = json.loads(path.read_text()).get('server', {}).get('port') or fallback
    if type(port) != int or not 1 <= port <= 65535:
        refuse('已有服务的端口无效。', '请核对本机监听配置。')
    return port


def preflight(args):
    if sys.platform != 'linux' or pwd is None:
        refuse('The server installer requires Linux with systemd.', 'Use the Windows portable launcher on Windows.')
    if os.geteuid() != 0:
        refuse('Run the installer or --check as root; the installed service runs as its dedicated user.', 'Rerun this command with sudo.')
    if os.uname().machine not in ('x86_64', 'amd64'):
        refuse('This release requires Linux amd64.', 'Use a supported amd64 host.')
    for value in (args.user, args.unit):
        if not re.fullmatch(r'[a-z_][a-z0-9_-]{1,30}', value):
            refuse('Invalid user/unit name.', 'Use 2-31 lowercase letters, digits, underscores or hyphens, starting with a letter or underscore.')
    if not 1 <= args.port <= 65535:
        refuse('Invalid loopback port.', 'Choose a port from 1 to 65535.')
    required = ['systemctl', 'systemd-analyze', 'runuser', 'useradd']
    if args.public_proxy_user:
        required += ['groupadd', 'usermod']
    missing = [name for name in required if shutil.which(name) is None]
    if missing or not (RUNTIME_ROOT / 'systemd/system').is_dir():
        refuse('Missing systemd/service prerequisites: ' + (', '.join(missing) or 'systemd runtime'), 'Use Debian with running systemd and install systemd, util-linux and passwd; otherwise use portable mode.')
    package = Path(args.package).resolve()
    prefix, manager = installation_path(args.prefix, INSTALL_ROOT), installation_path(args.manager, MANAGER_ROOT)
    if not manager.parent.is_dir():
        refuse('Management-command parent directory does not exist.', 'Create/review ' + str(manager.parent) + ' before installing.')
    manifest = verify_package(package)
    unit = UNIT_ROOT / (args.unit + '.service')
    receipt = prefix / '.freeagent-install.json'
    if unit.is_symlink() or receipt.is_symlink() or (receipt.exists() and (not receipt.is_file() or receipt.stat().st_size > 1 << 20)):
        refuse('Unit or install receipt is unsafe or oversized.', 'Review the existing installation; no files were changed.')
    owned = json.loads(receipt.read_text()) if receipt.exists() else None
    if owned is not None and not isinstance(owned, dict):
        refuse('Invalid installation receipt.', 'Review the saved receipt before updating; no files were changed.')
    resume = getattr(args, 'resume', False)
    if resume and (receipt.exists() or unit.exists() or manager.exists() or not prefix.is_dir()):
        refuse('This is not an interrupted first installation.', 'Check paths and omit --resume for a normal install or update.')
    if (unit.exists() or manager.exists() or prefix.exists()) and not owned and not resume:
        refuse('Unknown installation paths already exist.', 'Choose unused --prefix, --unit and --manager paths; existing files were not overwritten.')
    identity = {'user': args.user, 'unit': args.unit, 'prefix': str(prefix), 'manager': str(manager)}
    if owned and any(owned.get(k) != v for k, v in identity.items()):
        refuse('Existing installation identity differs.', 'Repeat the original user, unit, prefix and manager options.')
    if owned and (not unit.is_file() or unit.read_text() != owned['unit_text']):
        refuse('Unit is missing or has local edits.', 'Review the unit and the saved installation receipt before updating.')
    if owned and (not manager.is_file() or manager.read_text() != owned.get('manager_text')):
        refuse('Management command is missing or has local edits.', 'Review the manager and the saved installation receipt before updating.')
    if owned and subprocess.run(['systemctl', 'is-active', '--quiet', args.unit]).returncode == 0:
        refuse('Installed service is active.', 'Create and verify an online backup, then run systemctl stop ' + args.unit + ' and repeat --check before updating.')
    if owned and getattr(args, 'preserve_port', False):
        args.port = installed_port(STATE_ROOT / args.unit, args.port)
    with socket.socket() as probe:
        if os.name == 'posix':
            # Match the Go listener: stopped connections in TIME_WAIT do not
            # make a port occupied. A live TCP listener still prevents binding.
            probe.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        try:
            probe.bind(('127.0.0.1', args.port))
        except OSError:
            refuse('Loopback port is occupied.', 'Choose a free --port or stop the process using it; no service was changed.')
    try:
        account = pwd.getpwnam(args.user)
    except KeyError:
        account = None
    if account and (account.pw_uid == 0 or account.pw_gecos != 'FreeAgent service'):
        refuse('Refusing to reuse an unrelated account.', 'Choose an unused dedicated --user name.')
    state = STATE_ROOT / args.unit
    configure_environment(args, environment_settings(state))
    if owned and owned.get('environment') and not environment_path(args).is_file():
        refuse('已安装的环境文件丢失。', '请从备份恢复 ' + str(environment_path(args)))
    check_storage(state, prefix, manifest, not (owned or resume))
    for path in (state, state/'workspace', state/'data', state/'cache', state/'instance-state',
                 state/'data'/manifest['data_format']):
        if path.is_symlink() or (path.exists() and (not path.is_dir() or account is None or path.stat().st_uid != account.pw_uid)):
            refuse('State path belongs to another user or is not a real directory.', 'Review ' + str(path) + '; use a separate --unit for a new installation. No account or state directory was changed.')
    if args.public_proxy_user:
        if not re.fullmatch(r'[a-z_][a-z0-9_-]{1,30}', args.public_group):
            refuse('Invalid dedicated public group.', 'Use a valid dedicated group name.')
        try:
            proxy = pwd.getpwnam(args.public_proxy_user)
        except KeyError:
            refuse('Public proxy account does not exist.', 'Install the TLS proxy first, then pass its existing non-root account with --public-proxy-user.')
        if proxy.pw_uid == 0 or args.public_proxy_user == args.user or (account and proxy.pw_uid == account.pw_uid):
            refuse('Proxy must use a separate non-root identity.', 'Choose the existing dedicated proxy account, distinct from the FreeAgent service user.')
    elif owned and '\nSupplementaryGroups=' in owned['unit_text']:
        refuse('The existing installation includes public proxy access.', 'Repeat its --public-proxy-user and --public-group options when updating.')
    current = prefix / 'current'
    if current.exists() and not current.is_symlink():
        refuse('Unknown current program path.', 'Review ' + str(current) + ' before updating; it was not replaced.')
    if current.is_symlink() and not current.resolve().is_relative_to(prefix / 'releases'):
        refuse('Current program points outside this installation.', 'Review the program link before updating; it was not replaced.')
    target = installation_path(str(prefix / 'releases' / (manifest['candidate'] + '-' + manifest['source_base_commit'][:12])), INSTALL_ROOT)
    if resume:
        check_incomplete_install(prefix, target, state, manifest, account)
    if target.exists():
        if target.is_symlink() or verify_package(target, instance_state=state/'instance-state') != manifest:
            refuse('Existing release differs.', 'Keep the existing release and choose a new verified release; nothing was overwritten.')
    warnings = []
    if shutil.which('bwrap') is None:
        warnings.append('Optional Linux sandbox dependency bubblewrap is absent. Full/host can still use the service user permissions. Install bubblewrap only if sandbox execution is needed.')
    return {'package': package, 'prefix': prefix, 'manager': manager, 'manifest': manifest,
            'unit': unit, 'receipt': receipt, 'owned': owned, 'identity': identity,
            'account': account, 'target': target, 'state': state, 'warnings': warnings}


def run(*args, **kwargs):
    return subprocess.run(args, check=True, **kwargs)


def atomic_text(path, text, mode):
    descriptor, temporary = tempfile.mkstemp(prefix='.' + path.name + '.', dir=path.parent)
    temporary = Path(temporary)
    try:
        with os.fdopen(descriptor, 'w', encoding='utf-8', newline='\n') as output:
            output.write(text)
            output.flush()
            os.fsync(output.fileno())
        temporary.chmod(mode)
        os.replace(temporary, path)
    finally:
        if temporary.exists():
            temporary.unlink()


def systemd(value):
    if any(ord(c)<32 for c in str(value)):
        raise SystemExit('Control characters are not allowed in installation paths')
    return '"'+str(value).replace('\\','\\\\').replace('"','\\"').replace('%','%%')+'"'


def choose_webui(args, owned):
    # An existing installation without the flag keeps its legacy launch URL.
    if args.webui is not None:
        return args.webui
    if owned:
        return owned.get('webui')
    if args.admin_password_file:
        return True
    if not sys.stdin.isatty():
        refuse('Non-interactive install needs an explicit WebUI choice.',
               'Use --webui --admin-password-file NEW_FILE or --no-webui.')
    print('是否开启 WebUI？[Y/n] ', end='', file=sys.stderr, flush=True)
    answer = sys.stdin.readline()
    if not answer or answer.strip().lower() not in ('', 'y', 'yes', 'n', 'no'):
        refuse('未确认 WebUI 设置。', '请重新安装并输入 Y 或 N。')
    return answer.strip().lower() in ('', 'y', 'yes')


def choose_network(args, owned, webui):
    if not webui or owned or args.resume or args.webui is not None or args.public_proxy_user or args.admin_password_file:
        return
    print('是否允许其他设备直接通过 HTTPS 访问？[y/N]\n'
          '  N  仅本机，可使用 SSH 或已有反代\n'
          '  Y  额外监听所有 IPv4 网卡 8443（可能包含公网），需要可信证书\n> ',end='',file=sys.stderr,flush=True)
    reply = sys.stdin.readline()
    if not reply or reply.strip().lower() not in ('','n','no','y','yes'):
        refuse('网络设置未确认。','请重新安装并输入 Y 或 N。')
    if reply.strip().lower() in ('y','yes'):
        def ask(label):
            print(label,end='',file=sys.stderr,flush=True)
            return sys.stdin.readline().strip()
        host = ask('域名或 IP（留空暂缓直连）：')
        if host:
            args.direct_https = True
            args.public_origin = host if host.startswith('https://') else 'https://'+host
            args.tls_cert = ask('证书链文件路径：')
            args.tls_key_file = ask('私钥文件路径：')


def setup_admin(executable, user, env, password_file):
    command = ('runuser', '-u', user, '--', str(executable), 'admin')
    status = json.loads(run(*command, 'status', env=env, capture_output=True, text=True).stdout)
    if status.get('state') == 'ready':
        return False
    if status.get('state') != 'uninitialized':
        refuse('无法确认管理账号状态。', '检查 admin status，未重置密码。')
    if not password_file and not sys.stderr.isatty():
        refuse('没有可安全显示初始密码的终端。', '请使用 --admin-password-file 指定一个新文件。')
    password = secrets.token_urlsafe(24)
    if password_file:
        if sys.platform == 'linux' and hasattr(os, 'getuid'):
            parent = password_file.absolute().parent
            if (parent.resolve() != parent or not parent.is_dir() or parent.stat().st_mode & 0o022
                    or parent.stat().st_uid != os.getuid()):
                refuse('初始密码文件目录不安全。', '请使用仅管理员可写的真实目录，例如 /root。')
        fd = os.open(password_file, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, 'w', encoding='ascii') as target:
            target.write(password + '\n')
            target.flush()
            os.fsync(target.fileno())
    run(*command, 'init', '--username', 'admin', '--password-stdin', env=env,
        input=password + '\n', text=True, capture_output=True)
    if not password_file:
        print('管理员账号：admin\n初始密码：' + password + '\n密码仅显示一次，请妥善保管。',
              file=sys.stderr, flush=True)
    return True


def verify_webui(port, enabled):
    if enabled is None:
        return

    def get(path):
        conn = http.client.HTTPConnection('127.0.0.1', port, timeout=3)
        try:
            conn.request('GET', path, headers={'X-FreeAgent-WebUI':'1'})
            response = conn.getresponse()
            return response.status, response.read(16384)
        finally:
            conn.close()

    status, page = get('/')
    if not enabled and status == 404:
        return
    if enabled and status == 200 and b'freeagent-webui' in page:
        status, payload = get('/api/public/session')
        if (status == 200 and json.loads(payload).get('authenticated') is False
                and get('/api/settings')[0] == 401):
            return
    refuse('WebUI 登录入口或访问限制检查未通过。', '检查服务状态和端口，未确认安装成功。')


def check_running(manager, unit, port, webui, wait):
    deadline = time.monotonic() + wait
    while True:
        try:
            ready = subprocess.run([str(manager),'owner','status'], capture_output=True, text=True, timeout=3)
            if ready.returncode == 0 and json.loads(ready.stdout).get('running'):
                verify_webui(port, webui)
                return
        except (subprocess.TimeoutExpired, http.client.HTTPException, OSError, ValueError, AttributeError):
            pass
        if time.monotonic() >= deadline:
            refuse('尚未确认 Owner 和 WebUI 就绪，数据已保留。',
                   f'执行 {manager} owner status 和 journalctl -u {unit} 查看原因。')
        time.sleep(.25)


def show_access(port, webui, manager):
    if webui:
        print(f'服务器本机：http://127.0.0.1:{port}/\n'
              '远程登录：在你的电脑上运行（替换 SSH 用户和地址）\n'
              f'  ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:18765:127.0.0.1:{port} 用户@服务器IP\n'
              '保持连接，在电脑浏览器打开 http://127.0.0.1:18765/\n'
              '首次使用：登录 → 配置模型 → 测试连接 → 保存并使用模型。', file=sys.stderr)
    else:
        print('WebUI 已关闭，仍可使用 CLI。', file=sys.stderr)
    print(f'检查状态：sudo {manager} owner status', file=sys.stderr)


def report_installed(args, receipt, version, checksum):
    message = '检测到现有安装，未停止服务或覆盖配置。'
    guidance = '核对安装记录、版本和服务配置；升级请先备份。'
    if (receipt.is_symlink() or not receipt.is_file() or receipt.stat().st_size not in range(1, 1<<20)
            or receipt.stat().st_uid != 0 or receipt.stat().st_mode & 0o077):
        refuse(message, guidance)
    record = json.loads(receipt.read_text())
    if (record.get('version') != version or record.get('sha256') != checksum
            or any(record.get(k) != getattr(args, k) for k in ('unit','prefix','manager','user'))):
        refuse(message, guidance)
    manager = installation_path(args.manager, MANAGER_ROOT)
    unit = UNIT_ROOT / (args.unit + '.service')
    for path, key in ((manager,'manager_text'), (unit,'unit_text')):
        if (path.is_symlink() or not path.is_file() or path.stat().st_uid != 0
                or path.stat().st_mode & 0o022 or path.read_text() != record[key]):
            refuse(message, guidance)
    current = receipt.parent/'current'
    if not current.is_symlink() or str(current.resolve()) != record['release']:
        refuse(message, guidance)
    state = STATE_ROOT / args.unit
    if not environment_path(args).is_file():
        refuse(message, guidance)
    configure_environment(args, environment_settings(state))
    active = subprocess.run(['systemctl','is-active','--quiet',args.unit]).returncode == 0
    port, webui = installed_port(state, record['port']), record['webui']
    if args.check:
        print(json.dumps({'ok': True, 'installed': True, 'changes_made': False,
                          'phase': record['phase'], 'active': active, 'port': port, 'webui': webui}))
        return
    if not active:
        if record['phase'] != 'starting':
            refuse('服务已安装但未运行，保留停止状态。', f'sudo systemctl start {args.unit}')
        print('上次首次启动未完成，正在重新检查服务…', file=sys.stderr)
        run('systemctl','daemon-reload')
        run('systemd-analyze','verify',str(unit))
        run('systemctl','enable','--now',args.unit)
    check_running(manager, args.unit, port, webui, 30 if not active else 3)
    if record['phase'] == 'starting':
        record['phase'] = 'ready'
        atomic_text(receipt, json.dumps(record, indent=2)+'\n', 0o600)
    print(f'FreeAgent {version} 已在运行，保留现有配置及密码。', file=sys.stderr)
    show_access(port, webui, manager)


def install_release(args, version, checksum):
    if sys.platform != 'linux' or os.uname().machine not in ('x86_64', 'amd64'):
        refuse('此安装包仅支持 Linux x86_64。', '请检查服务器架构。')
    if os.geteuid() != 0:
        refuse('安装需要管理员权限。', '请使用 sudo sh install.sh 或以 root 身份运行。')
    if not (RUNTIME_ROOT/'systemd/system').is_dir():
        refuse('未检测到运行中的 systemd。', '请使用运行 systemd 的 Debian 服务器。')
    prefix = installation_path(args.prefix, INSTALL_ROOT)
    receipt = prefix / '.freeagent-install.json'
    if os.path.lexists(receipt):
        return report_installed(args, receipt, version, checksum)
    ensure_dependencies(args)
    if prefix.is_dir():
        args.resume = True  # preflight still requires one exact, verified target.
    if not args.check and args.webui is None and not args.admin_password_file and not sys.stdin.isatty():
        try:
            sys.stdin = open('/dev/tty', encoding='utf-8')
        except OSError:
            refuse('无法读取交互终端。', '无人值守请指定 --no-webui 或 --webui --admin-password-file 新文件。')
    name = f'FreeAgent-{version}-linux-amd64-portable'
    url = f'https://github.com/endview/FreeAgent/releases/download/{version}/{name}.tar.gz'
    with tempfile.TemporaryDirectory(prefix='freeagent-install-') as tmp:
        archive = Path(tmp)/'package.tar.gz'
        if getattr(args, 'archive', None):
            if not args.archive.is_file():
                refuse('找不到本地安装包。', '请核对 --archive 的路径。')
            shutil.copyfile(args.archive, archive)
        else:
            print(f'正在下载 FreeAgent {version}…', file=sys.stderr, flush=True)
            run('curl', '-q', '-fsSL', '--proto', '=https', '--proto-redir', '=https',
                '--connect-timeout', '15', '--max-time', '300', '--retry', '2',
                '--output', str(archive), url)
        with archive.open('rb') as source:
            if hashlib.file_digest(source, 'sha256').hexdigest() != checksum:
                refuse('安装包 SHA-256 校验失败，未解压。', '请从官方 Release 重新获取安装器。')
        print('校验通过，正在解压和检查服务器…', file=sys.stderr, flush=True)
        run('tar', '--no-same-owner', '--no-same-permissions', '-xzf', str(archive), '-C', tmp)
        args.package = str(Path(tmp)/name)
        args.start = not args.check
        install(args)


def main():
    parser=argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    if PINNED_RELEASE:
        parser.add_argument('--deps', choices=('auto','check'), default='auto', help='check: never install OS packages')
        parser.add_argument('--archive', type=Path, help='use a local copy of the pinned Linux tar.gz')
    if not PINNED_RELEASE:
        parser.add_argument('--package', required=True)
    parser.add_argument('--prefix', default='/opt/freeagent')
    parser.add_argument('--user', default='freeagent')
    parser.add_argument('--unit', default='freeagent')
    parser.add_argument('--port', type=int, help='Owner loopback port (new install: 8765)')
    parser.add_argument('--manager', default='/usr/local/bin/freeagent')
    parser.add_argument('--start', action='store_true')
    parser.add_argument('--resume', action='store_true', help='resume a verified interrupted first install of this exact package')
    parser.add_argument('--webui', action=argparse.BooleanOptionalAction, default=None,
                        help='enable or disable browser access; interactive first install defaults to yes')
    parser.add_argument('--admin-password-file', type=Path,
                        help='write the generated password to a NEW private file instead of the terminal')
    parser.add_argument('--check', action='store_true', help='validate package, dependencies, paths, accounts and port without installing or changing the service')
    parser.add_argument('--public-proxy-user', help='explicitly prepare a restricted runtime directory for this existing TLS proxy user; does not enable public Web')
    parser.add_argument('--public-group', default='freeagent-public')
    parser.add_argument('--direct-https',action='store_true')
    parser.add_argument('--public-origin')
    parser.add_argument('--https-bind')
    parser.add_argument('--https-port',type=int)
    parser.add_argument('--tls-cert')
    parser.add_argument('--tls-key-file')
    args=parser.parse_args()
    if args.direct_https:
        if (args.webui is not True or args.public_proxy_user or not (PINNED_RELEASE or args.start or args.check)
                or not all((args.public_origin,args.tls_cert,args.tls_key_file))):
            parser.error('直连需要 --webui、--public-origin、--tls-cert、--tls-key-file 及自动启动，不能与已有代理参数混用。')
    elif any(v is not None for v in (args.public_origin,args.https_bind,args.https_port,args.tls_cert,args.tls_key_file)):
        parser.error('直连参数须与 --direct-https 一起使用。')
    args.preserve_port = args.port is None
    if args.port is None:
        args.port = 8765
    if args.admin_password_file and args.webui is False:
        parser.error('--admin-password-file cannot be combined with --no-webui')
    if not re.fullmatch(r'[a-z_][a-z0-9_-]{1,30}', args.unit):
        parser.error('Invalid unit name.')
    if args.check or sys.platform != 'linux' or os.geteuid() != 0:
        return perform(args)
    import fcntl
    lock = RUNTIME_ROOT / ('freeagent-install-' + args.unit + '.lock')
    with os.fdopen(os.open(lock, os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600), 'rb+') as handle:
        try:
            fcntl.flock(handle, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            refuse('同一服务已有安装程序运行。', '请等它结束后再试。')
        return perform(args)


def perform(args):
    if PINNED_RELEASE:
        return install_release(args, *PINNED_RELEASE)
    return install(args)


def install(args):
    checked = preflight(args)
    package, prefix, manager = (checked[k] for k in ('package', 'prefix', 'manager'))
    manifest, unit, receipt, owned = (checked[k] for k in ('manifest', 'unit', 'receipt', 'owned'))
    identity, account, target, state = (checked[k] for k in ('identity', 'account', 'target', 'state'))
    data_format=manifest['data_format']
    if args.check:
        print(json.dumps({'ok':True,'check_only':True,'changes_made':False,'unit':args.unit,
                          'prefix':str(prefix),'manager':str(manager),'data_dir':str(state/'data'/data_format),
                          'warnings':checked['warnings'],'next':'Rerun the same command without --check to install. Add --start to start the service.'}))
        return
    if PINNED_RELEASE:
        print('已核对中断的安装，沿用原数据。' if args.resume else '服务器检查通过。', file=sys.stderr)
    print(f"FreeAgent {manifest['candidate']} · {args.unit} · {state}\n"
          f'本机监听 127.0.0.1:{args.port}，不自动开放公网端口。', file=sys.stderr)
    for warning in checked['warnings']:
        print(warning, file=sys.stderr)
    webui = choose_webui(args, owned)
    choose_network(args, owned, webui)
    if args.direct_https and (owned or args.resume):
        refuse('现有服务不会自动改动网络配置。','使用 sudo freeagent web configure 管理。')
    if webui and not owned and not args.admin_password_file and not sys.stderr.isatty():
        refuse('没有可安全显示初始密码的终端。', 'Use --admin-password-file NEW_FILE.')
    if args.admin_password_file and os.path.lexists(args.admin_password_file) and not args.resume:
        refuse('密码输出文件已存在，未覆盖。', '请指定一个新的 --admin-password-file 路径。')
    if PINNED_RELEASE:
        print('正在准备服务账号和独立数据目录…', file=sys.stderr)
    if account is None:
        run('useradd','--system','--user-group','--home-dir',str(state),'--shell','/usr/sbin/nologin','--comment','FreeAgent service',args.user)
        account=pwd.getpwnam(args.user)
    if account.pw_uid==0 or account.pw_gecos!='FreeAgent service':raise SystemExit('Refusing to reuse an unrelated account')
    public_runtime=None
    if args.public_proxy_user:
        if not re.fullmatch(r'[a-z_][a-z0-9_-]{1,30}',args.public_group):raise SystemExit('Invalid dedicated public group')
        proxy=pwd.getpwnam(args.public_proxy_user)
        if proxy.pw_uid==0 or proxy.pw_uid==account.pw_uid:raise SystemExit('Proxy must have a separate non-root identity')
        try:grp.getgrnam(args.public_group)
        except KeyError:run('groupadd','--system',args.public_group)
        for name in (args.user,args.public_proxy_user):run('usermod','--append','--groups',args.public_group,name)
        public_runtime=RUNTIME_ROOT/(args.unit+'-public')
    runtime=RUNTIME_ROOT/args.unit
    instance_state = state/'instance-state'
    for path in (state,state/'workspace',state/'data',state/'cache',instance_state):
        if path.is_symlink() or (path.exists() and path.stat().st_uid!=account.pw_uid):raise SystemExit('State directory belongs to another user')
        path.mkdir(parents=True,exist_ok=True);os.chown(path,account.pw_uid,account.pw_gid);path.chmod(0o700)
    target.parent.mkdir(parents=True,exist_ok=True)
    if target.exists():
        for record in manifest['files']:
            path=target/record['path']
            if path.is_symlink() or not path.is_file() or hashlib.file_digest(path.open('rb'),'sha256').hexdigest()!=record['sha256']:
                raise SystemExit('Existing release differs; nothing overwritten')
    else:
        shutil.copytree(package,target)
        for path in target.rglob('*'):
            path.chmod(0o755 if path.is_dir() or path.relative_to(target).as_posix() in ('FreeAgent','bin/freeagent','bin/freeagent-channel') or path.relative_to(target).as_posix().startswith('runtime/postgresql/bin/') else 0o644)
        target.chmod(0o755)
    if verify_package(target, instance_state=instance_state)!=manifest:
        refuse('Installed program copy differs from the verified package.', 'Keep the existing current program selected and review the failed release directory before retrying.')
    # The portable binary locates instance metadata next to its manifest,
    # independently of FREEAGENT_DATA_DIR and FREEAGENT_KEYS_FILE.
    if not (target/'data').is_symlink():
        (target/'data').symlink_to(instance_state, target_is_directory=True)
    data=state/'data'/data_format;keys=state/'keys.json'
    fixed = environment_settings(state)
    env = configure_environment(args, fixed, create=True)
    config = environment_path(args)
    source = MANAGER_SOURCE or Path(__file__).with_name('server_environment.py').read_text(encoding='utf-8')
    executable = prefix/'current/bin/freeagent'
    wrapper = ('#!/usr/bin/python3 -I\n' + source.rstrip() + '\n\n' +
               f'launch({str(config)!r}, {fixed!r}, {account.pw_uid}, {args.user!r}, {str(executable)!r}, {args.unit!r})\n')
    if not (data/'config.json').exists():
        print('正在初始化 FreeAgent 和内置 PostgreSQL…', file=sys.stderr)
        run('runuser','-u',args.user,'--',str(target/'bin/freeagent'),'init','--workspace',str(state/'workspace'),env=env,cwd=state,capture_output=True)
    def apply_policy(kind, options):
        run('runuser', '-u', args.user, '--', str(target/'bin/freeagent'), 'control', 'plan',
            '--kind', kind, '--arguments', json.dumps(options), env=env, cwd=state,
            input='y\n', text=True, capture_output=True)
    if not owned or not args.preserve_port:
        apply_policy('server.set_policy', {'port':args.port})
    generated = False
    if webui and (not owned or args.webui is True):
        generated = setup_admin(target/'bin/freeagent', args.user, env, args.admin_password_file)
    if public_runtime or (not owned and webui):
        public=json.loads((data/'config.json').read_text())['public_web']
        previous = dict(public)
        if public_runtime:
            public['socket']=str(public_runtime/'web.sock');public['socket_group']=args.public_group
        if not owned and webui:
            public['max_permission']='ask'
        if public != previous:
            apply_policy('public_web.set_policy', public)
    # Existing deployments must be stopped explicitly before changing binaries.
    if owned and subprocess.run(['systemctl','is-active','--quiet',args.unit]).returncode==0:
        raise SystemExit('Installed service is active; back up and stop it before switching programs')
    current=prefix/'current'
    if current.exists() and not current.is_symlink():raise SystemExit('Unknown current program path')
    staging=prefix/('.current-'+uuid.uuid4().hex)
    staged=False
    try:
        staging.symlink_to(target,target_is_directory=True)
        staged=True
        os.replace(staging,current)
    finally:
        if staged and staging.is_symlink():staging.unlink()
    browser_flag = '' if webui is None else (' --webui=on' if webui else ' --webui=off')
    text=f'''[Unit]
Description=FreeAgent single-user Harness ({args.unit})
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=60
StartLimitBurst=3
[Service]
Type=exec
User={args.user}
Group={args.user}
StateDirectory={args.unit}
StateDirectoryMode=0700
RuntimeDirectory={args.unit}{' '+args.unit+'-public' if public_runtime else ''}
RuntimeDirectoryMode=0700
{('SupplementaryGroups='+args.public_group) if public_runtime else ''}
UMask=0077
LoadCredential=freeagent.env:{config}
WorkingDirectory={state}
ExecStart={systemd(manager)} web --service{browser_flag}
Restart=on-failure
RestartSec=5
TimeoutStopSec=20
KillMode=control-group
NoNewPrivileges=yes
PrivateTmp=yes
ProtectSystem=strict
ProtectHome=yes
ReadWritePaths={state} {runtime}{' '+str(public_runtime) if public_runtime else ''}
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK
[Install]
WantedBy=multi-user.target
'''
    if unit.exists() and (not owned or unit.read_text()!=owned.get('unit_text')):
        refuse('Unit changed during installation.', 'Review the unit before retrying; it was not overwritten.')
    atomic_text(unit,text,0o644)
    if manager.exists() and (not owned or manager.read_text()!=owned.get('manager_text')):raise SystemExit('Management command has local edits; not overwritten')
    atomic_text(manager,wrapper,0o755)
    record = {**identity, 'unit_text':text, 'manager_text':wrapper, 'data_dir':str(data),
              'keys_file':str(keys), 'webui':webui, 'environment':str(config),
              'version':manifest['candidate'], 'release':str(target), 'port':args.port,
              'sha256': PINNED_RELEASE[1] if PINNED_RELEASE else None,
              'phase':'starting' if args.start else 'installed'}
    atomic_text(receipt,json.dumps(record,indent=2)+'\n',0o600)
    run('systemctl','daemon-reload')
    run('systemd-analyze','verify',str(unit))
    if args.start:
        print('正在启动并检查服务…', file=sys.stderr)
        run('systemctl','enable','--now',args.unit)
        check_running(manager, args.unit, args.port, webui, 30)
        record['phase'] = 'ready'
        atomic_text(receipt, json.dumps(record, indent=2)+'\n', 0o600)
        if args.direct_https:
            import runpy
            args.https_bind = args.https_bind or '0.0.0.0'
            args.first_start = True
            args.disable_direct = False
            try:
                runpy.run_path(str(target/'deploy/web_gateway.py'))['provision'](args,args.unit,args.user,str(manager))
            except (OSError, ValueError, subprocess.SubprocessError) as failure:
                show_access(args.port,webui,manager)
                refuse(str(failure) if isinstance(failure,ValueError) else 'HTTPS 网关未就绪。',f'请检查 {manager} web configure --check，未开放明文入口。')
    if sys.stderr.isatty():
        if args.start:
            print(f"FreeAgent {manifest['candidate']} 已启动，已设置开机自启。", file=sys.stderr)
            if webui and not generated:
                print('已保留管理员密码。忘记密码：sudo ' + str(manager) + ' admin reset-password', file=sys.stderr)
            show_access(args.port, webui, manager)
        else:
            print('尚未启动。执行：sudo systemctl enable --now ' + args.unit, file=sys.stderr)
    if PINNED_RELEASE and sys.stdout.isatty():
        return
    print(json.dumps({'installed':True,'unit':args.unit,'manager':str(manager),'data_dir':str(data),'started':args.start,
                      'webui':webui,'admin_created':generated,'webui_url':f'http://127.0.0.1:{args.port}/' if webui else None,
                      'warnings':checked['warnings'],'next_steps':[str(manager)+' doctor --text',str(manager)+' owner status','journalctl -u '+args.unit]}))


if __name__=='__main__':
    try:
        main()
    except subprocess.CalledProcessError as error:
        step = error.cmd[0]
        if step == 'runuser' and len(error.cmd) > 5:
            step = 'FreeAgent ' + error.cmd[5]
        refuse(f'安装未完成：{step} 失败（退出码 {error.returncode}），未清空数据。',
               '请检查网络、磁盘和权限，使用同版本脚本 --check 后重试。')
    except (OSError,ValueError,KeyError,TypeError) as error:
        refuse('安装未完成：' + (str(error) if isinstance(error, OSError) else '配置或发行包格式无效'),
               '请检查后使用同版本安装器 --check。')
