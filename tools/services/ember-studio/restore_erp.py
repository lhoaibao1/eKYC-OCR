"""Operator-only rollback of the ERP pause; does not delete or recreate volumes."""
import json,subprocess
from pathlib import Path
for entry in json.loads(Path('/opt/ember-studio/erp-restore.json').read_text()):
 name=entry['name']
 if not name.startswith('3rdvn-erp-'):raise ValueError('Unexpected container name')
 rule=entry['restart'];policy=rule['Name'] or 'no'
 if policy=='on-failure' and rule.get('MaximumRetryCount'):policy+=':'+str(rule['MaximumRetryCount'])
 subprocess.run(['docker','update','--restart='+policy,name],check=True)
 if entry['running']:subprocess.run(['docker','start',name],check=True)
