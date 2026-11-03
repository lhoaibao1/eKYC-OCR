"""Public Hugging Face inventory, pinned downloads and model/base identity."""
import json
import hashlib
from email.message import Message
import os
import re
import shutil
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path
from common import ROOT, BASE_ID, db, get
from source_http import source_json, open_source, SourceError, validate_url

RECOMMENDED = ['Qwen/Qwen2.5-0.5B-Instruct', 'HuggingFaceTB/SmolLM2-135M-Instruct', 'HuggingFaceTB/SmolLM2-360M-Instruct']
ARCHITECTURES = {'Qwen2ForCausalLM', 'Qwen3ForCausalLM', 'LlamaForCausalLM'}
EXTRA_FILES = {'config.json','generation_config.json','tokenizer.json','tokenizer_config.json','special_tokens_map.json','added_tokens.json','vocab.json','merges.txt','tokenizer.model','chat_template.jinja','model.safetensors.index.json'}


def init_library():
    with db() as c:
        c.executescript('''
CREATE TABLE IF NOT EXISTS local_model(repo TEXT PRIMARY KEY,revision TEXT NOT NULL DEFAULT '',path TEXT NOT NULL DEFAULT '',bytes INTEGER NOT NULL DEFAULT 0,metadata TEXT NOT NULL DEFAULT '{}',created INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS model_download(id TEXT PRIMARY KEY,repo TEXT NOT NULL,status TEXT NOT NULL,plan TEXT NOT NULL,done INTEGER NOT NULL DEFAULT 0,total INTEGER NOT NULL DEFAULT 0,error TEXT NOT NULL DEFAULT '',cancel INTEGER NOT NULL DEFAULT 0,created INTEGER NOT NULL,updated INTEGER NOT NULL);
''')
        if 'base_id' not in [r['name'] for r in c.execute('PRAGMA table_info(job)')]:
            c.execute("ALTER TABLE job ADD COLUMN base_id TEXT NOT NULL DEFAULT 'Qwen/Qwen2.5-0.5B-Instruct'")
        cache=ROOT/'models'/('models--'+BASE_ID.replace('/','--'))
        ref=cache/'refs'/'main'
        revision=ref.read_text().strip() if ref.exists() else ''
        snapshot=cache/'snapshots'/revision if re.fullmatch('[a-f0-9]{40,64}',revision) else None
        present=bool(snapshot and (snapshot/'config.json').is_file())
        # Register the pre-existing Qwen cache once; never recreate a removed model on restart.
        if present and not c.execute('SELECT 1 FROM setting WHERE key=?',('library_migrated',)).fetchone():
            size=sum(p.stat().st_size for p in snapshot.iterdir() if p.is_file())
            c.execute('INSERT OR IGNORE INTO local_model(repo,revision,path,bytes,created) VALUES(?,?,?,?,?)',(BASE_ID,revision,str(snapshot),size,int(time.time())))
            c.execute('UPDATE local_model SET revision=?,path=?,bytes=? WHERE repo=? AND path=?',(revision,str(snapshot),size,BASE_ID,''))
        elif not c.execute('SELECT 1 FROM setting WHERE key=?',('library_migrated',)).fetchone():
            c.execute('INSERT OR IGNORE INTO local_model(repo,created) VALUES(?,?)',(BASE_ID,int(time.time())))
        c.execute('INSERT OR IGNORE INTO setting VALUES(?,?)',('library_migrated','true'))
        c.execute('INSERT OR IGNORE INTO setting VALUES(?,?)',('local_model_id',BASE_ID))


def active_base():
    return get('local_model_id',BASE_ID)


def repo_name(value):
    value = str(value).strip()
    if not re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9_.-]{0,95}/[A-Za-z0-9][A-Za-z0-9_.-]{0,95}',value) or '..' in value:
        raise ValueError('Nhập ID dạng tổ-chức/tên-model trên Hugging Face, không nhập URL.')
    return value


def hf_json(path):
    return source_json('https://huggingface.co/'+path)


def safe_file(name):
    name=str(name)
    parts=Path(name).parts
    if not name or name.startswith('/') or '\\' in name or any(p in ('..','.') for p in parts) or any(ord(ch)<32 for ch in name):
        raise ValueError('Đường dẫn tệp model chưa hợp lệ.')
    return name


