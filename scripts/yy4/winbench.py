from pathlib import Path
import os,json,time,shutil,subprocess,sys
assert os.environ['RUNNER_ENVIRONMENT']=='github-hosted' and os.environ['GITHUB_REPOSITORY']=='fishknowsss/YouYu'
base=Path(os.environ['RUNNER_TEMP']).resolve()
apps=base/'apps'
out=base/'frames'
mac=sys.platform=='darwin'
saved=Path.home()/'Library/Application Support/YouYu'
if mac:assert not saved.exists()
if not mac:
 import ctypes as c
 assert not c.windll.shell32.IsUserAnAdmin()
 c.windll.user32.SetCursorPos(3,3)
for theme in ('light','dark'):
 for key in ['N']:
  prefix=key+'-'+theme
  env=os.environ.copy()
  root=saved if mac else base/prefix/'YouYu'
  if not mac:
   for variable in ['APPDATA','LOCALAPPDATA','TEMP','TMP','XDG_RUNTIME_DIR']:env[variable]=str(root.parent)
   env['WEBVIEW2_USER_DATA_FOLDER']=str(root/'WebView2')
  assert not root.exists()
  shutil.copytree(apps/'large',root)
  f=root/'v2/settings.json'
  data=json.loads(f.read_bytes());data.update(themePreference=theme,desktopPetEnabled=False)
  f.write_text(json.dumps(data,ensure_ascii=False),encoding='utf8')
  env.update(YY_INSPECT=prefix)
  assert 'YOUYU_NATIVE_UI' not in env
  exe=apps/('C' if key=='N' else key)/('YouYu.app/Contents/MacOS/YouYu' if mac else 'YouYu.exe')
  proc=subprocess.Popen([exe],cwd=exe.parent,env=env)
  try:
   for i in range(1200):
    if (out/(prefix+'-done.txt')).exists():break
    if (out/(prefix+'-error.txt')).exists() or proc.poll()!=None:break
    time.sleep(.1)
   print(prefix,proc.poll(),len(list(out.glob(prefix+'*.png'))))
  finally:
   if proc.poll()==None:
    subprocess.run([exe,'--quit-for-setup'],cwd=exe.parent,env=env,timeout=12)
    try:proc.wait(8)
    except subprocess.TimeoutExpired:proc.terminate();proc.wait(5)
   if mac:shutil.move(saved,base/('saved-'+prefix))
   time.sleep(1)
assert len(list(out.glob('*-done.txt')))==2

for theme in ('light','dark'):
 pages='easy picker quick home preview nodes search grid gridsearch test traffic connections pet settings subscriptions network advanced'.split()
 for page in pages:
  code='N-'+theme+'-'+page
  state=(out/(code+'-state.txt')).read_text()
  assert '4096' in state,(code,state)
  for i in range(2):
   raw=(out/(code+'-'+str(i)+'.png')).read_bytes()
   assert raw.startswith(bytes([137,80,78,71])) and len(raw)>4000,code
 print('Default native main,',theme,len(pages),'states, two captures each, 4096 nodes')
