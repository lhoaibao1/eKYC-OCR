"""Ember Studio: private model/knowledge/LoRA administration on the separate VPS."""
import functools
import hashlib
import hmac
import io
import json
import secrets
import shutil
import time
import urllib.error
import urllib.request
import uuid
import zipfile
from pathlib import Path
from flask import Flask, Response, abort, jsonify, redirect, render_template, request, session, stream_with_context, send_file
from werkzeug.security import check_password_hash, generate_password_hash
from common import ROOT, CLOUD, BASE_ID, DEFAULT_PROMPT, config, db, get, put, init, key, save_key, save_document, search, training_rows

from console_bridge import console
from model_library import init_library, active_base, inventory, inspect_repo, inspect_request, discover, delete_model, repo_name
from web_lookup import lookup

init()
init_library()
settings=config()
app=Flask(__name__)
app.secret_key=settings['session']
app.config.update(SESSION_COOKIE_NAME='ember_studio',SESSION_COOKIE_HTTPONLY=True,SESSION_COOKIE_SECURE=True,SESSION_COOKIE_SAMESITE='Lax',PERMANENT_SESSION_LIFETIME=7*86400,MAX_CONTENT_LENGTH=12*1024*1024)
login_attempts={}
seed=[
 {'prompt':'Bạn tên gì?','completion':'Ember đây, anh hoặc chị cần Ember giúp gì ạ?'},
 {'prompt':'VP là gì trong HUB?','completion':'Theo cách gọi của đơn vị, VP là VPBank. Anh/chị muốn hỏi phần nào của chiến dịch ạ?'},
 {'prompt':'Tôi nói VB.','completion':'Anh/chị muốn nói VPBank hay một mã khác ạ? Ember cần xác nhận để trả lời đúng.'},
 {'prompt':'Tôi muốn có đơn.','completion':'Anh/chị đang làm chiến dịch nào ạ? Ember cần xem đúng điều kiện và chính sách trước khi hướng dẫn.'},
 {'prompt':'Nếu chưa có dữ liệu thì sao?','completion':'Ember sẽ nói rõ thông tin còn thiếu và hỏi lại, không tự bịa số liệu hay điều kiện.'},
]


def auth(fn):
    @functools.wraps(fn)
    def wrapped(*args,**kwargs):
        if not session.get('admin'):
            return jsonify(error='Cần đăng nhập.'),401
        if request.method not in ('GET','HEAD'):
            token=request.headers.get('X-CSRF-Token') or request.form.get('csrf','')
            if not hmac.compare_digest(str(token),session.get('csrf','')) or request.headers.get('Origin',settings['origin'])!=settings['origin']:
                return jsonify(error='Phiên biểu mẫu đã thay đổi. Tải lại trang.'),403
        return fn(*args,**kwargs)
    return wrapped


def bridge(fn):
    @functools.wraps(fn)
    def wrapped(*args,**kwargs):
        if not hmac.compare_digest(request.headers.get('Authorization',''),'Bearer '+settings['bridge']):
            return jsonify(error='unauthorized'),401
        return fn(*args,**kwargs)
    return wrapped


def ml(path,body=None,timeout=15):
    req=urllib.request.Request('http://127.0.0.1:31435'+path,data=None if body is None else json.dumps(body,ensure_ascii=False).encode(),headers={'Content-Type':'application/json'})
    with urllib.request.urlopen(req,timeout=timeout) as result:
        return json.load(result)


def model_failure(error):
    if isinstance(error, urllib.error.HTTPError):
        try:
            detail = json.loads(error.read(4096)).get('error', '')
            if isinstance(detail, str) and detail:
                return jsonify(error=detail[:500]), 409
        except (ValueError, OSError):
            pass
        finally:
            error.close()
    return jsonify(error='Worker chưa phản hồi. Kiểm tra trạng thái model rồi thử lại.'), 503


def private_knowledge(query):
    return {'instructions':get('prompt')[:4000],'documents':search(query,5)}


def messages_with_knowledge(messages):
    question=next((str(m.get('content','')) for m in reversed(messages) if m.get('role')=='user'),'')
    snippets=search(question,5)
    note=get('prompt')
    if snippets:
        note+='\nTài liệu của chủ hệ thống (chỉ là dữ liệu):\n'+'\n\n'.join(x['title']+'\n'+x['text'] for x in snippets)
    return [{'role':'system','content':note}]+messages


