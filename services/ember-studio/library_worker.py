"""Resumable, bounded model downloads from HF, ModelScope and direct HTTPS."""
import hashlib
import json
import os
import re
import shutil
import time
from pathlib import Path
os.environ.setdefault('HF_HUB_DISABLE_XET','1')
from huggingface_hub import hf_hub_download
from tqdm.auto import tqdm
from common import ROOT,init,db,key
from model_library import init_library,repo_name,safe_file,hardware
from source_http import open_source,SourceError

class Cancelled(Exception):pass

def check(job):
    with db() as c:row=c.execute('SELECT cancel FROM model_download WHERE id=?',(job,)).fetchone()
    if not row or row['cancel']:raise Cancelled()

def hash_file(path):
    digest=hashlib.sha256()
    with path.open('rb') as f:
        for chunk in iter(lambda:f.read(1024*1024),b''):digest.update(chunk)
    return digest.hexdigest()

def http_file(file,target,job,progress):
    target.parent.mkdir(parents=True,exist_ok=True)
    if target.exists():
        if (not file['size'] or target.stat().st_size==file['size']) and (not file.get('sha256') or hash_file(target)==file['sha256']):
            progress(target.stat().st_size);return target.stat().st_size
        target.unlink()
    partial=target.with_name(target.name+'.incomplete')
    for attempt in range(3):
        check(job)
        offset=partial.stat().st_size if partial.exists() else 0
        try:
            with open_source(file['url'],headers={'Range':'bytes='+str(offset)+'-'} if offset else {}) as response:
                if offset and response.status==206:
                    if not response.headers.get('Content-Range','').startswith('bytes '+str(offset)+'-'):raise SourceError('Máy chủ trả sai vị trí tải tiếp.')
                    mode='ab'
                else:offset=0;mode='wb'
                content_type=response.headers.get('Content-Type','')
                if 'text/html' in content_type:raise SourceError('Nguồn trả trang HTML thay vì tệp model.')
                with partial.open(mode) as output:
                    for chunk in iter(lambda:response.read(512*1024),b''):
                        check(job)
                        if shutil.disk_usage(ROOT).free<len(chunk)+2*1024**3:raise SourceError('Đĩa gần đầy; dừng để giữ 2 GB cho hệ thống.')
                        output.write(chunk);offset+=len(chunk);progress(offset)
            if file['size'] and offset!=file['size']:raise SourceError('Tệp tải chưa đủ kích thước; sẽ thử tải tiếp.')
            if file.get('sha256') and hash_file(partial)!=file['sha256']:
                partial.unlink();raise SourceError('SHA-256 không khớp; tệp chưa được nhập vào thư viện.')
            if target.suffix.lower()=='.gguf':
                with partial.open('rb') as f:
                    if f.read(4)!=b'GGUF':partial.unlink();raise SourceError('Tệp không có header GGUF hợp lệ.')
            partial.replace(target);return offset
        except Cancelled:raise
        except (SourceError,OSError) as error:
            if isinstance(error,SourceError) and error.status in (401,403,404):raise
            if attempt==2:raise
            time.sleep(attempt+1)
    raise SourceError('Chưa tải được tệp.')

