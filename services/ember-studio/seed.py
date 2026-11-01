import json,sys,uuid
from common import init,db,get,save_key,save_document
init();value=json.load(sys.stdin)
for provider in ('groq','openrouter'):
 if value.get(provider) and not get('key_'+provider):save_key(provider,value[provider])
if value.get('knowledge'):
 with db() as conn:exists=conn.execute("SELECT 1 FROM document WHERE title='Kiến thức đã lưu từ HUB'").fetchone()
 if not exists:save_document(str(uuid.uuid4()),'Kiến thức đã lưu từ HUB',value['knowledge'])
print('Provider connection and existing knowledge imported without exposing credentials.')