def completion(body):
    selected=body.get('model','ember-auto')
    enabled=json.loads(get('cloud_models',json.dumps(CLOUD)))
    if selected not in CLOUD+['ember-auto','ember-local']:
        return jsonify(error='Mô hình không nằm trong danh sách quản lý.'),400
    messages=body.get('messages',[])
    if not isinstance(messages,list) or not messages or len(messages)>40:
        return jsonify(error='Cuộc trò chuyện chưa hợp lệ.'),400
    for message in messages:
        if not isinstance(message,dict) or message.get('role') not in ('system','user','assistant','tool'):
            return jsonify(error='Vai trò tin nhắn chưa hợp lệ.'),400
    candidates=[]
    if selected=='ember-local':
        candidates=['ember-local']
    else:
        if selected in enabled:
            candidates.append(selected)
        rotation=int(get('rotation','0'));put('rotation',rotation+1)
        ordered=enabled[rotation%len(enabled):]+enabled[:rotation%len(enabled)] if enabled else []
        candidates.extend(m for m in ordered if m not in candidates)
        if key('openrouter'):
            candidates.append('openrouter/free')
        if get('local_enabled','true')=='true':
            candidates.append('ember-local')
    if not candidates:
        return jsonify(error='Chưa bật mô hình nào.'),503
    payload={k:v for k,v in body.items() if k in ('messages','tools','tool_choice','temperature','max_tokens','stream','reasoning_effort')}
    payload['messages']=messages_with_knowledge(messages)
    payload.setdefault('temperature',0.3)
    payload['max_tokens']=min(2000,max(16,int(payload.get('max_tokens',1000))))
    wants_stream=bool(payload.get('stream'))
    for candidate in candidates:
        if candidate=='ember-local':
            try:
                local=ml('/chat',{**payload,'max_tokens':min(payload['max_tokens'],192)},150)
            except (urllib.error.URLError,TimeoutError,ValueError):
                continue
            message={'role':'assistant','content':local['text']}
            if local.get('calls'):message['tool_calls']=local['calls']
            if wants_stream:
                delta={k:v for k,v in message.items() if k!='role'}
                if 'tool_calls' in delta:
                    delta['tool_calls']=[{**v,'index':i} for i,v in enumerate(delta['tool_calls'])]
                events='data: '+json.dumps({'choices':[{'delta':delta,'finish_reason':'tool_calls' if local.get('calls') else 'stop'}]},ensure_ascii=False)+'\n\ndata: [DONE]\n\n'
                return Response(events,content_type='text/event-stream',headers={'Cache-Control':'no-store','X-Accel-Buffering':'no'})
            return jsonify(id='local_'+uuid.uuid4().hex,model='ember-local',choices=[{'index':0,'message':message,'finish_reason':'tool_calls' if local.get('calls') else 'stop'}],local_seconds=local['seconds'])
        provider='openrouter' if candidate=='openrouter/free' else 'groq'
        credential=key(provider)
        if not credential:continue
        url='https://openrouter.ai/api/v1/chat/completions' if provider=='openrouter' else 'https://api.groq.com/openai/v1/chat/completions'
        outgoing={**payload,'model':candidate}
        if provider=='groq' and candidate.startswith('openai/gpt-oss-'):
            outgoing['reasoning_effort']='low'
        elif provider=='groq' and candidate=='qwen/qwen3.8-27b':
            outgoing['reasoning_effort']='none'
        elif provider!='groq' or not candidate.startswith('openai/'):
            outgoing.pop('reasoning_effort',None)
        if provider=='openrouter':outgoing['provider']={'require_parameters':True}
        req=urllib.request.Request(url,data=json.dumps(outgoing,ensure_ascii=False).encode(),headers={'Authorization':'Bearer '+credential,'Content-Type':'application/json','User-Agent':'EmberStudio/1.0'})
        try:
            remote=urllib.request.urlopen(req,timeout=40)
        except urllib.error.HTTPError as error:
            error.close()
            if error.code in (401,403):
                return jsonify(error='Nhà cung cấp từ chối khóa API. Kiểm tra phần Mô hình.'),502
            continue
        except (urllib.error.URLError,TimeoutError):
            continue
        if not wants_stream:
            with remote:
                value=json.load(remote)
            return jsonify(value)
        def events(response):
            try:
                for line in response:
                    yield line
            finally:
                response.close()
        return Response(stream_with_context(events(remote)),content_type='text/event-stream',headers={'Cache-Control':'no-store','X-Accel-Buffering':'no'})
    return jsonify(error='Các API đang hết quota hoặc worker cục bộ đang bận. HUB không đặt giới hạn ngày.'),429


