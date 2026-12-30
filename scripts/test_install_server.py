"""Offline installer regressions; all filesystem changes stay in a temporary tree."""
import argparse
import contextlib
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import tempfile
import types
import unittest
from unittest.mock import patch, Mock

spec = importlib.util.spec_from_file_location('freeagent_installer', Path(__file__).with_name('install-server.py'))
installer = importlib.util.module_from_spec(spec)
spec.loader.exec_module(installer)
release_spec = importlib.util.spec_from_file_location('release_package', Path(__file__).with_name('release_package.py'))
release = importlib.util.module_from_spec(release_spec)
release_spec.loader.exec_module(release)


class InstallerTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.root = Path(self.directory.name).resolve()
        self.package = self.root / 'package'
        (self.package / 'bin').mkdir(parents=True)
        (self.package / 'FreeAgent').write_bytes(b'portable launcher\n')
        (self.package / 'bin/freeagent').write_bytes(b'fixture program\n')
        self.manifest = {'target': 'linux/amd64', 'source_dirty': False, 'candidate': 'v7.11.0-dev.1',
                         'source_base_commit': 'a' * 40, 'data_format': 'Harness-pg-v1', 'files': []}
        for name in ('FreeAgent', 'bin/freeagent'):
            raw = (self.package / name).read_bytes()
            self.manifest['files'].append({'path': name, 'bytes': len(raw), 'sha256': hashlib.sha256(raw).hexdigest()})
        self.write_inventory()
        for name, relative in [('INSTALL_ROOT', 'opt'), ('MANAGER_ROOT', 'usr/local/bin'),
                               ('UNIT_ROOT', 'etc/systemd/system'), ('STATE_ROOT', 'var/lib'), ('RUNTIME_ROOT', 'run')]:
            path = self.root / relative
            path.mkdir(parents=True, exist_ok=True)
            setting = patch.object(installer, name, path)
            setting.start()
            self.addCleanup(setting.stop)
        config = patch.object(installer, 'CONFIG_ROOT', self.root/'etc/freeagent')
        config.start()
        self.addCleanup(config.stop)
        (installer.RUNTIME_ROOT / 'systemd/system').mkdir(parents=True)
        with socket.socket() as probe:
            probe.bind(('127.0.0.1', 0))
            port = probe.getsockname()[1]
        self.args = argparse.Namespace(package=str(self.package), prefix=str(installer.INSTALL_ROOT / 'freeagent'),
                                       manager=str(installer.MANAGER_ROOT / 'freeagent'), user='freeagent', unit='freeagent',
                                       port=port, public_proxy_user=None, public_group='freeagent-public', check=True, start=False)
        self.mutations = Mock(side_effect=AssertionError('preflight attempted a host mutation'))
        patches = [patch.object(installer.sys, 'platform', 'linux'),
                   patch.object(installer.os, 'geteuid', return_value=0, create=True),
                   patch.object(installer.os, 'uname', return_value=types.SimpleNamespace(machine='x86_64'), create=True),
                   patch.object(installer.shutil, 'which', side_effect=lambda name: '/usr/bin/' + name),
                   patch.object(installer, 'pwd', types.SimpleNamespace(getpwnam=Mock(side_effect=KeyError('absent')))),
                   patch.object(installer.subprocess, 'run', return_value=types.SimpleNamespace(returncode=3)),
                   patch.object(installer, 'run', self.mutations)]
        for setting in patches:
            setting.start()
            self.addCleanup(setting.stop)

    def write_inventory(self):
        (self.package / 'manifest.json').write_text(json.dumps(self.manifest))
        names = [record['path'] for record in self.manifest['files']] + ['manifest.json']
        lines = [hashlib.sha256((self.package / name).read_bytes()).hexdigest() + '  ' + name for name in names]
        (self.package / 'SHA256SUMS.txt').write_text('\n'.join(lines) + '\n')

    def assert_unmodified(self):
        self.mutations.assert_not_called()
        for path in (Path(self.args.prefix), Path(self.args.manager), installer.STATE_ROOT / self.args.unit):
            self.assertFalse(path.exists(), str(path))

    def test_first_install_prompts_once_and_preserves_upgrades(self):
        self.args.webui = self.args.admin_password_file = None
        for answer, enabled in [('\n', True), ('Y\n', True), ('n\n', False)]:
            terminal = io.StringIO(answer)
            terminal.isatty = lambda: True
            notice = io.StringIO()
            with patch.object(installer.sys, 'stdin', terminal), contextlib.redirect_stderr(notice):
                self.assertIs(installer.choose_webui(self.args, None), enabled)
                self.assertIs(installer.choose_webui(self.args, {'webui': False}), False)
                self.assertIsNone(installer.choose_webui(self.args, {'unit': 'old'}))
            self.assertEqual(notice.getvalue().count('[Y/n]'), 1)
        self.assert_unmodified()

    def test_release_bootstrap_verifies_first_then_starts_or_resumes(self):
        self.args.check = False
        self.args.webui = False
        self.args.admin_password_file = None
        self.args.resume = False
        def command(*args):
            if args[0] == 'curl':
                self.assertEqual(args[-1], 'https://github.com/endview/FreeAgent/releases/download/v1.2.3/FreeAgent-v1.2.3-linux-amd64-portable.tar.gz')
                Path(args[-2]).write_bytes(b'fixture')
            else:
                self.assertEqual(args[0], 'tar')
        digest = hashlib.sha256(b'fixture').hexdigest()
        with patch.object(installer, 'run', side_effect=command) as calls, patch.object(installer, 'install') as install:
            with self.assertRaisesRegex(SystemExit, 'SHA-256'):
                installer.install_release(self.args, 'v1.2.3', '0'*64)
            self.assertEqual(calls.call_count, 1)
            install.assert_not_called()
            installer.install_release(self.args, 'v1.2.3', digest)
            self.assertTrue(self.args.start)
            self.assertFalse(self.args.resume)
            self.assertFalse(Path(self.args.package).parent.exists())
            Path(self.args.prefix).mkdir()
            self.args.check = True
            installer.install_release(self.args, 'v1.2.3', digest)
            self.assertFalse(self.args.start)
            self.assertTrue(self.args.resume)
            (Path(self.args.prefix)/'.freeagent-install.json').touch()
            with self.assertRaisesRegex(SystemExit, '现有安装'):
                installer.install_release(self.args, 'v1.2.3', digest)
            self.assertEqual(install.call_count, 2)

    def test_admin_generated_once_without_command_line_password(self):
        console = io.StringIO()
        console.isatty = lambda: True
        with patch.object(installer, 'run') as launch, contextlib.redirect_stderr(console):
            launch.return_value.stdout = '{"state":"uninitialized"}'
            self.assertTrue(installer.setup_admin('app', 'worker', {}, None))
            args, kw = launch.call_args
            password = kw['input'].strip()
            self.assertGreaterEqual(len(password), 32)
            self.assertEqual(args[-4:], ('init', '--username', 'admin', '--password-stdin'))
            self.assertNotIn(password, str(args))
            self.assertNotIn(password, str(kw['env']))
            launch.return_value.stdout = '{"state":"ready"}'
            self.assertFalse(installer.setup_admin('app', 'worker', {}, None))
            self.assertEqual(launch.call_count, 3)
        self.assertEqual(console.getvalue().count(password), 1)

    def test_noninteractive_password_file_must_be_new(self):
        dest = self.root / 'initial-password'
        with patch.object(installer, 'run') as launch, contextlib.redirect_stderr(io.StringIO()) as output:
            launch.return_value.stdout = '{"state":"uninitialized"}'
            installer.setup_admin('app', 'worker', {}, dest)
            secret = launch.call_args.kwargs['input']
            self.assertEqual(dest.read_text(), secret)
            self.assertNotIn(secret.strip(), output.getvalue())
            if os.name == 'posix':
                self.assertEqual(dest.stat().st_mode & 0o777, 0o600)
            with self.assertRaises(FileExistsError):
                installer.setup_admin('app', 'worker', {}, dest)
            self.assertEqual(dest.read_text(), secret)

    def test_check_cli_is_read_only(self):
        argv = ['install-server.py', '--package', str(self.package), '--prefix', self.args.prefix,
                '--manager', self.args.manager, '--port', str(self.args.port), '--check']
        output = io.StringIO()
        with patch.object(installer.sys, 'argv', argv), contextlib.redirect_stdout(output):
            installer.main()
        report = json.loads(output.getvalue())
        self.assertTrue(report['ok'] and report['check_only'])
        self.assertFalse(report['changes_made'])
        self.assert_unmodified()

    def test_missing_dependencies_never_mutate_check(self):
        installer.shutil.which.side_effect = lambda name: None if name == 'gzip' else '/usr/bin/'+name
        for self.args.check, self.args.deps in [(True,'auto'),(False,'check')]:
            with self.assertRaisesRegex(SystemExit, 'apt-get install gzip'):
                installer.ensure_dependencies(self.args)
        self.assert_unmodified()

    def test_private_env_only_accepts_nonsecret_proxy_overrides(self):
        fixed = installer.environment_settings(Path('/var/lib/test-unit'))
        folder = installer.CONFIG_ROOT
        folder.mkdir(mode=0o700)
        path = installer.environment_path(self.args)
        source = ''.join(f'{k}={v}\n' for k,v in fixed.items())
        if os.name != 'posix':
            self.skipTest('Unix file modes')
        real = Path.lstat
        def owned(p):
            fields = list(real(p))
            fields[4] = 0
            return os.stat_result(fields)
        with patch.object(Path, 'lstat', owned):
            def check(line):
                path.write_text(source+line+'\n')
                path.chmod(0o600)
                return installer.read_environment(path, fixed)
            self.assertIn('127.0.0.1', check('HTTPS_PROXY=http://127.0.0.1:7890')['NO_PROXY'])
            for invalid in ('HTTPS_PROXY=http://u:pw@proxy', 'HOME=/tmp', 'PGHOST=abc',
                            'LD_PRELOAD=/tmp/lib', 'NO_PROXY=example.org', 'PATH=$(bad)'):
                with self.assertRaises(ValueError):
                    check(invalid)
            path.chmod(0o644)
            with self.assertRaises(ValueError):
                installer.read_environment(path, fixed)

    def test_login_page_without_authentication_guard_fails(self):
        with patch.object(installer.http.client, 'HTTPConnection') as conn:
            response = conn.return_value.getresponse.return_value
            response.status = 200
            response.read.side_effect = [b'freeagent-webui', b'{"authenticated":false}', b'{}']
            with self.assertRaisesRegex(SystemExit, 'WebUI'):
                installer.verify_webui(8765, True)

    def test_missing_optional_sandbox_does_not_block_host_installation(self):
        installer.shutil.which.side_effect = lambda name: None if name == 'bwrap' else '/usr/bin/' + name
        report = installer.preflight(self.args)
        self.assertEqual(len(report['warnings']), 1)
        self.assertIn('Full/host', report['warnings'][0])
        self.assert_unmodified()

    def test_missing_proxy_is_rejected_before_account_creation(self):
        self.args.public_proxy_user = 'missing-proxy'
        with self.assertRaisesRegex(SystemExit, 'proxy account does not exist'):
            installer.preflight(self.args)
        self.assert_unmodified()

    def test_occupied_port_has_action_without_changes(self):
        with socket.socket() as listener:
            listener.bind(('127.0.0.1', self.args.port))
            with self.assertRaisesRegex(SystemExit, 'Next: Choose a free --port'):
                installer.preflight(self.args)
        self.assert_unmodified()

    @unittest.skipUnless(os.name == 'posix', 'Linux listener reuse semantics')
    def test_stopped_listener_time_wait_does_not_block_reinstallation(self):
        with socket.socket() as listener:
            listener.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
            listener.bind(('127.0.0.1', self.args.port))
            listener.listen()
            with socket.create_connection(('127.0.0.1', self.args.port), timeout=2) as client:
                accepted, _ = listener.accept()
                accepted.shutdown(socket.SHUT_WR)
                self.assertEqual(client.recv(1), b'')
                accepted.close()
        installer.preflight(self.args)
        self.assert_unmodified()

    def test_active_owned_installation_has_upgrade_guidance(self):
        prefix, manager = Path(self.args.prefix), Path(self.args.manager)
        prefix.mkdir()
        unit = installer.UNIT_ROOT / 'freeagent.service'
        unit.write_text('owned unit')
        manager.write_text('owned manager')
        receipt = {'user': self.args.user, 'unit': self.args.unit, 'prefix': str(prefix), 'manager': str(manager),
                   'unit_text': 'owned unit', 'manager_text': 'owned manager'}
        (prefix / '.freeagent-install.json').write_text(json.dumps(receipt))
        installer.subprocess.run.return_value.returncode = 0
        with socket.socket() as listener:
            listener.bind(('127.0.0.1', self.args.port))
            with self.assertRaisesRegex(SystemExit, 'systemctl stop freeagent'):
                installer.preflight(self.args)
        self.mutations.assert_not_called()
        self.assertEqual(unit.read_text(), 'owned unit')
        self.assertEqual(manager.read_text(), 'owned manager')

    def test_unowned_state_is_rejected_before_account_creation(self):
        (installer.STATE_ROOT / 'freeagent').mkdir()
        with self.assertRaisesRegex(SystemExit, 'State path belongs to another user'):
            installer.preflight(self.args)
        self.mutations.assert_not_called()
        self.assertFalse(Path(self.args.prefix).exists())

    def test_parent_traversal_is_rejected(self):
        self.args.prefix = str(installer.INSTALL_ROOT / '..' / 'escape')
        with self.assertRaisesRegex(SystemExit, 'without .. components'):
            installer.preflight(self.args)
        self.mutations.assert_not_called()

    def test_parent_symlink_is_rejected(self):
        outside, link = self.root / 'outside', installer.INSTALL_ROOT / 'alias'
        outside.mkdir()
        try:
            link.symlink_to(outside, target_is_directory=True)
        except OSError:
            self.skipTest('OS does not allow creation of directory symlinks')
        self.args.prefix = str(link / 'freeagent')
        with self.assertRaisesRegex(SystemExit, 'contains a symbolic link'):
            installer.preflight(self.args)
        self.assertFalse((outside / 'freeagent').exists())
        self.mutations.assert_not_called()

    def test_payload_tampering_is_rejected(self):
        (self.package / 'bin/freeagent').write_bytes(b'tampered program')
        with self.assertRaisesRegex(SystemExit, 'Package (integrity|size)'):
            installer.preflight(self.args)
        self.assert_unmodified()

    def test_undeclared_payload_is_rejected(self):
        (self.package / 'extra').write_text('must not be installed')
        with self.assertRaisesRegex(SystemExit, 'additional files'):
            installer.preflight(self.args)
        self.assert_unmodified()

    def test_missing_executable_inventory_is_rejected(self):
        self.manifest['files'] = self.manifest['files'][:1]
        self.write_inventory()
        with self.assertRaisesRegex(SystemExit, 'required executables'):
            installer.preflight(self.args)
        self.assert_unmodified()

    def test_duplicate_inventory_is_rejected(self):
        self.manifest['files'].append(self.manifest['files'][0])
        self.write_inventory()
        with self.assertRaisesRegex(SystemExit, 'duplicate payload'):
            installer.preflight(self.args)
        self.assert_unmodified()

    def test_checksum_list_is_verified(self):
        path = self.package / 'SHA256SUMS.txt'
        path.write_text(path.read_text().replace('  FreeAgent', '  absent-file'))
        with self.assertRaisesRegex(SystemExit, 'checksum list differs'):
            installer.preflight(self.args)
        self.assert_unmodified()

    def test_used_portable_directory_is_rejected(self):
        (self.package / 'data').mkdir()
        with self.assertRaisesRegex(SystemExit, 'already contains user data'):
            installer.preflight(self.args)
        self.assert_unmodified()

    @unittest.skipUnless(os.name == 'posix', 'Linux service layout')
    def test_only_installed_copy_may_have_expected_data_link(self):
        state = self.root / 'instance-state'
        state.mkdir(mode=0o700)
        (state/'instances.json').write_text('{}')
        (self.package/'data').symlink_to(state, target_is_directory=True)
        with self.assertRaisesRegex(SystemExit, 'already contains user data'):
            installer.verify_package(self.package)
        self.assertEqual(installer.verify_package(self.package, instance_state=state), self.manifest)
        with self.assertRaisesRegex(SystemExit, 'Unexpected installed data link'):
            installer.verify_package(self.package, instance_state=self.root/'wrong')
        (self.package/'unexpected').symlink_to(state, target_is_directory=True)
        with self.assertRaisesRegex(SystemExit, 'link or special file'):
            installer.verify_package(self.package, instance_state=state)

    @unittest.skipUnless(os.name == 'posix', 'Linux service layout')
    def test_resume_requires_exact_incomplete_installation(self):
        account = types.SimpleNamespace(pw_uid=1234, pw_gecos='FreeAgent service')
        installer.pwd.getpwnam.side_effect = None
        installer.pwd.getpwnam.return_value = account
        state = installer.STATE_ROOT / self.args.unit
        data = state / 'data' / self.manifest['data_format']
        data.mkdir(parents=True)
        for name in ('config.json', 'postgres.json'):
            (data/name).write_text('{}')
        target = Path(self.args.prefix)/'releases'/('v7.11.0-dev.1-'+'a'*12)
        shutil.copytree(self.package, target)
        with self.assertRaisesRegex(SystemExit, 'Unknown installation'):
            installer.preflight(self.args)
        self.args.resume = True
        real_stat = Path.stat
        def fixture_stat(p, *args, **kwargs):
            info = real_stat(p, *args, **kwargs)
            values = list(info)
            values[4] = account.pw_uid if p.is_relative_to(state) else 0
            values[0] &= ~0o022
            return os.stat_result(values)
        with patch.object(Path, 'stat', fixture_stat):
            self.assertEqual(installer.preflight(self.args)['target'], target)
            (data/'postgresql').mkdir()
            (data/'postgresql/postmaster.pid').touch()
            with self.assertRaisesRegex(SystemExit, 'interrupted first'):
                installer.preflight(self.args)
            (data/'postgresql/postmaster.pid').unlink()
            (target/'bin/freeagent').write_text('changed')
            with self.assertRaisesRegex(SystemExit, 'Package (integrity|size)'):
                installer.preflight(self.args)
            (Path(self.args.prefix)/'unrelated').touch()
            with self.assertRaisesRegex(SystemExit, 'interrupted first'):
                installer.preflight(self.args)
        self.mutations.assert_not_called()

    def test_failed_publication_retains_the_existing_file(self):
        path = self.root / 'managed-file'
        path.write_text('original')
        with patch.object(installer.os, 'replace', side_effect=OSError('publication failed')):
            with self.assertRaises(OSError):
                installer.atomic_text(path, 'new content', 0o600)
        self.assertEqual(path.read_text(), 'original')
        self.assertEqual(list(self.root.glob('.managed-file.*')), [])

    def test_publication_installs_complete_text_and_cleans_staging(self):
        path = self.root / 'managed-file'
        installer.atomic_text(path, 'complete\ncontent\n', 0o600)
        self.assertEqual(path.read_bytes(), b'complete\ncontent\n')
        if os.name == 'posix':
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)
        self.assertEqual(list(self.root.glob('.managed-file.*')), [])


