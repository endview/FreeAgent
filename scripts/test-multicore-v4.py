#!/usr/bin/env python3
"""V4 acceptance against fresh local Owners, managed PG and a synthetic Provider."""
import argparse
import hashlib
import http.server
import json
import os
from pathlib import Path
import socket
import shutil
import subprocess
import tempfile
import threading
import time
import urllib.request


def until(check, label, timeout=45):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        value = check()
        if value:
            return value
        time.sleep(0.2)
    raise AssertionError(label)


class Model(http.server.BaseHTTPRequestHandler):
    calls = []
    fixture_key = 'v4-synthetic-provider-sentinel'

    def log_message(self, *args):
        pass

    def do_POST(self):
        assert self.headers.get('Authorization') == 'Bearer ' + self.fixture_key
        request = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
        messages = request['messages']
        prompt = str(next(m['content'] for m in reversed(messages) if m['role'] == 'user'))
        tools = [m for m in messages if m['role'] == 'tool']
        self.calls.append((prompt, len(tools)))
        message = {'role': 'assistant', 'content': 'Fixture conversation ready.'}
        reason = 'stop'
        if 'named-evidence' in prompt and 'Assigned objective:' in prompt:
            sample = 'tests.txt' if 'verify review' in str(messages[0]) else 'logic.txt'
            if not tools:
                reason = 'tool_calls'
                message = {'role':'assistant','content':'','tool_calls':[{
                    'id':'member-read','type':'function','function':{'name':'file_read',
                    'arguments':json.dumps({'path':sample})}}]}
            else:
                assert 'fixture-' + sample in str(tools)
                message['content'] = 'Reviewed ' + sample
        elif 'Read the sample' in prompt:
            if not tools:
                reason = 'tool_calls'
                message = {'role': 'assistant', 'content': '', 'tool_calls': [{
                    'id': 'fixture-read', 'type': 'function',
                    'function': {'name': 'file_read', 'arguments': '{"path":"freeagent-preflight.txt"}'},
                }]}
            else:
                message['content'] = json.dumps({'text': 'Fixture read completed.',
                    'citations': [{'path': 'freeagent-preflight.txt', 'quote': 'FreeAgent preflight'}]})
        data = json.dumps({'id': 'fixture', 'choices': [{'index': 0, 'message': message, 'finish_reason': reason}],
                           'usage': {'prompt_tokens': 50, 'completion_tokens': 10, 'total_tokens': 60}}).encode()
        self.send_response(200)
        self.send_header('Content-Type', 'application/json')
        self.send_header('Content-Length', str(len(data)))
        self.end_headers()
        self.wfile.write(data)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--engine', required=True, type=Path)
    parser.add_argument('--runtime', required=True, type=Path)
    parser.add_argument('--output', required=True, type=Path)
    parser.add_argument('--browser', help='optional Playwright Chromium channel, e.g. msedge')
    parser.add_argument('--previous-engine', type=Path, help='also exercise upgrade and code rollback with synthetic data')
    parser.add_argument('--members', action='store_true', help='exercise opt-in member and peer settings')
    parser.add_argument('--member-browser', help='exercise the isolated UI with actual file evidence')
    a = parser.parse_args()
    a.output.mkdir(parents=True, exist_ok=True)
    root = Path(tempfile.mkdtemp(prefix='v4-', dir=a.output.resolve()))
    repo = Path(__file__).resolve().parents[1]
    data = root / 'data'
    work = root / 'workspace'
    work.mkdir()
    env = dict(os.environ, APPDATA=str(root/'config'), XDG_CONFIG_HOME=str(root/'config'),
               FREEAGENT_KEYS_FILE=str(root/'keys.json'), FREEAGENT_DATA_DIR=str(data),
               FREEAGENT_POSTGRES_BIN=str(a.runtime.resolve()/'bin'), FREEAGENT_UI_TEST_ROOT=str(root),
               FREEAGENT_UI_ARTIFACTS=str(root/'browser'), FREEAGENT_BROWSER_CHANNEL=a.browser or '')
    env.pop('FREEAGENT_PG_SERVICE_FILE', None)
    def fixture_binary(source, label):
        source = source.resolve(strict=True)
        manifest = source.parent.parent/'manifest.json'
        if source.parent.name.lower() != 'bin' or not manifest.is_file():
            return str(source)
        # A portable binary stores its index beside the package, regardless of XDG.
        package = root/'portable'
        stage = package/'bin'
        stage.mkdir(parents=True, exist_ok=True)
        executable = stage/(label+'-'+source.name)
        shutil.copy2(source, executable)
        shutil.copy2(manifest, package/'manifest.json')
        return str(executable)

    engine = fixture_binary(a.engine, 'candidate')
    previous = fixture_binary(a.previous_engine, 'previous') if a.previous_engine else None
    fixture = http.server.ThreadingHTTPServer(('127.0.0.1', 0), Model)
    threading.Thread(target=fixture.serve_forever, daemon=True).start()
    owner = None

    def cli(*args, payload=None, allow_failure=False, binary=engine):
        r = subprocess.run([binary, *args], env=env, input=payload, text=True, encoding='utf-8',
                           capture_output=True, timeout=90)
        if r.returncode and not allow_failure:
            raise RuntimeError('Fixture CLI failed: ' + args[0] + ' ' + args[1])
        return r.stdout

    def read(directory, name):
        return json.loads((directory/name).read_text(encoding='utf-8'))

    def api(directory, path, body=None, method=None):
        info = read(directory, 'engine.json')
        key = (directory/'chat.secret').read_text(encoding='utf-8').strip()
        req = urllib.request.Request(info['origin']+'/api/'+path, method=method,
            data=None if body is None else json.dumps(body).encode(),
            headers={'Origin':info['origin'], 'X-FreeAgent-Key':key, 'Content-Type':'application/json'})
        with urllib.request.urlopen(req, timeout=95) as response:
            result = json.load(response)
        assert Model.fixture_key not in json.dumps(result), 'Provider secret in API result'
        return result

    def host(body=None):
        return api(data, 'instances', body)

    def mailbox(instance_data, action, **payload):
        return api(instance_data,'attach/mailbox', {'action':action, **payload})

    def wizard(name):
        p = host({'action':'wizard.preview','request_key':'wizard-test-'+name,'wizard':{
            'name':name, 'workspace_root':str(root/'workspaces'), 'mailbox':'team',
            'reuse_provider':True, 'receiving':True, 'model_source':'local'}})
        for step in range(1,9):
            command = {'action':'wizard.step','id':p['id'],'hash':p['hash'],'step':step}
            w = host(command)
            assert w['step'] == step, f"Wizard step {step} paused: {w.get('reason')}"
            if step in (1,3,4,6,7):
                repeated = host(command)
                assert repeated == w, 'Replaying a step changed the wizard'
        assert w['status'] == 'done'
        return w

    def start_owner(binary):
        assert not (data/'engine.json').exists(), 'Fixture discovery from another process'
        with (root/'owner.log').open('ab') as log:
            child = subprocess.Popen([binary,'web','--data-dir',str(data),'--port','0','--private-daemon'],
                                     env=env,stdout=log,stderr=log)
        return child

    def stop_fixture_owner(child):
        options = {'cancel_active': False}
        if child.args[0] == engine:
            options['require_settled'] = True
        response = api(data, 'attach/handoff', options)
        assert response.get('accepted') and not response.get('cancel_requested')
        assert child.wait(timeout=30)==0
        assert not (data/'postgresql/postmaster.pid').exists()

    try:
        initializer = previous or engine
        cli('init','--data-dir',str(data),'--workspace',str(work),binary=initializer)
        cli('key','add','--name','fixture','--url',f'http://127.0.0.1:{fixture.server_port}/v1',
            '--key-stdin',payload=Model.fixture_key+'\n',binary=initializer)
        cli('config','model','--id','fixture','--key','fixture','--model','fixture','--streaming','none','--default',
            binary=initializer)
        owner = start_owner(initializer)
        until(lambda: (data/'engine.json').is_file(), 'A did not start')
        if not previous:
            assert not host()['defaults']['model_id'], 'Disabled Provider offered for reuse'
        profile = api(data,'keys')['profiles'][0]
        api(data,'providers',{'id':profile['id'],'enabled':True},method='PUT')
        if previous:
            old_chat = api(data,'attach/conversation',{'title':'Synthetic pre-upgrade history','space_id':'local'})
            old_request = {'conversation_id':old_chat['id'],'request_key':'previous-build-run'}
            api(data,'attach/submit',{**old_request,'prompt':'Fixture pre-upgrade prompt'})
            def saved_run():
                status = api(data,'attach/status',old_request)
                return status['run'] if status['found'] and status['run']['status']=='completed' else None
            old_run = until(saved_run,'Previous build did not complete the fixture')
            files = [data/'config.json', data/'postgres.json', root/'keys.json']
            digests = [hashlib.sha256(p.read_bytes()).digest() for p in files]
            stop_fixture_owner(owner)
            used = len(Model.calls)
            assert used == 1, 'Expected one pre-upgrade model call'
            for binary in (engine, previous):
                owner = start_owner(binary)
                until(lambda: (data/'engine.json').is_file(), 'Owner did not start during upgrade rehearsal')
                assert saved_run()==old_run, 'Upgrade or rollback changed prior Run'
                assert [hashlib.sha256(p.read_bytes()).digest() for p in files]==digests
                assert not any((data/name).exists() for name in ('mailbox.json','coordination.json'))
                assert len(Model.calls)==used, 'Startup repeated the saved Run'
                stop_fixture_owner(owner)
            owner = start_owner(engine)
            until(lambda: (data/'engine.json').is_file(), 'Candidate did not start after rehearsal')
        boot = read(data,'engine.json')
        if a.member_browser:
            for name in ('tests.txt','logic.txt'):
                (work/name).write_text('fixture-'+name, encoding='utf8')
            subprocess.run(['node',str(repo/'internal/chatui/scripts/browser-members.cjs')],
                cwd=repo,env=dict(env,FREEAGENT_BROWSER_CHANNEL=a.member_browser,
                FREEAGENT_MEMBER_EVIDENCE='1'),check=True,timeout=125)
            for name in ('tests.txt','logic.txt'):
                assert (work/name).read_text(encoding='utf8')=='fixture-'+name
        assert not host()['enabled'] and host()['defaults']['model_id']=='fixture'
        if a.browser:
            subprocess.run(['node', str(repo/'internal/chatui/scripts/browser-multicore-v4.cjs')],
                           cwd=repo, env=env, check=True, timeout=200)
            B, C = [next(w for w in host()['wizards'] if w['options']['name']==n) for n in ('review-b','review-c')]
        else:
            B, C = wizard('review-b'), wizard('review-c')
        rows = {r['name']:r for r in host()['instances']}
        assert read(data,'engine.json')['generation']==boot['generation']
        assert B['core_id']!=C['core_id'] and B['profile_id']!=C['profile_id']
        assert rows['review-b']['receiving'] and rows['review-c']['receiving']
        target_dirs = {v['core_id']:Path(v['data_dir']).resolve()
                       for v in json.loads(cli('instance','list'))['instances']}
        b, c = target_dirs[B['core_id']], target_dirs[C['core_id']]
        assert all(path.is_relative_to(root) for path in (b,c)), 'Fixture escaped test root'
        chat = api(data,'attach/conversation',{'title':'V4 acceptance','space_id':'local'})
        count = len(Model.calls)
        targets = mailbox(data,'targets')['targets']
        assert {v['core_id'] for v in targets if v['eligible']} == {B['core_id'],C['core_id']}
        for _ in range(3):
            mailbox(data,'activate')
        previews = [mailbox(data,'preview',conversation_id=chat['id'],target=w['core_id'],
                            instructions='Read the sample '+name,materials='Only for '+name,version='1',
                            request_key='batch-test-'+name) for name,w in (('B',B),('C',C))]
        settings = mailbox(c,'status')['settings']
        mailbox(c,'configure',expected_revision=settings['revision'],enabled=False)
        items = [{'request_key':p['task']['request_key'],'hash':p['hash']} for p in previews]
        partial = mailbox(data,'send_batch',conversation_id=chat['id'],items=items)['items']
        assert [x['sent'] for x in partial]==[True,False]
        assert mailbox(data,'send_batch',conversation_id=chat['id'],items=items)['items'][0]['sent']
        settings['revision']=mailbox(c,'status')['settings']['revision']
        mailbox(c,'configure',expected_revision=settings['revision'],space_id=settings['space_id'],
                directory=settings['directory'],sample=settings['sample'],enabled=True)
        again=mailbox(data,'preview',conversation_id=chat['id'],target=C['core_id'],
                      instructions='Read the sample C',materials='Only for C',version='1',request_key='batch-test-C')
        assert mailbox(data,'send_batch',conversation_id=chat['id'],
            items=[{'request_key':again['task']['request_key'],'hash':again['hash']}])['items'][0]['sent']
        def received():
            out = mailbox(data,'status',conversation_id=chat['id'])['outgoing']
            return out if len(out)==2 and all(x.get('result') for x in out) else None
        out = until(received,'Missing independent results')
        for item in out:
            result=item['result']
            assert result['state']=='completed' and any('FreeAgent preflight' in e['text'] for e in result['evidence'] or []), (
                f"State={result['state']}, reason={result.get('reason')}, "
                f"evidence_count={len(result['evidence'] or [])}, model_calls={len(Model.calls)-count}")
        assert len(Model.calls)-count==4, 'Expected two tool calls and two final responses, no A call'
        if a.members:
            def peer(directory, action, **fields):
                return api(directory, 'attach/peer-model', dict(action=action, target=B['core_id'], **fields))

            def manage(action, **fields):
                return api(data, 'attach/manage-peer', dict(action=action, target=B['core_id'],
                    conversation_id=chat['id'], **fields))

            source = api(data,'attach/members',{'action':'list'})['core_id']
            op = api(b,'control/plan',{'kind':'model.set_profile','arguments':{'id':'review-local','provider':'echo'}})
            challenge = api(b,'control/confirmation?operation_id='+op['operation_id'])
            api(b,'control/confirm',{'operation_id':op['operation_id'],'code':challenge['code']})
            api(data,'chats/'+chat['id']+'/permission',{'mode':'full','confirmed':True})
            permit = peer(b,'grant',source=source,revision=0)
            assert 'review-local' in manage('models')['models']
            selection = dict(model='review-local',revision=permit['revision'])
            stale = manage('plan',**selection)
            revoke = peer(b,'grant',source='',revision=permit['revision'])
            try:
                manage('confirm',operation=stale['operation'],code=stale['code'],**selection)
            except urllib.error.HTTPError as error:
                assert 400 <= error.code < 500
            else:
                raise AssertionError('revoked peer approval accepted')
            permit = peer(b,'grant',source=source,revision=revoke['revision'])
            selection['revision'] = permit['revision']
            current = manage('plan',**selection)
            assert manage('confirm',operation=current['operation'],code=current['code'],**selection)['applied']
            assert manage('models')['default']=='review-local'
            assert all(api(node,'environment')['default_model']!='review-local' for node in (data,c))
            peer(b,'grant',source='',revision=permit['revision'])

        def coord(directory, action, **fields):
            return api(directory,'attach/coordination',{'action':action,**fields})
        for directory in (data,c):
            coord(directory,'configure',revision=0,enabled=True)
        shared={'id':'v4-shared','title':'Fixture','text':'shared content','members':[B['core_id'],C['core_id']]}
        coord(data,'document.publish',revision=0,**shared)
        before=coord(c,'document.read',id=shared['id'],revision=1)
        pg=read(b,'postgres.json')
        pid=b/'postgresql'/'postmaster.pid'
        assert pid.is_file() and (b/'engine.json').is_file()
        disable=host({'action':'preview','operation':'disable','target':'review-b','request_key':'disable-review-b'})
        disabled=host({'action':'submit','id':disable['id'],'hash':disable['hash'],'revision':disable['revision']})
        assert disabled['status']=='done', disabled.get('reason')
        until(lambda:not pid.is_file(),'B original PG did not exit')
        with socket.socket() as sock:
            assert sock.connect_ex(('127.0.0.1',pg['port']))!=0, 'PG unexpectedly queryable after Owner stop'
        assert b.is_dir() and not (b/'engine.json').exists() and (c/'engine.json').exists()
        assert coord(c,'document.read',id=shared['id'],revision=1)==before
        assert set(before['body']['members'])==set(shared['members'])
        mailbox(data,'sync')
        now = mailbox(data,'status',conversation_id=chat['id'])
        assert B['core_id'] not in {m['core_id'] for m in now['members']}, 'Revoked B still has valid mailbox membership'
        assert {r['request_key']:r['result'] for r in now['outgoing']} == {r['request_key']:r['result'] for r in out}, 'Stop altered delegation history'
        assert not next(r['eligible'] for r in mailbox(data,'targets')['targets'] if r['core_id']==B['core_id'])
        for action in ('remove','restore','purge'):
            try:
                host({'action':'preview','operation':action,'target':'review-b','request_key':'blocked-'+action})
            except urllib.error.HTTPError as error:
                assert error.code==409
            else:
                raise AssertionError('Unavailable lifecycle operation accepted: '+action)
        checks={'hot_activation':True,'separate_saved_profiles':True,'two_read_only_results':True,
                'partial_batch_replay':True,'no_model_on_receipt':True,'p0_same_pg_not_available':True,
                'disable_preserves_share':True,'irreversible_actions_unavailable':True,'browser':bool(a.browser)}
        if previous:
            checks['previous_history_credentials_and_code_rollback']=True
        if a.members:
            checks['peer_grant_revoke_apply_readback']=True
        if a.member_browser:
            checks['browser_member_evidence']=True
        (root/'results.json').write_text(json.dumps(checks,indent=2),encoding='utf-8')
        print(json.dumps({'checks':checks,'artifacts':str(root)},ensure_ascii=False))
    finally:
        for n in ('review-b','review-c'):
            cli('instance','stop',n,allow_failure=True)
        cli('coord','stop','team',allow_failure=True)
        if owner is not None and owner.poll() is None:
            try:
                api(data,'attach/handoff',{'require_settled':True})
                owner.wait(timeout=25)
            except Exception:
                owner.terminate()
                owner.wait(timeout=20)
        fixture.shutdown()
        fixture.server_close()


if __name__ == '__main__':
    main()