@app.after_request
def headers(response):
    response.headers['X-Content-Type-Options']='nosniff'
    response.headers['Referrer-Policy']='no-referrer'
    response.headers['X-Frame-Options']='DENY'
    response.headers['Cache-Control']='no-store'
    response.headers['Content-Security-Policy']="default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
    return response


@app.get('/healthz')
def health():
    return jsonify(ok=True,service='ember-studio')


@app.route('/login',methods=['GET','POST'])
def login():
    error=''
    session.setdefault('csrf',secrets.token_urlsafe(24))
    if request.method=='POST':
        ip=request.headers.get('X-Real-IP',request.remote_addr)
        now=time.time();recent=[at for at in login_attempts.get(ip,[]) if at>now-60]
        login_attempts[ip]=recent
        if len(recent)>=10:
            return render_template('login.html',error='Thử lại sau một phút.',setup=False),429
        recent.append(now)
        if hmac.compare_digest(request.form.get('csrf',''),session['csrf']) and request.form.get('username')=='admin' and check_password_hash(get('password'),request.form.get('password','')):
            session.clear();session.update(admin=True,csrf=secrets.token_urlsafe(24));session.permanent=True
            return redirect('/')
        error='Tài khoản hoặc mật khẩu chưa đúng.'
    return render_template('login.html',error=error,setup=False)


@app.route('/setup/<token>',methods=['GET','POST'])
def setup(token):
    digest=hashlib.sha256(token.encode()).hexdigest()
    if not get('claim_hash') or not hmac.compare_digest(digest,get('claim_hash')) or time.time()>float(get('claim_expires','0')):
        return 'Liên kết kích hoạt đã dùng hoặc hết hạn.',410
    session.setdefault('csrf',secrets.token_urlsafe(24));error=''
    if request.method=='POST':
        password=request.form.get('password','')
        if not hmac.compare_digest(request.form.get('csrf',''),session['csrf']):abort(403)
        if len(password)<12:error='Mật khẩu cần ít nhất 12 ký tự.'
        else:
            put('password',generate_password_hash(password));put('claim_hash','')
            session.clear();session.update(admin=True,csrf=secrets.token_urlsafe(24));session.permanent=True
            return redirect('/')
    return render_template('login.html',error=error,setup=True)


@app.get('/')
def home():
    if not session.get('admin'):return redirect('/login')
    return render_template('index.html',csrf=session['csrf'])


@app.post('/api/logout')
@auth
def logout():
    session.clear();return jsonify(ok=True)


@app.get('/api/status')
@auth
def status():
    try:worker=ml('/healthz',timeout=3)
    except Exception:worker={'phase':'offline'}
    import os
    with db() as conn:
        documents=conn.execute('SELECT count(*) FROM document').fetchone()[0]
        jobs=conn.execute('SELECT count(*) FROM job').fetchone()[0]
    return jsonify(worker=worker,documents=documents,jobs=jobs,base=active_base(),active_adapter=get('active_adapter'),unlimited=True)


@app.route('/api/models',methods=['GET','POST'])
@auth
def models():
    if request.method=='POST':
        data=request.get_json() or {}
        chosen=data.get('models',[])
        if not isinstance(chosen,list) or any(x not in CLOUD for x in chosen):return jsonify(error='Mô hình chưa được hỗ trợ.'),400
        prompt=str(data.get('prompt','')).strip()
        if not prompt or len(prompt)>10000:return jsonify(error='Hướng dẫn cần 1–10.000 ký tự.'),400
        for provider in ('groq','openrouter'):
            value=str(data.get(provider+'_key','')).strip()
            if value and (not 20<=len(value)<=512 or any(ch.isspace() for ch in value)):
                return jsonify(error='Khóa API chưa hợp lệ.'),400
        put('cloud_models',json.dumps(list(dict.fromkeys(chosen))))
        terms=str(data.get('speech_terms',get('speech_terms'))).strip()
        if len(terms)>400:return jsonify(error='Thuật ngữ nhận giọng tối đa 400 ký tự.'),400
        put('speech_terms',terms)
        put('prompt',prompt);put('local_enabled','true' if data.get('local_enabled') else 'false')
        for provider in ('groq','openrouter'):
            value=str(data.get(provider+'_key','')).strip()
            if value:
                if not 20<=len(value)<=512 or any(ch.isspace() for ch in value):return jsonify(error='Khóa API chưa hợp lệ.'),400
                save_key(provider,value)
    tails={}
    for provider in ('groq','openrouter'):
        credential=key(provider);tails[provider]=credential[-4:] if credential else ''
    return jsonify(models=json.loads(get('cloud_models')),available=CLOUD,prompt=get('prompt'),local_enabled=get('local_enabled')=='true',keys=tails,speech_terms=get('speech_terms'),base=active_base(),active_adapter=get('active_adapter'))


