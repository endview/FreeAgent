"""Shared environment reader and exec wrapper for an installed Linux service."""
import os
from pathlib import Path
import re
import stat
import sys
from urllib.parse import urlsplit


def read_environment(path, fixed, credential=False):
    directory = path.parent.lstat()
    file = path.lstat()
    owners = (0, os.geteuid()) if credential else (0,)
    denied = 0o227 if credential else 0o077
    if (not stat.S_ISDIR(directory.st_mode) or directory.st_uid not in owners
            or directory.st_mode & denied or not stat.S_ISREG(file.st_mode)
            or file.st_uid not in owners or file.st_mode & denied or file.st_nlink != 1
            or (not credential and stat.S_IMODE(file.st_mode) != 0o600)
            or file.st_size > 16384):
        raise ValueError('unsafe configuration permissions')
    env = {}
    for line in path.read_text(encoding='utf-8').splitlines():
        if not line.strip() or line.lstrip().startswith('#'):
            continue
        key, _, value = line.partition('=')
        if key in env or not re.fullmatch(r'[a-zA-Z0-9._:/\[\],%-]+', value):
            raise ValueError('duplicate or malformed setting')
        if key in ('HTTPS_PROXY', 'HTTP_PROXY'):
            proxy = urlsplit(value)
            if (proxy.scheme not in ('http', 'https') or not proxy.hostname
                    or proxy.path not in ('', '/') or proxy.port == 0 or '%' in value):
                raise ValueError('only a credential-free proxy address is supported')
        elif key == 'NO_PROXY':
            if not {'localhost', '127.0.0.1', '::1'}.issubset(value.split(',')):
                raise ValueError('NO_PROXY must include loopback')
        elif fixed.get(key) != value:
            raise ValueError('unknown or changed installation setting')
        env[key] = value
    if not fixed.keys() <= env.keys():
        raise ValueError('missing installation setting')
    env.setdefault('NO_PROXY', 'localhost,127.0.0.1,::1')
    return env


def launch(config, fixed, uid, user, executable, unit):
    root = os.geteuid() == 0
    if not root and os.geteuid() != uid:
        sys.exit('Run as the FreeAgent service user or administrator.')
    try:
        if root:
            env = read_environment(Path(config), fixed)
        elif os.environ.get('CREDENTIALS_DIRECTORY'):
            env = read_environment(Path(os.environ['CREDENTIALS_DIRECTORY']) / 'freeagent.env', fixed, credential=True)
        else:
            env = fixed
    except (ValueError, OSError):
        sys.exit('Invalid FreeAgent environment: ' + config)
    os.chdir(fixed['HOME'])
    if sys.argv[1:3] == ['web','configure']:
        if not root:
            sys.exit('需要本机管理员权限。')
        if sys.argv[3:4] == ['--local']:
            cmd = ['/usr/sbin/runuser','-u',user,'--',executable,'public','local',*sys.argv[4:]]
            os.execve(cmd[0],cmd,env)
        gateway = str(Path(executable).parent.parent/'deploy/web_gateway.py')
        os.execve('/usr/bin/python3',['python3','-I','-B',gateway,unit,user,sys.argv[0],*sys.argv[3:]],
                  {'PATH':'/usr/sbin:/usr/bin:/sbin:/bin','HOME':'/root'})
    if root:
        cmd = ['/usr/sbin/runuser', '-u', user, '--', executable, *sys.argv[1:]]
        os.execve(cmd[0], cmd, env)
    os.execve(executable, [executable, *sys.argv[1:]], env)
