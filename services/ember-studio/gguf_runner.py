"""Local llama.cpp child in the CPU worker's existing memory/CPU cgroup."""
import json
import os
import subprocess
import time
import urllib.error
import urllib.request
from pathlib import Path
from common import ROOT

process=None;loaded=''

def stop():
    global process,loaded
    if process:
        process.terminate()
        try:process.wait(timeout=5)
        except subprocess.TimeoutExpired:process.kill();process.wait()
    process=None;loaded=''

def load(path):
    global process,loaded
    if process and process.poll() is None and loaded==path:return
    stop()
    binary=Path('/opt/ember-studio/llama/llama-server')
    if not binary.is_file():raise ValueError('Engine llama.cpp chưa được cài.')
    with open(path,'rb') as f:
        if f.read(4)!=b'GGUF':raise ValueError('Tệp chưa có header GGUF hợp lệ.')
    process=subprocess.Popen([str(binary),'-m',path,'--host','127.0.0.1','--port','31436','-c','2048','-t','2','-ngl','0','--parallel','1','--jinja','--no-warmup','--log-disable'],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,env={'PATH':'/usr/bin:/bin','LANG':'C.UTF-8','OMP_NUM_THREADS':'2'})
    for _ in range(240):
        if process.poll() is not None:stop();raise ValueError('llama.cpp chưa nạp được GGUF này. Kiểm tra kiến trúc và RAM của tệp.')
        try:
            with urllib.request.urlopen('http://127.0.0.1:31436/health',timeout=1) as r:
                if r.status==200:loaded=path;return
        except (OSError,urllib.error.URLError):pass
        time.sleep(.25)
    stop();raise ValueError('Nạp GGUF vượt thời gian chờ.')

def infer(path,body):
    load(path);start=time.monotonic()
    payload={k:v for k,v in body.items() if k in ('messages','tools','tool_choice','temperature')}
    payload.update(stream=False,max_tokens=min(256,max(16,int(body.get('max_tokens',192)))),chat_template_kwargs={'enable_thinking':False})
    req=urllib.request.Request('http://127.0.0.1:31436/v1/chat/completions',data=json.dumps(payload,ensure_ascii=False).encode(),headers={'Content-Type':'application/json'})
    try:
        with urllib.request.urlopen(req,timeout=120) as r:result=json.load(r)
    except urllib.error.HTTPError as e:
        e.close();raise ValueError('GGUF chưa xử lý được cuộc trò chuyện này; kiểm tra chat template và độ dài ngữ cảnh.') from None
    message=result['choices'][0]['message']
    return {'text':message.get('content') or message.get('reasoning_content') or '', 'calls':message.get('tool_calls') or [],'seconds':round(time.monotonic()-start,2)}