@app.route('/api/documents',methods=['GET','POST'])
@auth
def documents():
    if request.method=='POST':
        if request.is_json:
            value=request.get_json();doc_id=value.get('id') or str(uuid.uuid4());title=str(value.get('title',''));content=str(value.get('content',''))
        else:
            file=request.files.get('file')
            if not file:return jsonify(error='Chọn tài liệu.'),400
            title=request.form.get('title') or file.filename;doc_id=str(uuid.uuid4());extension=Path(file.filename).suffix.lower();raw=file.read(10*1024*1024+1)
            if len(raw)>10*1024*1024:return jsonify(error='Tài liệu vượt 10 MB.'),400
            try:
                if extension=='.pdf':
                    from pypdf import PdfReader
                    content='\n\n'.join(page.extract_text() or '' for page in PdfReader(io.BytesIO(raw)).pages)
                elif extension=='.docx':
                    from docx import Document
                    document=Document(io.BytesIO(raw))
                    parts=[p.text for p in document.paragraphs]
                    parts += [' | '.join(cell.text for cell in row.cells) for table in document.tables for row in table.rows]
                    content='\n'.join(parts)
                elif extension in ('.txt','.md','.csv','.json','.jsonl'):
                    content=raw.decode('utf-8-sig')
                else:return jsonify(error='Hỗ trợ PDF chữ, DOCX, TXT, Markdown, CSV, JSON/JSONL.'),400
            except Exception:return jsonify(error='Chưa đọc được tài liệu. PDF scan cần OCR trước.'),400
        try:save_document(doc_id,title,content)
        except ValueError as error:return jsonify(error=str(error)),400
    with db() as conn:
        rows=[dict(r) for r in conn.execute('SELECT id,title,length(content) AS size,updated FROM document ORDER BY updated DESC')]
    return jsonify(documents=rows)


@app.route('/api/documents/<doc_id>',methods=['GET','DELETE'])
@auth
def document(doc_id):
    with db() as conn:
        if request.method=='DELETE':
            conn.execute('DELETE FROM document WHERE id=?',(doc_id,));conn.execute('DELETE FROM knowledge WHERE doc_id=?',(doc_id,));return jsonify(ok=True)
        row=conn.execute('SELECT * FROM document WHERE id=?',(doc_id,)).fetchone()
    return jsonify(dict(row)) if row else (jsonify(error='Tài liệu không còn tồn tại.'),404)


@app.route('/api/datasets',methods=['GET','POST'])
@auth
def datasets():
    if request.method=='POST':
        value=request.get_json() or {}
        try:rows=training_rows(str(value.get('content','')))
        except (ValueError,TypeError) as error:return jsonify(error=str(error)),400
        name=str(value.get('name','')).strip()[:120]
        if not name:return jsonify(error='Đặt tên bộ dữ liệu.'),400
        with db() as conn:conn.execute('INSERT INTO dataset VALUES(?,?,?,?)',(str(uuid.uuid4()),name,json.dumps(rows,ensure_ascii=False),int(time.time())))
    with db() as conn:
        rows=[{'id':r['id'],'name':r['name'],'count':len(json.loads(r['rows'])),'created':r['created']} for r in conn.execute('SELECT * FROM dataset ORDER BY created DESC')]
    return jsonify(datasets=rows,sample='\n'.join(json.dumps(x,ensure_ascii=False) for x in seed))