class BootstrapTests(unittest.TestCase):
    @unittest.skipUnless(os.name == 'posix','Linux HTTPS gateway')
    def test_gateway_is_not_owner(self):
        from web_gateway import endpoint, gateway_config
        self.assertEqual(endpoint('https://agent.example.org','0.0.0.0'),
                         ('https://agent.example.org:8443','0.0.0.0',8443))
        for bad in ('http://a','https://0.0.0.0','https://a/p','https://a:8443#x','https://a:443'):
            with self.assertRaises(ValueError):
                endpoint(bad,'127.0.0.1')
        cfg=gateway_config('https://agent.example.org:8443','127.0.0.1','/run/test/web.sock','/run/credentials/test')
        self.assertIn('reverse_proxy unix//run/test/web.sock',cfg)
        self.assertIn('header_up -X-FreeAgent-Attach',cfg)
        self.assertNotIn('8765',cfg)

    def test_direct_requires_an_explicit_choice(self):
        args=argparse.Namespace(resume=False,webui=None,public_proxy_user=None,
                                admin_password_file=None,direct_https=False)
        with patch.object(installer.sys,'stdin',io.StringIO('\n')),contextlib.redirect_stderr(io.StringIO()):
            installer.choose_network(args,None,True)
        self.assertFalse(args.direct_https)
        with patch.object(installer.sys,'stdin',io.StringIO('y\n')),contextlib.redirect_stderr(io.StringIO()):
            installer.choose_network(args,{'webui': True},True)
        self.assertFalse(args.direct_https)

    def test_deterministic_script(self):
        script = release.render_installer('v1.2.3', '1'*64)
        self.assertEqual(script, release.render_installer('v1.2.3', '1'*64))
        self.assertIn(b'1'*64, script)
        with self.assertRaises(ValueError):
            release.render_installer('bad/version', '0'*64)

    @unittest.skipUnless(os.name == 'posix', 'POSIX shell')
    def test_pipe_requires_complete_script(self):
        script = release.render_installer('v1.2.3', '1'*64)
        command = ['sh', '-s', '--', '--help']
        output = subprocess.run(command, input=script, capture_output=True, check=True)
        self.assertIn(b'--no-webui', output.stdout)
        self.assertNotIn(b'--package', output.stdout)
        broken = subprocess.run(command, input=script.split(b'\nFREEAGENT_PY\n')[0], capture_output=True)
        self.assertNotEqual(broken.returncode, 0)
        self.assertNotIn(b'--no-webui', broken.stdout)


if __name__ == '__main__':
    unittest.main()
