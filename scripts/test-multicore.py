#!/usr/bin/env python3
"""Exercise two real local Owners and the mailbox in fresh managed PG clusters.

Uses synthetic echo models only. Never attaches to an existing instance or
reads deployment credentials. Artifacts remain under the ignored output tree.
"""
import argparse
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
import urllib.request


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--engine', required=True)
    parser.add_argument('--runtime', required=True)
    parser.add_argument('--output', default='output/multicore-acceptance')
    args = parser.parse_args()
    engine = str(Path(args.engine).resolve())
    output = Path(args.output).resolve()
    output.mkdir(parents=True, exist_ok=True)
    root = Path(tempfile.mkdtemp(prefix='local-', dir=output))
    env = dict(os.environ, APPDATA=str(root / 'config'), XDG_CONFIG_HOME=str(root / 'config'),
               FREEAGENT_KEYS_FILE=str(root / 'default-keys.json'),
               FREEAGENT_POSTGRES_BIN=str(Path(args.runtime).resolve() / 'bin'))
    env.pop('FREEAGENT_PG_SERVICE_FILE', None)
    env.pop('FREEAGENT_DATA_DIR', None)

    def cli(*command, expect=True, payload=None):
        result = subprocess.run([engine, *command], env=env, capture_output=True, text=True,
                                encoding='utf-8', timeout=90, input=None if payload is None else json.dumps(payload))
        if expect and result.returncode:
            raise RuntimeError('Isolated CLI failed: ' + command[0] + ' ' + result.stderr[-1200:])
        if not expect:
            return result
        return json.loads(result.stdout)

    def until(check, label, timeout=45):
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            value = check()
            if value:
                return value
            time.sleep(.25)
        raise RuntimeError('Timed out: ' + label)

    instances = []
    coord = None
    try:
        for name in ('alpha', 'beta'):
            work = root / ('work-' + name)
            work.mkdir()
            (work / 'report.txt').write_text('case 12: FAILED\n', encoding='utf-8')
            item = cli('instance', 'create', name, '--workspace', str(work))
            instances.append(item)
            cli('config', 'model', '--data-dir', item['data_dir'], '--id', 'echo', '--provider', 'echo')
        A, B = instances
        cli('spaces', 'new', '--data-dir', B['data_dir'], '--title', 'Remote review', '--yes')
        space = next(s for s in cli('spaces', 'list', '--data-dir', B['data_dir']) if s['title'] == 'Remote review')
        cli('spaces', 'permission', '--data-dir', B['data_dir'], '--space', space['id'], '--mode', 'ask', '--yes')
        coord = cli('coord', 'init', 'review')
        cli('coord', 'start', 'review')
        until(lambda: (Path(coord['data_dir']) / 'mailbox-discovery.json').is_file(), 'mailbox startup')
        for name in ('alpha', 'beta'):
            cli('coord', 'pair', 'review', '--instance', name)
            cli('instance', 'start', name)

        def api(item, path, body=None, secret=None):
            data = Path(item['data_dir'])
            info = json.loads((data / 'engine.json').read_text(encoding='utf-8'))
            token = secret or (data / 'chat.secret').read_text(encoding='utf-8').strip()
            request = urllib.request.Request(info['origin'] + '/api/attach/' + path,
                data=None if body is None else json.dumps(body).encode(),
                headers={'Origin': info['origin'], 'X-FreeAgent-Key': token, 'Content-Type': 'application/json'})
            with urllib.request.urlopen(request, timeout=5) as response:
                return json.load(response)

        def round_trip(item, key):
            chat = api(item, 'conversation', {'title': key, 'space_id': 'local'})
            api(item, 'submit', {'conversation_id': chat['id'], 'request_key': key, 'prompt': key})
            state = until(lambda: (lambda s: s if s.get('found') and s['run']['status'] == 'completed' else None)(
                api(item, 'status', {'conversation_id': chat['id'], 'request_key': key})), key)
            assert state['run']['output'] == 'Echo: ' + key
            return chat

        chat = round_trip(A, 'owner-A')
        round_trip(B, 'owner-B')
        rejected = False
        try:
            api(B, 'state', secret=(Path(A['data_dir']) / 'chat.secret').read_text().strip())
        except urllib.error.HTTPError as error:
            rejected = error.code in (401, 403)
        assert rejected, 'A capability authenticated to B'
        cli('mailbox', 'configure', '--data-dir', B['data_dir'], '--space', space['id'],
            '--directory', str(root / 'work-beta'), '--sample', 'report.txt', '--enabled')
        cli('mailbox', 'sync', '--data-dir', A['data_dir'])
        draft = cli('mailbox', 'preview', '--data-dir', A['data_dir'], '--session', chat['id'],
                    '--target', B['core_id'], '--instructions', 'Review the selected test report')
        cli('mailbox', 'send', '--data-dir', A['data_dir'], '--request', draft['task']['request_key'],
            '--confirm', draft['hash'])
        def received():
            status = cli('mailbox', 'status', '--data-dir', A['data_dir'], '--session', chat['id'])
            return status['outgoing'][0] if status['outgoing'] and status['outgoing'][0].get('result') else None
        result = until(received, 'delegation final result')
        assert result['result']['state'] == 'completed', result['result']['reason']
        view = api(A, 'chat', {'conversation_id': chat['id']})
        assert len(view['turns']) == 1, 'Receiving a result started an A Run'

        def coordinate(item, action, **body):
            return cli('coordinate', action, '--data-dir', item['data_dir'], '--json-stdin', payload=body)
        coordinate(A, 'configure', revision=0, enabled=True, arguments={})
        coordinate(B, 'configure', revision=0, enabled=True, target=space['id'], arguments={'rooms': True, 'writes': True})
        coordinate(A, 'document.publish', id='packaged-report', revision=0, title='Synthetic report', text='fixture version 1', members=[B['core_id']])
        document = coordinate(B, 'document.read', id='packaged-report', revision=1)
        assert document['body']['text'] == 'fixture version 1'
        coordinate(A, 'job.create', id='packaged-job', conversation_id=chat['id'], instructions='Review synthetic report', target=B['core_id'])
        def record(item, kind, object_id):
            return next((r for r in coordinate(item, kind+'.list') if r['id'] == object_id), None)
        until(lambda: (lambda r: r if r and r['body']['state'] == 'completed' else None)(record(A, 'job', 'packaged-job')), 'scheduled result')
        coordinate(A, 'room.save', id='packaged-room', revision=0, title='Synthetic room', members=[B['core_id']])
        coordinate(A, 'post.append', id='packaged-question', target='packaged-room', text='One synthetic reply, without a mention in your answer.', targets=[B['core_id']])
        until(lambda: len(coordinate(A, 'post.list', id='packaged-room')) == 2, 'room reply')
        coordinate(A, 'write.request', id='packaged-write', target=B['core_id'], tool='file_create', arguments={'path':'approved.txt','content':'exact synthetic content'})
        preview = until(lambda: (lambda r: r if r and r['body']['state'] == 'awaiting_approval' else None)(record(A, 'write', 'packaged-write')), 'write preview')
        approved_file = root / 'work-beta/approved.txt'
        assert not approved_file.exists(), 'Wrote before approval'
        coordinate(A, 'write.approve', id='packaged-write', revision=preview['revision'], hash=preview['body']['hash'])
        until(lambda: (lambda r: r if r and r['body']['state'] == 'completed' else None)(record(A, 'write', 'packaged-write')), 'approved write')
        assert approved_file.read_text(encoding='utf-8') == 'exact synthetic content'
        coordinate(A, 'write.request', id='packaged-write', target=B['core_id'], tool='file_create', arguments={'path':'approved.txt','content':'exact synthetic content'})
        assert len(coordinate(A, 'post.list', id='packaged-room')) == 2
        assert len(api(A, 'chat', {'conversation_id':chat['id']})['turns']) == 1, 'Coordination woke A without user input'
        cli('instance', 'stop', 'beta')
        until(lambda: not (Path(B['data_dir']) / 'engine.json').exists(), 'B stop')
        until(lambda: not (Path(B['data_dir']) / 'postgresql/postmaster.pid').exists(), 'B PG stop')
        round_trip(A, 'A-after-B-stop')
        assert (Path(A['data_dir']) / 'postgresql/postmaster.pid').is_file()
        for item in instances:
            log = Path(item['data_dir']).parent / 'logs/owner.log'
            assert '#key=' not in log.read_text(encoding='utf-8'), 'Launch capability leaked into logs'
        checks = {'two_owner_processes': True, 'independent_managed_pg': True,
                  'cross_instance_capability_rejected': True, 'mailbox_cli_round_trip': True,
                  'receipt_added_no_A_run': True, 'stop_B_preserves_A': True,
                  'shared_document': True, 'scheduled_job': True, 'room_reply_once': True,
                  'explicit_remote_write': True,
                  'launch_capability_absent_from_logs': True}
        (root / 'results.json').write_text(json.dumps(checks, indent=2), encoding='utf-8')
        print(json.dumps({'checks': checks, 'artifacts': str(root)}))
    finally:
        for item in reversed(instances):
            try:
                cli('instance', 'stop', item['name'], expect=False)
            except Exception:
                pass
        if coord:
            try:
                cli('coord', 'stop', 'review', expect=False)
                until(lambda: not (Path(coord['data_dir']) / 'mailbox-discovery.json').exists(), 'mailbox stop')
                until(lambda: not (Path(coord['data_dir']) / 'postgresql/postmaster.pid').exists(), 'mailbox PG stop')
            except Exception:
                pass


if __name__ == '__main__':
    main()