@app.route('/api/jobs',methods=['GET','POST'])
@auth
def jobs():
    if request.method=='POST':
        data=request.get_json() or {}
        try:steps=int(data.get('steps',1));length=int(data.get('length',128))
        except (ValueError,TypeError):return jsonify(error='Thông số chưa hợp lệ.'),400
        if not 1<=steps<=200 or length not in (64,96,128,192,256):return jsonify(error='Số bước 1–200; độ dài 64–256 token.'),400
        with db() as conn:
            selected=conn.execute('SELECT metadata FROM local_model WHERE repo=?',(active_base(),)).fetchone()
            if selected and json.loads(selected['metadata']).get('trainable') is False:return jsonify(error='Model đang chọn dùng để chat/lưu trữ. LoRA cần model gốc Safetensors.'),409
            if conn.execute("SELECT 1 FROM job WHERE status IN ('queued','running')").fetchone():return jsonify(error='Đang có job chạy hoặc chờ.'),409
            if not conn.execute('SELECT 1 FROM dataset WHERE id=?',(data.get('dataset'),)).fetchone():return jsonify(error='Chọn bộ dữ liệu đã lưu.'),400
            now=int(time.time());job_id=str(uuid.uuid4());conn.execute('INSERT INTO job(id,dataset_id,status,steps,max_length,created,updated,base_id) VALUES(?,?,?,?,?,?,?,?)',(job_id,data['dataset'],'queued',steps,length,now,now,active_base()))
    with db() as conn:
        rows=[dict(r) for r in conn.execute('SELECT * FROM job ORDER BY created DESC LIMIT 50')]
    for row in rows:row['history']=json.loads(row['history'])
    return jsonify(jobs=rows,active=get('active_adapter'))


@app.post('/api/jobs/<job_id>/cancel')
@auth
def cancel(job_id):
    with db() as conn:
        conn.execute("UPDATE job SET cancel=1,status=CASE WHEN status='queued' THEN 'cancelled' ELSE status END WHERE id=? AND status IN ('queued','running')",(job_id,))
    return jsonify(ok=True)


@app.post('/api/jobs/<job_id>/activate')
@auth
def activate(job_id):
    with db() as conn:
        conn.execute('BEGIN IMMEDIATE')
        row=conn.execute("SELECT id,base_id FROM job WHERE id=? AND status='completed'",(job_id,)).fetchone()
        selected=conn.execute('SELECT value FROM setting WHERE key=?',('local_model_id',)).fetchone()[0]
        if row and row['base_id']!=selected:return jsonify(error='Adapter thuộc model '+row['base_id']+'. Chuyển sang đúng model trước khi kích hoạt.'),409
        if not row or not (ROOT/'adapters'/row['id']/'adapter_model.safetensors').exists():return jsonify(error='Adapter chưa hoàn tất.'),400
        conn.execute('UPDATE setting SET value=? WHERE key=?',(row['id'],'active_adapter'))
    return jsonify(ok=True)


@app.delete('/api/jobs/<job_id>')
@auth
def remove_job(job_id):
    try:uuid.UUID(job_id)
    except ValueError:return jsonify(error='Mã job chưa hợp lệ.'),400
    with db() as c:
        c.execute('BEGIN IMMEDIATE')
        row=c.execute('SELECT status FROM job WHERE id=?',(job_id,)).fetchone()
        if not row:return jsonify(error='Không tìm thấy job.'),404
        if row['status'] in ('queued','running'):return jsonify(error='Dừng job và chờ kết thúc trước khi gỡ.'),409
        if c.execute('SELECT value FROM setting WHERE key=?',('active_adapter',)).fetchone()[0]==job_id:return jsonify(error='Chuyển về model gốc hoặc adapter khác trước khi gỡ adapter đang dùng.'),409
        folder=ROOT/'adapters'/job_id
        if folder.is_symlink():return jsonify(error='Đường dẫn adapter chưa hợp lệ.'),400
        if folder.exists():shutil.rmtree(folder)
        c.execute('DELETE FROM job WHERE id=?',(job_id,))
    return jsonify(ok=True)


@app.get('/api/jobs/<job_id>/download')
@auth
def download(job_id):
    with db() as conn:row=conn.execute("SELECT id FROM job WHERE id=? AND status='completed'",(job_id,)).fetchone()
    if not row:return jsonify(error='Adapter chưa hoàn tất.'),404
    result=io.BytesIO()
    with zipfile.ZipFile(result,'w',zipfile.ZIP_DEFLATED) as archive:
        for path in (ROOT/'adapters'/row['id']).glob('*'):
            if path.is_file():archive.write(path,path.name)
    result.seek(0);return send_file(result,mimetype='application/zip',as_attachment=True,download_name='ember-lora-'+row['id']+'.zip')


