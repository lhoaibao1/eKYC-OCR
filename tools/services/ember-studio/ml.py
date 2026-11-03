"""CPU-only model/LoRA worker. One operation at a time; web and voice live in separate services."""
import ctypes
import gc
import json
import os
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from common import ROOT, BASE_ID, init, db, get
from model_library import init_library, active_base, model_source
import gguf_runner

os.environ.setdefault('HF_HUB_DISABLE_XET','1')
os.environ.setdefault('TOKENIZERS_PARALLELISM','false')
os.environ.setdefault('OMP_NUM_THREADS','2')
lock = threading.Lock()
model = tokenizer = None
loaded_adapter = None
loaded_base = None
last_used = 0.0
state = {'phase':'idle','base':BASE_ID,'detail':''}


def unload():
    global model, tokenizer, loaded_adapter, loaded_base
    gguf_runner.stop()
    model = tokenizer = None
    loaded_adapter = loaded_base = None
    gc.collect()
    try:
        ctypes.CDLL('libc.so.6').malloc_trim(0)
    except Exception:
        pass


def local_model(quantized=True, repo=None):
    source=model_source(repo or active_base())
    import torch
    from transformers import AutoModelForCausalLM, AutoTokenizer
    torch.set_num_threads(2)
    tokenizer = AutoTokenizer.from_pretrained(source, cache_dir=ROOT/'models', local_files_only=True, trust_remote_code=False)
    # Broadwell has no native BF16. Use FP32 math, then INT8 on frozen linear layers.
    dtype = torch.float32
    base = AutoModelForCausalLM.from_pretrained(source, cache_dir=ROOT/'models', local_files_only=True, dtype=dtype, low_cpu_mem_usage=True, attn_implementation='eager', trust_remote_code=False)
    tokenizer.truncation_side="left"
    if tokenizer.pad_token_id is None:
        tokenizer.pad_token_id = tokenizer.eos_token_id
    return torch, base, tokenizer


def model_format(repo=None):
    with db() as c:row=c.execute('SELECT metadata FROM local_model WHERE repo=?',(repo or active_base(),)).fetchone()
    return json.loads(row['metadata']).get('format','safetensors') if row else 'safetensors'


def load_inference():
    global model, tokenizer, loaded_adapter, loaded_base, last_used
    if model_format()=='gguf':
        state.update(phase='loading',base=active_base(),detail='Đang nạp GGUF bằng llama.cpp.')
        gguf_runner.load(model_source(active_base()));last_used=time.monotonic();state.update(phase='ready',detail='');return
    active = get('active_adapter')
    selected=active_base()
    if model is not None and loaded_adapter == active and loaded_base == selected:
        return
    unload()
    state.update(phase='loading',base=selected,detail='Đang nạp '+selected+' từ ổ đĩa VPS.')
    torch, base, tokens = local_model()
    if active:
        with db() as c:adapter_job=c.execute('SELECT base_id FROM job WHERE id=?',(active,)).fetchone()
        if not adapter_job or adapter_job['base_id']!=selected:raise ValueError('Adapter không thuộc model đang dùng.')
        from peft import PeftModel
        base = PeftModel.from_pretrained(base, ROOT/'adapters'/active, is_trainable=False).merge_and_unload()
    base.eval()
    # AVX2 Broadwell has no BF16 instructions. INT8 is substantially faster for CPU chat.
    qconfigs={name:torch.ao.quantization.per_channel_dynamic_qconfig for name,module in base.named_modules() if isinstance(module,torch.nn.Linear) and name!="lm_head"}
    model = torch.ao.quantization.quantize_dynamic(base, qconfig_spec=qconfigs, dtype=torch.qint8, inplace=True)
    tokenizer, loaded_adapter, loaded_base = tokens, active, selected
    gc.collect()
    try:
        ctypes.CDLL('libc.so.6').malloc_trim(0)
    except Exception:
        pass
    last_used=time.monotonic()
    state.update(phase='ready',detail='')