def parse_hf_input(value):
    value=str(value).strip().removeprefix('hf://');filename='';revision=''
    if value.startswith('https://'):
        p=validate_url(value)
        if p.hostname not in ('huggingface.co','hf.co'):raise ValueError('Link này thuộc nguồn khác. Chọn nguồn URL trực tiếp.')
        parts=p.path.strip('/').split('/')
        if not parts or not parts[0]:raise ValueError('Link Hugging Face thiếu tên kho.')
        value='/'.join(parts[:2])
        if len(parts)>3 and parts[2] in ('resolve','blob','tree'):revision=urllib.parse.unquote(parts[3])
        if len(parts)>4 and parts[2] in ('resolve','blob'):filename=urllib.parse.unquote('/'.join(parts[4:]))
    if '/' not in value and re.fullmatch('[A-Za-z0-9][A-Za-z0-9_.-]{0,95}',value):
        resolved=hf_json('api/models/'+value);value=resolved.get('id') or resolved.get('modelId') or value
    return repo_name(value),filename,revision


def choose_files(siblings,filename=''):
    choices=[]
    for f in siblings:
        name=safe_file(f.get('rfilename',''))
        if name.lower().endswith(('.safetensors','.gguf','.bin','.pt','.pth','.onnx')):
            choices.append({'name':name,'size':int(f.get('size') or (f.get('lfs') or {}).get('size') or 0)})
    selected=[];fmt='storage'
    if filename:
        filename=safe_file(filename)
        if filename not in [x['name'] for x in choices]:raise ValueError('Tệp đã chọn không nằm trong kho model.')
        selected=[x for x in choices if x['name']==filename]
        if filename.endswith('.gguf'):
            # Split GGUF files must be downloaded as a complete shard group.
            match=re.match(r'^(.*)-\d{5}-of-(\d{5})\.gguf$',filename)
            if match:selected=[x for x in choices if re.match(re.escape(match[1])+r'-\d{5}-of-'+match[2]+r'\.gguf$',x['name'])]
            fmt='gguf'
        elif filename.endswith('.safetensors'):fmt='safetensors'
    else:
        selected=[x for x in choices if '/' not in x['name'] and x['name'].endswith('.safetensors')]
        if selected:fmt='safetensors'
        else:
            gguf=[x for x in choices if x['name'].endswith('.gguf')]
            if gguf:
                preferred=[x for x in gguf if 'Q4_K_M' in x['name'].upper()] or gguf
                chosen=min(preferred,key=lambda f:f['size'] or 2**63)
                return choose_files(siblings,chosen['name'])
            if choices:selected=[min(choices,key=lambda f:f['size'] or 2**63)]
    if fmt=='safetensors':
        # A specific shard also needs every shard named by its index; keep the folder's weights together.
        parent=str(Path(selected[0]['name']).parent) if selected else '.'
        selected=[x for x in choices if str(Path(x['name']).parent)==parent and x['name'].endswith('.safetensors')]
        selected_names={x['name'] for x in selected}
        for f in siblings:
            name=f['rfilename']
            if Path(name).name in EXTRA_FILES or name.endswith('.safetensors.index.json'):
                if name not in selected_names:selected.append({'name':safe_file(name),'size':int(f.get('size') or 0)})
    return selected,choices,fmt