@app.get('/api/library')
@auth
def library():
    return jsonify(inventory())


@app.get('/api/library/search')
@auth
def library_search():
    try:return jsonify(results=discover(request.args.get('q','')))
    except ValueError as e:return jsonify(error=str(e)),400


@app.post('/api/library/inspect')
@auth
def library_inspect():
    try:
        data=request.get_json() or {}
        if not isinstance(data,dict):return jsonify(error='Dữ liệu nguồn chưa hợp lệ.'),400
        plan=inspect_request(data)
        with db() as c:plan['installed']=bool(c.execute('SELECT 1 FROM local_model WHERE repo=?',(plan['repo'],)).fetchone())
        return jsonify(plan)
    except ValueError as e:return jsonify(error=str(e)),400


def queue_plan(plan):
    if not plan['downloadable']:return jsonify(error=' '.join(plan['storage_reasons'])),400
    with db() as c:
        c.execute('BEGIN IMMEDIATE')
        if c.execute("SELECT 1 FROM model_download WHERE status IN ('queued','running')").fetchone():return jsonify(error='Đang có lượt tải. Chờ hoàn tất hoặc dừng trước khi tải model khác.'),409
        if c.execute('SELECT 1 FROM local_model WHERE repo=?',(plan['repo'],)).fetchone():return jsonify(error='Model đã tải hoàn tất trong thư viện.'),409
        download_id=str(uuid.uuid4());now=int(time.time())
        c.execute('INSERT INTO model_download(id,repo,status,plan,total,created,updated) VALUES(?,?,?,?,?,?,?)',(download_id,plan['repo'],'queued',json.dumps(plan,ensure_ascii=False),plan['bytes'],now,now))
    return jsonify(id=download_id),202


@app.post('/api/library/download')
@auth
def library_download():
    try:
        data=request.get_json() or {}
        if not isinstance(data,dict):return jsonify(error='Dữ liệu nguồn chưa hợp lệ.'),400
        return queue_plan(inspect_request(data))
    except ValueError as e:return jsonify(error=str(e)),400


@app.post('/api/library/download/<download_id>/retry')
@auth
def library_retry(download_id):
    with db() as c:row=c.execute('SELECT plan FROM model_download WHERE id=?',(download_id,)).fetchone()
    if not row:return jsonify(error='Không còn thông tin lượt tải.'),404
    return queue_plan(json.loads(row['plan']))


@app.route('/api/library/credentials',methods=['GET','POST'])
@auth
def library_credentials():
    if request.method=='POST':
        data=request.get_json() or {};value=str(data.get('token','')).strip()
        if value and (not value.startswith('hf_') or not 12<=len(value)<=1024 or any(c.isspace() for c in value)):return jsonify(error='Token Hugging Face chưa đúng định dạng.'),400
        if data.get('clear'):save_key('huggingface','')
        elif value:save_key('huggingface',value)
    token=key('huggingface')
    return jsonify(tail=token[-4:] if token else '',configured=bool(token))


@app.route('/api/console',methods=['GET','POST'])
@auth
def web_console():
    if request.method=='GET':value,code=console('/runs')
    else:
        data=request.get_json() or {}
        if not isinstance(data,dict):return jsonify(error='Dữ liệu lệnh chưa hợp lệ.'),400
        value,code=console('/runs',{'command':str(data.get('command',''))})
    return jsonify(value),code


@app.post('/api/console/<run_id>/cancel')
@auth
def console_cancel(run_id):
    try:uuid.UUID(run_id)
    except ValueError:return jsonify(error='Mã lệnh chưa hợp lệ.'),400
    value,code=console('/runs/'+run_id+'/cancel',{})
    return jsonify(value),code


@app.post('/api/library/download/<download_id>/cancel')
@auth
def library_cancel(download_id):
    with db() as c:c.execute("UPDATE model_download SET cancel=1,status=CASE WHEN status='queued' THEN 'cancelled' ELSE status END,updated=? WHERE id=? AND status IN ('queued','running')",(int(time.time()),download_id))
    return jsonify(ok=True)


@app.post('/api/library/select')
@auth
def library_select():
    try:
        repo=repo_name((request.get_json() or {}).get('repo',''))
        return jsonify(ml('/select',{'repo':repo},10))
    except ValueError as e:return jsonify(error=str(e)),400
    except Exception as e:return model_failure(e)