def infer(body):
    global last_used
    if model_format()=='gguf':
        state.update(phase='loading',base=active_base(),detail='Đang xử lý bằng llama.cpp.')
        result=gguf_runner.infer(model_source(active_base()),body);last_used=time.monotonic();state.update(phase='ready',base=active_base(),detail='');return result
    import torch
    load_inference()
    messages = body.get('messages', [])[-14:]
    if not messages or not isinstance(messages,list):
        raise ValueError('Thiếu cuộc trò chuyện.')
    # The fixed base supports Qwen's normal chat/tool format; never execute generated code here.
    kwargs = {'tokenize':False,'add_generation_prompt':True}
    if body.get('tools'):
        kwargs['tools'] = body['tools']
    prompt = tokenizer.apply_chat_template(messages, **kwargs)
    encoded = tokenizer(prompt, return_tensors='pt', truncation=True, max_length=1536)
    started = time.monotonic()
    with torch.inference_mode():
        output = model.generate(**encoded, max_new_tokens=min(256,max(16,int(body.get('max_tokens',192)))),do_sample=False,pad_token_id=tokenizer.pad_token_id)
    text = tokenizer.decode(output[0][encoded.input_ids.shape[1]:], skip_special_tokens=True).strip()
    last_used = time.monotonic()
    calls = []
    import re
    for index, raw in enumerate(re.findall(r'<tool_call>\s*(.*?)\s*</tool_call>',text,re.S)):
        try:
            call=json.loads(raw)
            if isinstance(call.get('name'),str) and isinstance(call.get('arguments'),dict):
                calls.append({'id':'local_'+str(index),'type':'function','function':{'name':call['name'],'arguments':json.dumps(call['arguments'],ensure_ascii=False)}})
        except (ValueError,TypeError):
            pass
    if calls:
        text=re.sub(r'<tool_call>.*?</tool_call>','',text,flags=re.S).strip()
    return {'text':text,'calls':calls,'seconds':round(time.monotonic()-started,2),'tokens':output.shape[1]-encoded.input_ids.shape[1]}


def train(job):
    unload()
    state.update(phase='training',detail=job['id'])
    with db() as conn:
        dataset=conn.execute('SELECT rows FROM dataset WHERE id=?',(job['dataset_id'],)).fetchone()
    if not dataset:
        raise ValueError('Bộ dữ liệu không còn tồn tại.')
    if model_format(job['base_id'])=='gguf':raise ValueError('GGUF dùng để chat; LoRA cần model gốc Safetensors.')
    torch, base, tokens = local_model(False,job['base_id'])
    tokens.truncation_side="right"
    from peft import LoraConfig, get_peft_model
    base.config.use_cache=False
    base.requires_grad_(False)
    layers=base.config.num_hidden_layers
    final_prefix=f'model.layers.{layers-1}.'
    frozen={name:torch.ao.quantization.per_channel_dynamic_qconfig for name,module in base.named_modules() if isinstance(module,torch.nn.Linear) and not name.startswith(final_prefix) and name!='lm_head'}
    base=torch.ao.quantization.quantize_dynamic(base,qconfig_spec=frozen,dtype=torch.qint8,inplace=True)
    gc.collect()
    try:ctypes.CDLL('libc.so.6').malloc_trim(0)
    except Exception:pass
    options=LoraConfig(task_type='CAUSAL_LM',r=4,lora_alpha=8,lora_dropout=0.0,target_modules=['q_proj','v_proj'],layers_to_transform=[layers-1],bias='none')
    trained=get_peft_model(base,options)
    trained.train()
    optimizer=torch.optim.AdamW([p for p in trained.parameters() if p.requires_grad],lr=2e-4)
    examples=json.loads(dataset['rows'])
    history=[]
    for step in range(job['steps']):
        with db() as conn:
            current=conn.execute('SELECT cancel FROM job WHERE id=?',(job['id'],)).fetchone()
        if current['cancel']:
            with db() as conn:
                conn.execute("UPDATE job SET status='cancelled',updated=? WHERE id=?",(int(time.time()),job['id']))
            return
        messages=examples[step%len(examples)]['messages']
        full=tokens.apply_chat_template(messages,tokenize=False,add_generation_prompt=False)
        prefix=tokens.apply_chat_template(messages[:-1],tokenize=False,add_generation_prompt=True)
        encoded=tokens(full,return_tensors='pt',truncation=True,max_length=job['max_length'])
        prefix_size=len(tokens(prefix,add_special_tokens=False).input_ids)
        labels=encoded.input_ids.clone()
        labels[:,:min(prefix_size,labels.shape[1])]=-100
        if (labels!=-100).sum().item()<2:
            raise ValueError('Câu trả lời bị cắt hết. Rút ngắn ví dụ hoặc tăng độ dài mẫu.')
        optimizer.zero_grad(set_to_none=True)
        result=trained(**encoded,labels=labels)
        loss=result.loss
        if not torch.isfinite(loss):
            raise ValueError('Loss không hợp lệ; job dừng trước khi lưu adapter.')
        loss.backward()
        torch.nn.utils.clip_grad_norm_([p for p in trained.parameters() if p.requires_grad],1.0)
        optimizer.step()
        number=float(loss.detach());history.append({'step':step+1,'loss':round(number,5)})
        with db() as conn:
            conn.execute('UPDATE job SET step=?,loss=?,history=?,updated=? WHERE id=?',(step+1,number,json.dumps(history),int(time.time()),job['id']))
    folder=ROOT/'adapters'/job['id'];folder.mkdir(parents=True,exist_ok=True)
    trained.save_pretrained(folder,safe_serialization=True)
    (folder/'training-info.json').write_text(json.dumps({'base':job['base_id'],'method':'LoRA final block q_proj/v_proj','steps':job['steps'],'length':job['max_length'],'loss':history[-1]['loss'],'dataset':job['dataset_id'],'warning':'CPU experiment; evaluate before activation.'},ensure_ascii=False,indent=2))
    with db() as conn:
        conn.execute("UPDATE job SET status='completed',updated=? WHERE id=?",(int(time.time()),job['id']))
    del result,loss,optimizer,trained,base,tokens


