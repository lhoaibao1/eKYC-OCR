import os
os.environ.setdefault('HF_HUB_DISABLE_XET','1')
from huggingface_hub import snapshot_download
from common import BASE_ID,ROOT
path=snapshot_download(BASE_ID,cache_dir=ROOT/'models',allow_patterns=['*.json','*.safetensors','tokenizer*','vocab.json','merges.txt','*.jinja','LICENSE'],max_workers=2)
print('Base model downloaded:',BASE_ID,flush=True)