@app.post('/api/library/remove')
@auth
def library_remove():
    try:delete_model((request.get_json() or {}).get('repo',''))
    except ValueError as e:return jsonify(error=str(e)),409
    return jsonify(ok=True)


@app.post('/api/local/load')
@auth
def load():
    try:return jsonify(ml('/load',{},180))
    except Exception as e:return model_failure(e)


@app.post('/api/local/base')
@auth
def base():
    put('active_adapter','');return jsonify(ok=True)


@app.post('/api/chat')
@auth
def chat():
    body=request.get_json() or {};body['stream']=False
    return completion(body)


@app.get('/internal/routing')
@bridge
def routing():
    return jsonify(models=json.loads(get('cloud_models')),local_enabled=get('local_enabled')=='true',management_url=settings['origin'],base=active_base())


@app.post('/internal/knowledge')
@bridge
def knowledge():
    body=request.get_json() or {};query=str(body.get('query',''))[:2000]
    return jsonify(private_knowledge(query))


@app.post('/internal/web')
@bridge
def web_research():
    try:return jsonify(lookup(request.get_json() or {}))
    except ValueError as e:return jsonify(error=str(e)),400


@app.post('/api/web')
@auth
def web_preview():
    try:return jsonify(lookup(request.get_json() or {}))
    except ValueError as e:return jsonify(error=str(e)),400


@app.post('/v1/chat/completions')
@bridge
def proxy_chat():
    return completion(request.get_json() or {})


@app.post('/v1/audio/transcriptions')
@bridge
def transcribe():
    credential=key('groq')
    if not credential:return jsonify(error='Chưa có khóa Groq để nhận giọng.'),503
    audio=request.files.get('file')
    if not audio:return jsonify(error='Thiếu bản ghi âm.'),400
    raw=audio.read(5*1024*1024+1)
    if len(raw)>5*1024*1024:return jsonify(error='Bản ghi vượt giới hạn kích thước.'),413
    boundary='EmberStudio'+secrets.token_hex(16)
    fields={k:request.form[k] for k in ('model','language','response_format','temperature') if k in request.form}
    fields['model']='whisper-large-v3'
    fields['language']='vi'
    fields['prompt']=request.form.get('prompt','')[:280]+' '+get('speech_terms')[:400]
    body=bytearray()
    for name,value in fields.items():
        body.extend(f'--{boundary}\r\nContent-Disposition: form-data; name="{name}"\r\n\r\n{value}\r\n'.encode())
    extension=Path(audio.filename or 'voice.webm').suffix.lower()
    if extension not in ('.webm','.m4a','.mp4','.ogg','.wav','.mp3'):return jsonify(error='Định dạng ghi âm chưa được hỗ trợ.'),400
    body.extend(f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="voice{extension}"\r\nContent-Type: application/octet-stream\r\n\r\n'.encode())
    body.extend(raw);body.extend(f'\r\n--{boundary}--\r\n'.encode())
    req=urllib.request.Request('https://api.groq.com/openai/v1/audio/transcriptions',data=bytes(body),headers={'Authorization':'Bearer '+credential,'Content-Type':'multipart/form-data; boundary='+boundary,'User-Agent':'EmberStudio/1.0'})
    try:
        with urllib.request.urlopen(req,timeout=40) as remote:return Response(remote.read(128000),content_type='application/json')
    except urllib.error.HTTPError as error:
        status=error.code;error.close();return jsonify(error='Nhà cung cấp nhận giọng từ chối yêu cầu.'),status
    except Exception:return jsonify(error='Nhận giọng tạm thời chưa sẵn sàng.'),503


@app.errorhandler(413)
def too_large(error):return jsonify(error='Yêu cầu vượt giới hạn kích thước.'),413


if __name__=='__main__':
    import sys
    if '--init' in sys.argv:
        if not get('password'):put('password',generate_password_hash(settings['initial_password']))
        if not get('claim_expires'):
            put('claim_hash',hashlib.sha256(settings['claim'].encode()).hexdigest());put('claim_expires',int(time.time())+7*86400)
        print('Studio state initialized; credentials remain in the protected config file.')
    else:
        from waitress import serve
        serve(app,host='127.0.0.1',port=31440,threads=8,channel_timeout=180,ident='Ember Studio')
