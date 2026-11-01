"""Import regular model files/directories from the console, without following symlinks."""
import hashlib
import json
import os
import re
import stat
from pathlib import Path
from model_library import assess,safe_file,choose_files
from weight_metadata import safetensors_parameters

WORK=Path('/var/lib/ember-console/workspace')

def workspace_fd(name,directory=False):
    name=safe_file(name);fd=os.open(WORK,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
    try:
        parts=Path(name).parts
        for part in parts[:-1]:
            child=os.open(part,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW,dir_fd=fd);os.close(fd);fd=child
        result=os.open(parts[-1],os.O_RDONLY|os.O_NOFOLLOW|(os.O_DIRECTORY if directory else 0),dir_fd=fd)
    finally:os.close(fd)
    return result

def open_workspace(name):
    fd=workspace_fd(name)
    if not stat.S_ISREG(os.fstat(fd).st_mode):os.close(fd);raise ValueError('Chỉ nhập tệp thường trong workspace.')
    return os.fdopen(fd,'rb')

def inspect_workspace(name):
    name=safe_file(name);cfg={};parameters=0
    try:
        try:directory=workspace_fd(name,True)
        except OSError:directory=None
        if directory is not None:
            try:
                siblings=[]
                for entry in os.listdir(directory):
                    info=os.stat(entry,dir_fd=directory,follow_symlinks=False)
                    if stat.S_ISREG(info.st_mode):siblings.append({'rfilename':entry,'size':info.st_size})
                files,choices,fmt=choose_files(siblings)
                for f in files:f['workspace_path']=name+'/'+f['name']
                try:
                    with open_workspace(name+'/config.json') as f:cfg=json.loads(f.read(2*1024*1024))
                except (OSError,ValueError):cfg={}
                if fmt=='safetensors':
                    for f in files:
                        if f['name'].endswith('.safetensors'):
                            with open_workspace(f['workspace_path']) as stream:parameters+=safetensors_parameters(stream)
            finally:os.close(directory)
        else:
            if not name.lower().endswith(('.gguf','.safetensors','.bin','.onnx','.pt','.pth')):raise ValueError('Chọn tệp trọng số hoặc thư mục model trong workspace.')
            with open_workspace(name) as f:
                size=os.fstat(f.fileno()).st_size
                if name.endswith('.gguf') and f.read(4)!=b'GGUF':raise ValueError('Tệp chưa có header GGUF hợp lệ.')
            files=[{'name':Path(name).name,'workspace_path':name,'size':size}];choices=[];fmt='gguf' if name.endswith('.gguf') else 'storage'
    except OSError:raise ValueError('Không mở được model. Dùng đường dẫn tương đối trong workspace; không dùng symlink.') from None
    identity='console/'+hashlib.sha256(name.encode()).hexdigest()[:16]+'-'+re.sub('[^A-Za-z0-9_.-]','-',Path(name).name)[:55]
    revision=hashlib.sha256(json.dumps([(f['name'],f['size']) for f in files]).encode()).hexdigest()
    return assess({'repo':identity,'origin_repo':name,'source':'console','revision':revision,'parameters':parameters,'license':'Kiểm tra nguồn bạn đã tải','files':files,'format':fmt,'choices':[],'selected_file':'','url':''},cfg)