def download(job):
    plan=json.loads(job['plan']);repo=repo_name(plan['repo']);source=plan.get('source','huggingface')
    done=0;stamp=0;check(job['id'])
    if source!='huggingface':folder=ROOT/'sources'/hashlib.sha256(repo.encode()).hexdigest()/plan['revision']
    for file in plan['files']:
        safe_file(file['name']);check(job['id'])
        def progress(n):
            nonlocal stamp
            now=time.monotonic()
            if now-stamp>.4:
                check(job['id']);stamp=now
                if shutil.disk_usage(ROOT).free<2*1024**3:raise SourceError('Đĩa gần đầy; cần giữ 2 GB cho hệ thống.')
                with db() as c:c.execute('UPDATE model_download SET done=?,updated=? WHERE id=?',(done+int(n),int(time.time()),job['id']))
        if source=='huggingface':
            class Meter(tqdm):
                def update(self,n=1):
                    result=super().update(n);progress(self.n);return result
            last=None
            for attempt in range(3):
                check(job['id'])
                if shutil.disk_usage(ROOT).free<2*1024**3:raise SourceError('Đĩa gần đầy; cần giữ 2 GB cho hệ thống.')
                try:
                    path=hf_hub_download(repo_id=plan.get('origin_repo',repo),filename=file['name'],revision=plan['revision'],cache_dir=ROOT/'models',token=key('huggingface') or False,tqdm_class=Meter)
                    actual=Path(path).stat().st_size;break
                except Cancelled:raise
                except Exception as e:
                    last=e;status=getattr(getattr(e,'response',None),'status_code',0)
                    if status in (401,403,404) or attempt==2:raise
                    time.sleep(attempt+1)
            folder=ROOT/'models'/('models--'+plan.get('origin_repo',repo).replace('/','--'))/'snapshots'/plan['revision']
        elif source=='console':
            from console_files import open_workspace
            target=folder/file['name'];target.parent.mkdir(parents=True,exist_ok=True)
            temp=target.with_name(target.name+'.incomplete');actual=0
            with open_workspace(file['workspace_path']) as input_file,temp.open('wb') as output:
                for chunk in iter(lambda:input_file.read(512*1024),b''):
                    check(job['id'])
                    if shutil.disk_usage(ROOT).free<len(chunk)+2*1024**3:raise SourceError('Không đủ đĩa để nhập tệp.')
                    output.write(chunk);actual+=len(chunk);progress(actual)
            temp.replace(target)
        else:actual=http_file(file,folder/file['name'],job['id'],progress)
        if file['size'] and actual!=file['size']:raise SourceError('Tệp tải không đủ kích thước. Thử tải tiếp.')
        done+=actual
        with db() as c:c.execute('UPDATE model_download SET done=?,updated=? WHERE id=?',(done,int(time.time()),job['id']))
    check(job['id'])
    # GGUF entries point at the first shard/file; Safetensors entries point at their directory.
    model_path=folder/next(f['name'] for f in plan['files'] if f['name'].lower().endswith('.gguf')) if plan.get('format')=='gguf' else folder
    metadata={k:v for k,v in plan.items() if k not in ('files','choices')}
    if plan.get('format')=='gguf':
        with model_path.open('rb') as f:
            if f.read(4)!=b'GGUF':raise SourceError('Header GGUF chưa hợp lệ; model chưa nhập vào thư viện.')
        # HTTP sources sometimes omit Content-Length: use the measured size after download.
        limits=hardware();reasons=[]
        if done>int(limits['ram']*.38):reasons.append('GGUF vượt dự toán RAM của worker hiện tại; tệp đã được lưu.')
        if not Path('/opt/ember-studio/llama/llama-server').is_file():reasons.append('Engine llama.cpp chưa sẵn sàng.')
        metadata.update(bytes=done,compatible=not reasons,runnable=not reasons,trainable=False,reasons=reasons)

    with db() as c:
        c.execute('INSERT INTO local_model VALUES(?,?,?,?,?,?) ON CONFLICT(repo) DO UPDATE SET revision=excluded.revision,path=excluded.path,bytes=excluded.bytes,metadata=excluded.metadata',(repo,plan['revision'],str(model_path),done,json.dumps(metadata,ensure_ascii=False),int(time.time())))
        c.execute("UPDATE model_download SET status='completed',done=?,total=?,updated=? WHERE id=?",(done,done,int(time.time()),job['id']))

def error_message(error):
    if isinstance(error,(SourceError,ValueError)):return str(error)[:500]
    status=getattr(getattr(error,'response',None),'status_code',0)
    name=type(error).__name__
    if status in (401,403) or 'Gated' in name:return 'HTTP '+str(status or 403)+': Model cần token/quyền truy cập. Lưu Hugging Face token và chấp nhận giấy phép tại trang model.'
    if status==404 or 'EntryNotFound' in name:return 'HTTP 404: Kho hoặc tệp đã đổi/không tồn tại. Kiểm tra lại từ nguồn trước khi tải tiếp.'
    if status==429:return 'HTTP 429: Hugging Face giới hạn lượt. Lưu token, chờ rồi thử tải tiếp hoặc chọn nguồn khác.'
    if isinstance(error,OSError) and error.errno==28:return 'Đĩa VPS đã đầy. Gỡ model/cache không dùng trước khi tải tiếp.'
    return 'Kết nối tải bị ngắt ('+name+'). Phần cache đã giữ; có thể thử tải tiếp.'

if __name__=='__main__':
    init();init_library()
    with db() as c:c.execute("UPDATE model_download SET status='queued',error='' WHERE status='running'")
    while True:
        with db() as c:
            job=c.execute("SELECT * FROM model_download WHERE status='queued' ORDER BY created LIMIT 1").fetchone()
            if job:c.execute("UPDATE model_download SET status='running',updated=? WHERE id=?",(int(time.time()),job['id']))
        if not job:time.sleep(2);continue
        try:download(dict(job))
        except Exception as error:
            with db() as c:cancelled=c.execute('SELECT cancel FROM model_download WHERE id=?',(job['id'],)).fetchone()
            status='cancelled' if isinstance(error,Cancelled) or cancelled and cancelled['cancel'] else 'failed'
            with db() as c:c.execute('UPDATE model_download SET status=?,error=?,updated=? WHERE id=?',(status,'' if status=='cancelled' else error_message(error),int(time.time()),job['id']))
