#!/usr/bin/env python3
"""Run the real multi-Core Web UI on an isolated managed-PG host; never use production data."""
import argparse,json,os,subprocess,tempfile,time,urllib.request
from pathlib import Path

def main():
 p=argparse.ArgumentParser(description=__doc__)
 p.add_argument('--engine',required=True);p.add_argument('--runtime',required=True);p.add_argument('--output',default='output/instance-web-acceptance');p.add_argument('--channel',default='msedge');p.add_argument('--keep',action='store_true',help='leave only the isolated default Owner open for UI review')
 a=p.parse_args();repo=Path(__file__).resolve().parents[1];engine=Path(a.engine).resolve();out=Path(a.output).resolve();out.mkdir(parents=True,exist_ok=True)
 root=Path(tempfile.mkdtemp(prefix='host-',dir=out));data=root/'data';work=root/'workspace';work.mkdir()
 env=dict(os.environ,APPDATA=str(root/'config'),XDG_CONFIG_HOME=str(root/'config'),FREEAGENT_KEYS_FILE=str(root/'keys.json'),FREEAGENT_DATA_DIR=str(data),FREEAGENT_POSTGRES_BIN=str(Path(a.runtime).resolve()/'bin'),FREEAGENT_UI_TEST_ROOT=str(root),FREEAGENT_UI_ARTIFACTS=str(root/'browser'),FREEAGENT_BROWSER_CHANNEL=a.channel)
 env.pop('FREEAGENT_PG_SERVICE_FILE',None)
 def cli(*args):
  r=subprocess.run([str(engine),*args],env=env,capture_output=True,text=True,timeout=90)
  if r.returncode:raise RuntimeError('Isolated CLI failed: '+args[0])
  return r.stdout
 cli('init','--data-dir',str(data),'--workspace',str(work));cli('config','model','--id','echo','--provider','echo')
 cli('coord','init','review');cli('coord','start','review')
 log=(root/'owner.log').open('wb');owner=subprocess.Popen([str(engine),'web','--data-dir',str(data),'--port','0','--private-daemon'],env=env,stdout=log,stderr=log)
 passed=False
 try:
  for _ in range(100):
   if (data/'engine.json').exists():break
   if owner.poll() is not None:raise RuntimeError('Isolated Owner exited')
   time.sleep(.1)
  r=subprocess.run(['node',str(repo/'internal/chatui/scripts/browser-instances.cjs')],cwd=repo,env=env,timeout=240)
  if r.returncode:return r.returncode
  passed=True
  print(json.dumps({'ok':True,'artifacts':str(root/'browser'),'kept_default':a.keep}))
  return 0
 finally:
  try:cli('coord','stop','review')
  except Exception:pass
  if not (a.keep and passed):
   try:cli('instance','stop','review')
   except Exception:pass
   if owner.poll() is None:
    try:
     info=json.loads((data/'engine.json').read_text());key=(data/'chat.secret').read_text().strip()
     req=urllib.request.Request(info['origin']+'/api/attach/handoff',data=b'{"cancel_active":false}',headers={'Origin':info['origin'],'X-FreeAgent-Key':key,'Content-Type':'application/json'})
     urllib.request.urlopen(req,timeout=5).close();owner.wait(timeout=30)
    except Exception:owner.terminate();owner.wait(timeout=20)
  log.close()
if __name__=='__main__':raise SystemExit(main())
