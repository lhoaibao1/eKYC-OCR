"""Isolated regression checks; never open the real Studio database or model cache."""
import json
import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch
from cryptography.fernet import Fernet
_tmp=tempfile.TemporaryDirectory(prefix='ember-library-test-')
os.environ['EMBER_STUDIO_DATA']=_tmp.name
os.environ['EMBER_STUDIO_CONFIG']=str(Path(_tmp.name)/'config.json')
Path(os.environ['EMBER_STUDIO_CONFIG']).write_text(json.dumps({'session':'isolated-test-session','origin':'https://studio.test','bridge':'b'*40,'encryption':Fernet.generate_key().decode()}))
import common
import model_library as lib
common.init();lib.init_library()
import app as studio

class LibraryTest(unittest.TestCase):
    def test_web_preview_requires_login_and_csrf(self):
        self.assertEqual(studio.app.test_client().post('/internal/web',json={'query':'test'}).status_code,401)
        self.assertEqual(studio.app.test_client().post('/api/web',json={'query':'test'}).status_code,401)
        self.assertEqual(self.client.post('/api/web',json={'query':'test'}).status_code,403)
        with patch.object(studio,'lookup',return_value={'results':[]}):
            self.assertEqual(self.client.post('/api/web',json={'query':'test'},headers=self.headers).status_code,200)

    def test_web_blocks_private_urls_and_queries(self):
        from web_lookup import public_url, public_query, PageText
        for value in ['https://127.0.0.1','https://10.0.0.1','https://[::1]','https://localhost/a','https://example.com/?token=private','http://example.com']:
            with self.assertRaises(ValueError):public_url(value)
        for value in ['user@example.com','customer 0912345678','Bearer abcdefghijklmnop']:
            with self.assertRaises(ValueError):public_query(value)
        self.assertEqual(public_query('VPBank lãi suất năm 2026'),'VPBank lãi suất năm 2026')
        parser=PageText();parser.feed('<title>Title</title><script>private()</script><nav>Menus</nav><p>Public article</p>')
        self.assertIn('Public article',parser.parts);self.assertNotIn('private()',parser.parts);self.assertNotIn('Menus',parser.parts)

    def test_model_loading_preserves_actual_failure_reason(self):
        import io,urllib.error
        error=urllib.error.HTTPError('http://worker/load',503,'Unavailable',{},io.BytesIO(json.dumps({'error':'Model vượt RAM của worker hiện tại.'}).encode()))
        with patch.object(studio,'ml',side_effect=error):
            result=self.client.post('/api/local/load',json={},headers=self.headers)
        self.assertEqual(result.status_code,409);self.assertIn('vượt RAM',result.json['error'])

    def setUp(self):
        self.client=studio.app.test_client()
        with self.client.session_transaction() as s:s.update(admin=True,csrf='test-token')
        self.headers={'X-CSRF-Token':'test-token','Origin':'https://studio.test'}
    def test_public_cannot_manage_and_csrf(self):
        self.assertEqual(studio.app.test_client().get('/api/library').status_code,401)
        self.assertEqual(self.client.post('/api/library/download',json={}).status_code,403)
    def test_repo_input_cannot_escape_host_or_cache(self):
        for repo in ['https://localhost/test','../test','org/../../etc','/etc/passwd','a/b?token=x']:
            with self.assertRaises(ValueError):lib.repo_name(repo)
    def test_old_jobs_migrate_with_original_base(self):
        with common.db() as c:
            self.assertIn('base_id',[r['name'] for r in c.execute('PRAGMA table_info(job)')])
        self.assertEqual(lib.active_base(),common.BASE_ID)
    def metadata(self):
        return {'sha':'a'*40,'safetensors':{'total':135_000_000},'siblings':[{'rfilename':'config.json','size':10},{'rfilename':'tokenizer_config.json','size':10},{'rfilename':'model.safetensors','size':270_000_000}],'cardData':{'license':'apache-2.0'}}
    def test_preflight_pins_commit_and_excludes_code(self):
        meta=self.metadata();meta['siblings'] += [{'rfilename':'evil.py','size':1},{'rfilename':'onnx/model.safetensors','size':10}]
        with patch.object(lib,'hf_json',side_effect=[meta,{'architectures':['LlamaForCausalLM']}]),patch.object(lib,'hardware',return_value={'max_parameters':650_000_000,'disk_free':10**10,'reserve_bytes':2*1024**3}):
            plan=lib.inspect_repo('org/model')
        self.assertTrue(plan['compatible']);self.assertEqual(plan['revision'],'a'*40)
        self.assertNotIn('evil.py',[f['name'] for f in plan['files']])
    def test_large_or_custom_code_models_explain_block(self):
        meta=self.metadata();meta['safetensors']['total']=7_000_000_000
        with patch.object(lib,'hf_json',side_effect=[meta,{'architectures':['LlamaForCausalLM'],'auto_map':{'AutoModel':'model.Custom'}}]):plan=lib.inspect_repo('org/model')
        self.assertFalse(plan['compatible']);self.assertGreaterEqual(len(plan['reasons']),2)
    def test_download_plan_is_server_validated(self):
        with patch.object(studio,'inspect_request',return_value={'downloadable':False,'storage_reasons':['Không đủ đĩa']}):
            r=self.client.post('/api/library/download',json={'repo':'org/model','compatible':True},headers=self.headers)
        self.assertEqual(r.status_code,400)
    def test_restart_does_not_recreate_a_removed_model(self):
        cache=common.ROOT/'models'/('models--'+common.BASE_ID.replace('/','--'))
        (cache/'refs').mkdir(parents=True,exist_ok=True)
        (cache/'refs'/'main').write_text('a'*40)
        folder=cache/'snapshots'/('a'*40);folder.mkdir(parents=True,exist_ok=True)
        (folder/'config.json').write_text('{}')
        with common.db() as c:c.execute('DELETE FROM local_model WHERE repo=?',(common.BASE_ID,))
        lib.init_library()
        with common.db() as c:
            self.assertIsNone(c.execute('SELECT 1 FROM local_model WHERE repo=?',(common.BASE_ID,)).fetchone())
            c.execute('INSERT INTO local_model(repo,created) VALUES(?,0)',(common.BASE_ID,))
    def test_large_model_can_be_stored_but_cannot_be_loaded(self):
        meta=self.metadata();meta['safetensors']['total']=7_000_000_000
        with patch.object(lib,'hf_json',side_effect=[meta,{'architectures':['LlamaForCausalLM']}]):plan=lib.inspect_repo('org/large')
        self.assertTrue(plan['downloadable']);self.assertFalse(plan['runnable'])
        with common.db() as c:c.execute('INSERT INTO local_model(repo,metadata,created) VALUES(?,?,0)',('org/large',json.dumps(plan)))
        with self.assertRaises(ValueError):lib.model_source('org/large')
        with common.db() as c:c.execute("DELETE FROM local_model WHERE repo='org/large'")
    def test_hf_link_and_gguf_repo_without_config_can_be_inspected(self):
        from source_http import SourceError
        meta={'sha':'b'*40,'safetensors':None,'siblings':[{'rfilename':'file.Q4_K_M.gguf','size':1000},{'rfilename':'file.Q8_0.gguf','size':2000}]}
        with patch.object(lib,'hf_json',side_effect=[meta,SourceError('missing config',404)]):
            plan=lib.inspect_repo('https://huggingface.co/org/model/blob/main/file.Q4_K_M.gguf')
        self.assertTrue(plan['downloadable']);self.assertEqual(plan['format'],'gguf');self.assertEqual(len(plan['files']),1)
        self.assertEqual(plan['origin_repo'],'org/model')
    def test_safetensors_other_names_and_nested_files_are_retained(self):
        selected,choices,fmt=lib.choose_files([{'rfilename':'weights/weights.safetensors','size':100},{'rfilename':'config.json','size':2}], 'weights/weights.safetensors')
        self.assertEqual(fmt,'safetensors');self.assertIn('weights/weights.safetensors',[x['name'] for x in selected])
    def test_modelscope_preserves_file_revision_and_checksum(self):
        entries=[{'Path':'config.json','Size':2,'Type':'blob','Revision':'abc','Sha256':'c'*64},{'Path':'file.gguf','Size':1024,'Type':'blob','Revision':'def','Sha256':'d'*64}]
        with patch.object(lib,'source_json',side_effect=[{'Code':200,'Data':{'Files':entries}},{}]):plan=lib.inspect_modelscope('org/model')
        self.assertEqual(plan['source'],'modelscope');self.assertTrue(plan['downloadable']);self.assertIn('Revision=def',plan['files'][0]['url']);self.assertEqual(plan['files'][0]['sha256'],'d'*64)
    def test_public_transport_rejects_private_addresses_and_redirect_credentials(self):
        import source_http as net
        import urllib.request
        with patch.object(net.socket,'getaddrinfo',return_value=[(2,1,6,'',('127.0.0.1',443))]):
            with self.assertRaises(ValueError):net.public_addresses('example.test')
        req=urllib.request.Request('https://huggingface.co/file',headers={'Authorization':'Bearer test-secret'})
        moved=net.SafeRedirect().redirect_request(req,None,302,'',{},'https://cdn.example.com/file')
        self.assertIsNone(moved.get_header('Authorization'))
    def test_hf_token_is_encrypted_and_only_tail_returned(self):
        token='hf_'+('z'*32)
        response=self.client.post('/api/library/credentials',json={'token':token},headers=self.headers)
        self.assertEqual(response.status_code,200);self.assertEqual(response.json['tail'],'zzzz')
        self.assertNotIn(token,response.get_data(as_text=True));self.assertNotIn(token,common.get('key_huggingface'))
        self.assertEqual(common.key('huggingface'),token)
        self.client.post('/api/library/credentials',json={'clear':True},headers=self.headers)
    def test_direct_endpoint_uses_content_disposition_filename(self):
        import io
        class Response(io.BytesIO):
            headers={'Content-Length':'12','Content-Type':'application/octet-stream','Content-Disposition':'attachment; filename="model Q4.gguf"'}
        with patch.object(lib,'open_source',return_value=Response(b'')):
            plan=lib.inspect_url('https://example.com/download/123')
        self.assertEqual(plan['files'][0]['name'],'model Q4.gguf');self.assertEqual(plan['format'],'gguf');lib.repo_name(plan['repo'])
    def test_safetensors_header_reports_actual_shapes_without_loading_weights(self):
        import io,struct
        from weight_metadata import safetensors_parameters
        header=json.dumps({'tensor':{'shape':[3,4],'dtype':'F32','data_offsets':[0,48]}}).encode()
        self.assertEqual(safetensors_parameters(io.BytesIO(struct.pack('<Q',len(header))+header)),12)
    def test_console_import_does_not_follow_symlinks(self):
        import console_files
        root=Path(_tmp.name)/'workspace-test';root.mkdir(exist_ok=True)
        external=Path(_tmp.name)/'outside.gguf';external.write_bytes(b'GGUFtest')
        (root/'escape.gguf').symlink_to(external)
        with patch.object(console_files,'WORK',root):
            with self.assertRaises(OSError):console_files.open_workspace('escape.gguf')
    def test_direct_download_resumes_and_checks_sha256(self):
        import io,hashlib
        import library_worker as worker
        data=b'GGUFpayload'
        folder=Path(_tmp.name)/'resume';folder.mkdir(exist_ok=True)
        target=folder/'test.gguf';target.with_name('test.gguf.incomplete').write_bytes(data[:4])
        with common.db() as c:c.execute("INSERT INTO model_download(id,repo,status,plan,total,created,updated) VALUES('resume-test','org/model','running','{}',?,0,0)",(len(data),))
        class Response(io.BytesIO):
            status=206
            headers={'Content-Range':'bytes 4-10/11','Content-Type':'application/octet-stream'}
        with patch.object(worker,'open_source',return_value=Response(data[4:])):
            actual=worker.http_file({'name':'test.gguf','url':'https://example.com/test.gguf','size':len(data),'sha256':hashlib.sha256(data).hexdigest()},target,'resume-test',lambda n:None)
        self.assertEqual(actual,len(data));self.assertEqual(target.read_bytes(),data)
        with common.db() as c:c.execute("DELETE FROM model_download WHERE id='resume-test'")
    def test_removing_variant_does_not_erase_another_running_variant_cache(self):
        origin='org/shared';folder=common.ROOT/'models'/'models--org--shared';folder.mkdir(exist_ok=True);(folder/'weight').write_bytes(b'data')
        with common.db() as c:
            c.execute('INSERT INTO local_model(repo,metadata,created) VALUES(?,?,0)',('org/shared--a',json.dumps({'source':'huggingface','origin_repo':origin})))
            c.execute("INSERT INTO model_download(id,repo,status,plan,created,updated) VALUES('shared-test','org/shared--b','running',?,0,0)",(json.dumps({'origin_repo':origin}),))
        lib.delete_model('org/shared--a')
        self.assertTrue((folder/'weight').exists())
        with common.db() as c:c.execute("DELETE FROM model_download WHERE id='shared-test'")
    def test_console_requires_login_and_csrf(self):
        self.assertEqual(studio.app.test_client().get('/api/console').status_code,401)
        self.assertEqual(self.client.post('/api/console',json={'command':'id'}).status_code,403)
        with patch.object(studio,'console',return_value=({'id':'test'},202)):
            self.assertEqual(self.client.post('/api/console',json={'command':'id'},headers=self.headers).status_code,202)
    def test_current_model_cannot_be_deleted(self):
        with self.assertRaises(ValueError):lib.delete_model(common.BASE_ID)
    def test_adapter_must_match_selected_base(self):
        with common.db() as c:c.execute("INSERT OR REPLACE INTO job(id,dataset_id,status,steps,max_length,created,updated,base_id) VALUES('adapter-test','d','completed',1,64,0,0,'org/other')")
        r=self.client.post('/api/jobs/adapter-test/activate',json={},headers=self.headers)
        self.assertEqual(r.status_code,409)
        with common.db() as c:c.execute("DELETE FROM job WHERE id='adapter-test'")
    def test_active_adapter_cannot_be_removed(self):
        import uuid
        jid=str(uuid.uuid4())
        with common.db() as c:
            c.execute("INSERT INTO job(id,dataset_id,status,steps,max_length,created,updated,base_id) VALUES(?, 'd','completed',1,64,0,0,?)",(jid,common.BASE_ID))
        common.put('active_adapter',jid)
        r=self.client.delete('/api/jobs/'+jid,headers=self.headers)
        self.assertEqual(r.status_code,409)
        common.put('active_adapter','')
        r=self.client.delete('/api/jobs/'+jid,headers=self.headers)
        self.assertEqual(r.status_code,200)
    def test_adapter_reference_protects_model_files(self):
        with common.db() as c:
            c.execute("INSERT INTO local_model(repo,created) VALUES('org/keep',0)")
            c.execute("INSERT INTO job(id,dataset_id,status,steps,max_length,created,updated,base_id) VALUES('keep','d','completed',1,64,0,0,'org/keep')")
        with self.assertRaises(ValueError):lib.delete_model('org/keep')
        with common.db() as c:c.execute("DELETE FROM job WHERE id='keep'");c.execute("DELETE FROM local_model WHERE repo='org/keep'")

if __name__=='__main__':unittest.main()