def jobs():
    global last_used
    while True:
        time.sleep(2)
        if not lock.acquire(blocking=False):
            continue
        try:
            with db() as conn:
                job=conn.execute("SELECT * FROM job WHERE status='queued' ORDER BY created LIMIT 1").fetchone()
                if job:
                    conn.execute("UPDATE job SET status='running',updated=? WHERE id=?",(int(time.time()),job['id']))
            if job:
                try:
                    train(dict(job))
                except Exception as error:
                    with db() as conn:
                        conn.execute("UPDATE job SET status='failed',error=?,updated=? WHERE id=?",(str(error)[:400],int(time.time()),job['id']))
                finally:
                    unload();state.update(phase='idle',detail='')
            elif (model is not None or gguf_runner.process is not None) and time.monotonic()-last_used>180:
                unload();state.update(phase='idle',detail='')
        finally:
            lock.release()


class Handler(BaseHTTPRequestHandler):
    def log_message(self,*args):
        pass
    def reply(self,status,value):
        data=json.dumps(value,ensure_ascii=False).encode();self.send_response(status);self.send_header('Content-Type','application/json');self.send_header('Content-Length',str(len(data)));self.end_headers()
        try:self.wfile.write(data)
        except (BrokenPipeError,ConnectionResetError):pass
    def do_GET(self):
        self.reply(200,state) if self.path=='/healthz' else self.reply(404,{'error':'not_found'})
    def do_POST(self):
        if self.path not in ('/chat','/load','/select'):
            return self.reply(404,{'error':'not_found'})
        if not lock.acquire(blocking=False):
            return self.reply(503,{'error':'Worker đang huấn luyện hoặc xử lý câu khác.'})
        try:
            size=int(self.headers.get('Content-Length','0'))
            if size<0 or size>128000:
                return self.reply(413,{'error':'Yêu cầu quá lớn.'})
            body=json.loads(self.rfile.read(size) or b'{}')
            if self.path=='/select':
                selected=body.get('repo','');model_source(selected)
                with db() as c:
                    c.execute('BEGIN IMMEDIATE')
                    if not c.execute('SELECT 1 FROM local_model WHERE repo=?',(selected,)).fetchone():
                        return self.reply(409,{'error':'Model chưa tải xong.'})
                    if c.execute("SELECT 1 FROM job WHERE status IN ('queued','running')").fetchone():
                        return self.reply(409,{'error':'Chờ job hoàn tất trước khi chuyển model.'})
                    c.execute('UPDATE setting SET value=? WHERE key=?',(selected,'local_model_id'))
                    c.execute('UPDATE setting SET value=? WHERE key=?',('','active_adapter'))
                unload();state.update(phase='idle',base=selected,detail='')
                return self.reply(200,{'ready':True,'base':selected})
            if self.path=='/load':
                load_inference();return self.reply(200,{'ready':True})
            self.reply(200,infer(body))
        except Exception as error:
            self.reply(503,{'error':str(error)[:300]})
        finally:
            if state['phase'] not in ('training',):state.update(phase='ready' if model is not None or gguf_runner.process is not None else 'idle')
            lock.release()


if __name__=='__main__':
    init();init_library();state['base']=active_base()
    with db() as conn:
        conn.execute("UPDATE job SET status='failed',error='Worker đã khởi động lại; job cũ đã dừng.',updated=? WHERE status='running'",(int(time.time()),))
    threading.Thread(target=jobs,daemon=True).start()
    ThreadingHTTPServer(('127.0.0.1',31435),Handler).serve_forever()
