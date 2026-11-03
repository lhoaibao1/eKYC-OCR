"""State shared by the small Studio web service and isolated CPU model worker."""
import hashlib
import json
import os
import re
import sqlite3
import time
from pathlib import Path

ROOT = Path(os.environ.get('EMBER_STUDIO_DATA', '/var/lib/ember-studio'))
CONFIG = Path(os.environ.get('EMBER_STUDIO_CONFIG', '/etc/ember-studio/config.json'))
BASE_ID = 'Qwen/Qwen2.5-0.5B-Instruct'
CLOUD = ['openai/gpt-oss-20b', 'openai/gpt-oss-120b', 'qwen/qwen3.8-27b']
DEFAULT_PROMPT = 'Bạn là Ember, trợ lý nói tiếng Việt. Trả lời rõ ràng, thân thiện; thiếu dữ liệu thì hỏi lại. Không bịa chính sách, số liệu hay điều kiện chiến dịch. VP là cách chủ sản phẩm gọi VPBank; tên chưa rõ thì hỏi xác nhận.'


def config():
    return json.loads(CONFIG.read_text())


def db():
    ROOT.mkdir(parents=True, exist_ok=True)
    conn = sqlite3.connect(ROOT / 'studio.sqlite', timeout=15)
    conn.row_factory = sqlite3.Row
    conn.execute('PRAGMA journal_mode=WAL')
    conn.execute('PRAGMA busy_timeout=15000')
    return conn


def init():
    with db() as conn:
        conn.executescript('''
CREATE TABLE IF NOT EXISTS setting(key TEXT PRIMARY KEY,value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS document(id TEXT PRIMARY KEY,title TEXT NOT NULL,content TEXT NOT NULL,updated INTEGER NOT NULL);
CREATE VIRTUAL TABLE IF NOT EXISTS knowledge USING fts5(doc_id UNINDEXED,title,body,tokenize='unicode61 remove_diacritics 2');
CREATE TABLE IF NOT EXISTS dataset(id TEXT PRIMARY KEY,name TEXT NOT NULL,rows TEXT NOT NULL,created INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS job(id TEXT PRIMARY KEY,dataset_id TEXT NOT NULL,status TEXT NOT NULL,steps INTEGER NOT NULL,max_length INTEGER NOT NULL,step INTEGER NOT NULL DEFAULT 0,loss REAL,history TEXT NOT NULL DEFAULT '[]',error TEXT NOT NULL DEFAULT '',created INTEGER NOT NULL,updated INTEGER NOT NULL,cancel INTEGER NOT NULL DEFAULT 0);
''')
        defaults = {'prompt': DEFAULT_PROMPT, 'cloud_models': json.dumps(CLOUD), 'local_enabled': 'true', 'active_adapter': '', 'speech_terms': 'Ember, VP, VPBank, vê pê, AccessTrade, HyperLead, Shinhan, SFinance, Publisher, traffic, postback'}
        for key, value in defaults.items():
            conn.execute('INSERT OR IGNORE INTO setting VALUES(?,?)', (key, value))
    for folder in ['adapters', 'models', 'exports']:
        (ROOT / folder).mkdir(exist_ok=True)


def get(key, default=''):
    with db() as conn:
        row = conn.execute('SELECT value FROM setting WHERE key=?', (key,)).fetchone()
    return row['value'] if row else default


def put(key, value):
    with db() as conn:
        conn.execute('INSERT INTO setting VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value', (key, str(value)))


def key(provider):
    from cryptography.fernet import Fernet
    sealed = get('key_' + provider)
    return Fernet(config()['encryption'].encode()).decrypt(sealed.encode()).decode() if sealed else ''


def save_key(provider, value):
    from cryptography.fernet import Fernet
    put('key_' + provider, Fernet(config()['encryption'].encode()).encrypt(value.encode()).decode() if value else '')


def save_document(doc_id, title, content):
    title, content = title.strip()[:160], content.strip()
    if not title or not content or len(content) > 400000:
        raise ValueError('Tên hoặc nội dung tài liệu chưa hợp lệ (tối đa 400.000 ký tự).')
    with db() as conn:
        conn.execute('INSERT INTO document VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET title=excluded.title,content=excluded.content,updated=excluded.updated', (doc_id,title,content,int(time.time())))
        conn.execute('DELETE FROM knowledge WHERE doc_id=?', (doc_id,))
        for start in range(0, len(content), 750):
            conn.execute('INSERT INTO knowledge(doc_id,title,body) VALUES(?,?,?)', (doc_id, title, content[start:start+1000]))


def search(query, limit=5):
    terms = list(dict.fromkeys(re.findall(r'[^\W_]{2,}', query.lower(), flags=re.UNICODE)))[:25]
    if 'vp' in terms and 'vpbank' not in terms:
        terms.append('vpbank')
    if not terms:
        return []
    expression = ' OR '.join('"' + token + '"' for token in terms)
    with db() as conn:
        rows = conn.execute('SELECT doc_id,title,body FROM knowledge WHERE knowledge MATCH ? ORDER BY bm25(knowledge,0,3,1) LIMIT ?', (expression, limit)).fetchall()
    return [{'id': r['doc_id'], 'title': r['title'], 'text': r['body']} for r in rows]


def training_rows(raw):
    out = []
    for line in raw.splitlines():
        if not line.strip():
            continue
        value = json.loads(line)
        if not isinstance(value, dict):
            raise ValueError('Mỗi dòng cần là một đối tượng JSON.')
        messages = value.get('messages')
        if messages is None:
            prompt, answer = value.get('prompt', ''), value.get('completion', value.get('answer', ''))
            messages = [{'role':'user','content':prompt},{'role':'assistant','content':answer}]
        if not isinstance(messages, list) or not 2 <= len(messages) <= 8:
            raise ValueError('Mỗi ví dụ cần 2–8 tin nhắn.')
        cleaned = []
        for message in messages:
            if not isinstance(message, dict) or message.get('role') not in ('system','user','assistant') or not isinstance(message.get('content'), str) or not message['content'].strip():
                raise ValueError('Tin nhắn phải có role và nội dung không trống.')
            if len(message['content']) > 6000:
                raise ValueError('Một tin nhắn dài quá 6.000 ký tự.')
            cleaned.append({'role':message['role'],'content':message['content'].strip()})
        if cleaned[-1]['role'] != 'assistant' or not any(m['role']=='user' for m in cleaned):
            raise ValueError('Ví dụ phải có câu hỏi và kết thúc bằng câu trả lời chuẩn.')
        out.append({'messages': cleaned})
    if not 1 <= len(out) <= 500:
        raise ValueError('Mỗi bộ dữ liệu cần 1–500 ví dụ.')
    return out