def assess(plan,cfg):
    limits=hardware();reasons=[];storage=[]
    files=plan['files'];total=sum(f['size'] for f in files)
    fmt=plan['format'];arch=cfg.get('architectures') or []
    if not files:storage.append('Kho chưa có tệp trọng số có thể tải. Thử chọn tệp cụ thể hoặc dùng URL trực tiếp.')
    if any(f['size']<0 for f in files):storage.append('Dung lượng tệp chưa hợp lệ.')
    if total*1.1+limits['reserve_bytes']>limits['disk_free']:storage.append('Không đủ đĩa sau khi giữ 2 GB cho hệ thống.')
    if fmt=='gguf':
        if total<=0 or total>int(limits['ram']*.38):reasons.append('GGUF này vượt dự toán RAM của worker hiện tại; vẫn có thể lưu tệp nếu đủ đĩa.')
        if not Path('/opt/ember-studio/llama/llama-server').is_file():reasons.append('Engine llama.cpp chưa sẵn sàng.')
        arch=['GGUF / llama.cpp']
    elif fmt=='safetensors':
        if any('/' in f['name'] for f in files if f['name'].endswith('.safetensors')):reasons.append('Trọng số nằm trong thư mục con; hiện nhập để lưu tệp.')
        if len(arch)!=1 or arch[0] not in ARCHITECTURES:reasons.append('Kiến trúc này chưa có runner/train trong Studio; vẫn tải để lưu được.')
        if cfg.get('auto_map') or cfg.get('quantization_config'):reasons.append('Model cần mã riêng hoặc runner lượng tử khác; hiện chỉ lưu tệp.')
        if not plan['parameters'] or plan['parameters']>limits['max_parameters']:reasons.append('Vượt sức nạp/train của RAM hiện tại, khoảng '+str(round(limits['max_parameters']/1e6))+' triệu tham số.')
        if total>limits['max_parameters']*4+100*1024**2:reasons.append('Trọng số vượt dự toán RAM của worker.')
        if not cfg or not any(Path(f['name']).name=='tokenizer_config.json' for f in files):reasons.append('Thiếu config/tokenizer để chạy cục bộ; có thể lưu tệp.')
    else:reasons.append('Định dạng này được lưu tệp; chưa có runner tương ứng trong Studio.')
    plan.update(bytes=total,architecture=arch[0] if arch else '',compatible=not storage and not reasons,runnable=not storage and not reasons,downloadable=not storage,storage_reasons=storage,reasons=storage+reasons,trainable=fmt=='safetensors' and not reasons and not storage)
    return plan


def hardware():
    ram=os.sysconf('SC_PHYS_PAGES')*os.sysconf('SC_PAGE_SIZE')
    free=shutil.disk_usage(ROOT).free
    # FP32 construction, quantization and LoRA need temporary headroom beyond stored BF16 weights.
    max_parameters=min(2_000_000_000,int(ram*.32))
    return {'ram':ram,'disk_free':free,'max_parameters':max_parameters,'reserve_bytes':2*1024**3,'architectures':sorted(ARCHITECTURES)}


def inspect_repo(repo,filename=''):
    repo,from_link,ref=parse_hf_input(repo);filename=filename or from_link
    info=hf_json('api/models/'+urllib.parse.quote(repo,safe='/')+('/revision/'+urllib.parse.quote(ref,safe='') if ref else '')+'?blobs=true')
    sha=info.get('sha','')
    if not re.fullmatch('[a-f0-9]{40,64}',sha):raise ValueError('Không lấy được revision cố định của model.')
    try:cfg=hf_json(urllib.parse.quote(repo,safe='/')+'/resolve/'+sha+'/config.json')
    except SourceError as e:
        if e.status!=404:raise
        cfg={}
    files,choices,fmt=choose_files(info.get('siblings') or [],filename)
    # Different GGUF variants from one repo get independent inventory identities.
    identity=repo if fmt=='safetensors' else repo.split('/')[0]+'/'+repo.split('/')[1][:65]+'--'+hashlib.sha256('|'.join(f['name'] for f in files).encode()).hexdigest()[:12]
    plan={'repo':identity,'origin_repo':repo,'source':'huggingface','revision':sha,'parameters':int((info.get('safetensors') or {}).get('total') or 0),'license':(info.get('cardData') or {}).get('license','Chưa khai báo'),'files':files,'format':fmt,'choices':choices,'selected_file':filename or next((f['name'] for f in files if f['name'].endswith(('.gguf','.safetensors','.bin'))),''),'url':'https://huggingface.co/'+repo}
    return assess(plan,cfg)


