"""Owner's web command runner. Separate unprivileged UID; no Studio secrets or DB access."""
import json
import grp
import pwd
import os
import selectors
import signal
import socketserver
import subprocess
import threading
import time
import uuid
from http.server import BaseHTTPRequestHandler
from pathlib import Path

HOME=Path(os.environ.get('EMBER_CONSOLE_HOME','/var/lib/ember-console'))
WORK=HOME/'workspace';STATE=HOME/'state';SOCKET=Path(os.environ.get('EMBER_CONSOLE_SOCKET','/run/ember-console/control.sock'))
for p in (WORK,STATE):p.mkdir(parents=True,exist_ok=True)
mutex=threading.Lock();running={};cancelled=set()

def save(value):
    path=STATE/(value['id']+'.json');temporary=path.with_suffix('.tmp')
    temporary.write_text(json.dumps(value,ensure_ascii=False));temporary.replace(path)

def records():
    result=[]
    for path in sorted(STATE.glob('*.json'),key=lambda p:p.stat().st_mtime,reverse=True)[:30]:
        try:result.append(json.loads(path.read_text()))
        except (ValueError,OSError):continue
    return result

def kill_commands():
    if pwd.getpwuid(os.getuid()).pw_name!='ember-console':return
    # This UID belongs exclusively to this runner. Catch shell children that detach their process group.
    for path in Path('/proc').iterdir():
        if path.name.isdigit() and int(path.name)!=os.getpid():
            try:
                if path.stat().st_uid==os.getuid():os.kill(int(path.name),signal.SIGKILL)
            except (OSError,ProcessLookupError):pass

def execute(value):
    output=bytearray();selector=selectors.DefaultSelector();started=time.monotonic();reason=''
    env={'HOME':str(WORK),'PATH':str(WORK/'bin')+':'+str(WORK/'.local/bin')+':/opt/ember-studio/console-tools:/usr/local/bin:/usr/bin:/bin','LANG':'C.UTF-8','TERM':'xterm-256color','PYTHONUNBUFFERED':'1','HF_HOME':str(WORK/'hf-cache'),'PIP_CACHE_DIR':str(WORK/'pip-cache'),'XDG_CACHE_HOME':str(WORK/'.cache')}
    process=None
    try:
        process=subprocess.Popen(['/bin/bash','--noprofile','--norc','-c',value['command']],cwd=WORK,env=env,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.STDOUT,start_new_session=True)
        with mutex:running[value['id']]=process
        selector.register(process.stdout,selectors.EVENT_READ)
        while True:
            events=selector.select(.25)
            for event,_ in events:
                chunk=os.read(event.fileobj.fileno(),8192)
                if chunk:
                    output.extend(chunk)
                    if len(output)>262144:del output[:-262144]
                else:selector.unregister(event.fileobj)
            if time.monotonic()-started>1200:reason='Lệnh vượt 20 phút; đã dừng.'
            if os.statvfs(WORK).f_bavail*os.statvfs(WORK).f_frsize<2*1024**3:reason='Đĩa còn dưới 2 GB; đã dừng lệnh.'
            value.update(output=output.decode(errors='replace'),updated=int(time.time()))
            with mutex:was_cancelled=value['id'] in cancelled
            if reason or was_cancelled:
                reason=reason or 'Đã dừng theo yêu cầu.'
                kill_commands()
            save(value)
            if process.poll() is not None and not selector.get_map():break
        # A completed shell may have left background children in its process group.
        kill_commands()
        value.update(status='cancelled' if reason else 'completed',exit_code=process.wait(),output=output.decode(errors='replace')+('\n'+reason if reason else ''))
    except Exception as error:
        value.update(status='failed',output='Chạy lệnh chưa hoàn tất: '+type(error).__name__)
        if process:
            try:os.killpg(process.pid,signal.SIGKILL)
            except ProcessLookupError:pass
    finally:
        selector.close();value['updated']=int(time.time());save(value)
        with mutex:running.pop(value['id'],None);cancelled.discard(value['id'])

class Handler(BaseHTTPRequestHandler):
    def log_message(self,*args):pass
    def reply(self,status,value):
        raw=json.dumps(value,ensure_ascii=False).encode();self.send_response(status);self.send_header('Content-Type','application/json');self.send_header('Content-Length',str(len(raw)));self.end_headers()
        try:self.wfile.write(raw)
        except (BrokenPipeError,ConnectionResetError):pass
    def do_GET(self):
        if self.path!='/runs':return self.reply(404,{'error':'not_found'})
        values=records()[:10]
        for value in values:value['output']=value.get('output','')[-32000:]
        return self.reply(200,{'runs':values,'workspace':str(WORK),'user':'ember-console','interactive':False})
    def do_POST(self):
        size=int(self.headers.get('Content-Length','0'))
        if not 0<size<=16000:return self.reply(400,{'error':'Lệnh quá dài hoặc trống.'})
        try:body=json.loads(self.rfile.read(size))
        except ValueError:return self.reply(400,{'error':'Dữ liệu chưa hợp lệ.'})
        if self.path=='/runs':
            command=str(body.get('command','')).strip()
            if not command or len(command)>8000:return self.reply(400,{'error':'Nhập lệnh tối đa 8.000 ký tự.'})
            with mutex:
                if running:return self.reply(409,{'error':'Dừng hoặc chờ lệnh hiện tại trước.'})
                value={'id':str(uuid.uuid4()),'command':command,'status':'running','output':'','created':int(time.time()),'updated':int(time.time())}
                running[value['id']]=None;save(value)
            threading.Thread(target=execute,args=(value,),daemon=True).start()
            return self.reply(202,{'id':value['id']})
        if self.path.startswith('/runs/') and self.path.endswith('/cancel'):
            identity=self.path.split('/')[2]
            try:uuid.UUID(identity)
            except ValueError:return self.reply(400,{'error':'Mã lệnh chưa hợp lệ.'})
            with mutex:
                process=running.get(identity)
                if identity in running:cancelled.add(identity)
            if process:
                kill_commands()
            return self.reply(200,{'ok':True})
        return self.reply(404,{'error':'not_found'})

class Server(socketserver.ThreadingMixIn,socketserver.UnixStreamServer):
    daemon_threads=True

if __name__=='__main__':
    if pwd.getpwuid(os.getuid()).pw_name!='ember-console':raise RuntimeError('Run only as ember-console')
    for value in records():
        if value.get('status')=='running':value.update(status='failed',output=value.get('output','')+'\nWorker đã khởi động lại.');save(value)
    SOCKET.parent.mkdir(parents=True,exist_ok=True);SOCKET.unlink(missing_ok=True)
    server=Server(str(SOCKET),Handler);os.chown(SOCKET,-1,grp.getgrnam('ember-studio').gr_gid);os.chmod(SOCKET,0o660);server.serve_forever()