def inspect_modelscope(repo,filename=''):
    repo=repo_name(str(repo).strip().removeprefix('ms://'))
    url='https://modelscope.cn/api/v1/models/'+repo+'/repo/files?Revision=master&Recursive=true'
    listing=source_json(url)
    if listing.get('Code')!=200:raise ValueError('ModelScope chưa trả được danh sách tệp. Kiểm tra ID kho.')
    entries=[f for f in (listing.get('Data') or {}).get('Files',[]) if f.get('Type')=='blob']
    siblings=[{'rfilename':f['Path'],'size':f.get('Size',0)} for f in entries]
    files,choices,fmt=choose_files(siblings,filename);byname={f['Path']:f for f in entries}
    for f in files:
        meta=byname[f['name']];revision=meta.get('Revision','master')
        f['url']='https://modelscope.cn/api/v1/models/'+repo+'/repo?'+urllib.parse.urlencode({'Revision':revision,'FilePath':f['name']})
        f['sha256']=meta.get('Sha256','')
    cfg={}
    config_file=byname.get('config.json')
    if config_file:
        cfg=source_json('https://modelscope.cn/api/v1/models/'+repo+'/repo?'+urllib.parse.urlencode({'Revision':config_file.get('Revision','master'),'FilePath':'config.json'}))
    identity='ms--'+repo
    if fmt!='safetensors':identity=identity.split('/')[0]+'/'+identity.split('/')[1][:65]+'--'+hashlib.sha256('|'.join(f['name'] for f in files).encode()).hexdigest()[:12]
    revision=hashlib.sha256(json.dumps([(f['name'],f.get('sha256')) for f in files],sort_keys=True).encode()).hexdigest()
    parameters=0
    if fmt=='safetensors' and len([f for f in files if f['name'].endswith('.safetensors')])<=4:
        from weight_metadata import safetensors_parameters
        try:
            for f in files:
                if f['name'].endswith('.safetensors'):
                    with open_source(f['url'],headers={'Range':'bytes=0-2097159'},timeout=12) as response:parameters+=safetensors_parameters(response)
        except (ValueError,OSError):parameters=0
    return assess({'repo':identity,'origin_repo':repo,'source':'modelscope','revision':revision,'parameters':parameters,'license':'Xem model card','files':files,'format':fmt,'choices':choices,'selected_file':filename or next((f['name'] for f in files if f['name'].endswith(('.gguf','.safetensors'))),''),'url':'https://modelscope.cn/models/'+repo},cfg)


def inspect_url(url,sha256='',filename=''):
    p=validate_url(url)
    name=filename.strip() or urllib.parse.unquote(p.path.rsplit('/',1)[-1])
    disposition=''
    sha256=str(sha256).strip().lower()
    if sha256 and not re.fullmatch('[a-f0-9]{64}',sha256):raise ValueError('SHA-256 cần đúng 64 ký tự hex.')
    try:
        with open_source(url,method='HEAD') as r:
            size=int(r.headers.get('Content-Length') or 0);kind=r.headers.get('Content-Type','');disposition=r.headers.get('Content-Disposition','')
    except SourceError as e:
        if e.status not in (403,405,501):raise
        with open_source(url,headers={'Range':'bytes=0-0'}) as r:
            size=int((r.headers.get('Content-Range','').split('/')[-1] if '/' in r.headers.get('Content-Range','') else r.headers.get('Content-Length')) or 0);kind=r.headers.get('Content-Type','');disposition=r.headers.get('Content-Disposition','')
    if 'text/html' in kind:raise ValueError('Đây là trang web, chưa phải link tải tệp trực tiếp.')
    if not filename and disposition:
        message=Message();message['Content-Disposition']=disposition
        if message.get_filename():name=message.get_filename()
    name=safe_file(name)
    if not name.lower().endswith(('.gguf','.safetensors','.bin','.pt','.pth','.onnx','.json','.model','.ckpt','.zip','.gz','.xz','.7z','.tar')):raise ValueError('Nguồn chưa báo tên tệp model. Điền tên tệp lưu (.gguf, .safetensors, .bin…) hoặc dùng link tệp trực tiếp.')
    slug=re.sub('[^A-Za-z0-9_.-]','-',name)[:55]
    identity='url--'+p.hostname.replace('.','-')[:55]+'/'+hashlib.sha256(url.encode()).hexdigest()[:16]+'-'+slug
    plan={'repo':identity,'origin_repo':p.hostname+'/'+name,'source':'url','revision':sha256 or 'direct','parameters':0,'license':'Kiểm tra tại nguồn cung cấp','files':[{'name':name,'size':size,'url':url,'sha256':sha256}],'format':'gguf' if name.endswith('.gguf') else 'storage','choices':[],'selected_file':name,'url':urllib.parse.urlunsplit((p.scheme,p.netloc,p.path,'',''))}
    return assess(plan,{})


def inspect_request(data):
    source=data.get('source','huggingface')
    if source=='huggingface':return inspect_repo(data.get('repo',''),str(data.get('filename','')))
    if source=='modelscope':return inspect_modelscope(data.get('repo',''),str(data.get('filename','')))
    if source=='url':return inspect_url(str(data.get('url','')),data.get('sha256',''),str(data.get('filename','')))
    if source=='console':
        from console_files import inspect_workspace
        return inspect_workspace(str(data.get('workspace_path','')))
    raise ValueError('Chọn nguồn Hugging Face, ModelScope hoặc URL trực tiếp.')


def discover(query):
    query=str(query).strip()[:100]
    if not query:return [{'id':x} for x in RECOMMENDED]
    values=hf_json('api/models?'+urllib.parse.urlencode({'search':query,'filter':'text-generation','sort':'downloads','direction':-1,'limit':12}))
    return [{'id':v['id'],'downloads':v.get('downloads',0)} for v in values if isinstance(v,dict) and v.get('id')]


def model_source(repo):
    with db() as c:row=c.execute('SELECT * FROM local_model WHERE repo=?',(repo,)).fetchone()
    if not row:raise ValueError('Model chưa được tải hoàn tất trên VPS.')
    metadata=json.loads(row['metadata'])
    if metadata.get('runnable') is False:raise ValueError('Model đang lưu trữ, chưa chạy được trên worker hiện tại. '+ ' '.join(metadata.get('reasons',[])))
    return row['path'] or repo


def inventory():
    with db() as c:
        rows=[dict(r) for r in c.execute('SELECT * FROM local_model ORDER BY created')]
        downloads=[dict(r) for r in c.execute('SELECT id,repo,status,done,total,error,created,updated FROM model_download ORDER BY created DESC LIMIT 30')]
    for r in rows:
        r['metadata']=json.loads(r.pop('metadata'));r.pop('path')
        r['alternatives']=[]
        if r['repo']=='TinyLlama/TinyLlama-1.1B-Chat-v1.0' and r['metadata'].get('runnable') is False:
            r['alternatives']=[{'repo':'TheBloke/TinyLlama-1.1B-Chat-v1.0-GGUF','filename':'tinyllama-1.1b-chat-v1.0.Q4_K_M.gguf'}]
    return {'installed':rows,'downloads':downloads,'active':active_base(),'hardware':hardware(),'recommended':RECOMMENDED}


def delete_model(repo):
    repo=repo_name(repo)
    with db() as c:
        c.execute('BEGIN IMMEDIATE')
        if repo==active_base():raise ValueError('Hãy chuyển sang model khác trước khi gỡ model đang dùng.')
        if c.execute("SELECT 1 FROM model_download WHERE repo=? AND status IN ('queued','running')",(repo,)).fetchone():raise ValueError('Dừng lượt tải trước khi gỡ model.')
        if c.execute("SELECT 1 FROM job WHERE base_id=? AND status IN ('queued','running','completed')",(repo,)).fetchone():raise ValueError('Model có job hoặc adapter cần giữ. Chưa gỡ để bảo toàn khả năng dùng adapter.')
        row=c.execute('SELECT * FROM local_model WHERE repo=?',(repo,)).fetchone()
        if row:metadata=json.loads(row['metadata'])
        else:
            previous=c.execute('SELECT plan FROM model_download WHERE repo=? ORDER BY created DESC LIMIT 1',(repo,)).fetchone()
            metadata=json.loads(previous['plan']) if previous else {}
        origin=metadata.get('origin_repo',repo)
        shared=any(json.loads(r['metadata']).get('origin_repo',r['repo'])==origin for r in c.execute('SELECT repo,metadata FROM local_model WHERE repo<>?',(repo,)))
        shared=shared or any(json.loads(r['plan']).get('origin_repo',r['repo'])==origin for r in c.execute("SELECT repo,plan FROM model_download WHERE repo<>? AND status IN ('queued','running')",(repo,)))
        folder=ROOT/'models'/('models--'+repo_name(origin if metadata.get('source','huggingface')=='huggingface' else repo).replace('/','--'))
        extra=ROOT/'sources'/hashlib.sha256(repo.encode()).hexdigest()
        if extra.is_symlink():raise ValueError('Đường dẫn cache chưa hợp lệ.')
        if extra.exists():shutil.rmtree(extra)
        if folder.is_symlink():raise ValueError('Đường dẫn cache không hợp lệ.')
        if not shared and folder.exists():shutil.rmtree(folder)
        c.execute('DELETE FROM local_model WHERE repo=?',(repo,))
        c.execute('DELETE FROM model_download WHERE repo=?',(repo,))
