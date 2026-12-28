import os,re,json,subprocess
project=os.environ['TP819_PROJECT']
assert re.fullmatch(r'tp819-ci-[0-9]+-[0-9]+',project)
def get(*a):return subprocess.check_output(a,stderr=subprocess.DEVNULL,text=True,timeout=15)
ledger=json.loads(get('docker','exec','tp-agent-'+project,'cat','/run/agent/state/state.json.activation'))
row=ledger['instances']['ovms-cloud'];cid=row['container_id'];assert re.fullmatch(r'[0-9a-f]{64}',cid)
x=json.loads(get('docker','inspect','--format','{{json .}}',cid))
assert x['Id']==cid and re.fullmatch(r'/tp-agent-prepared-[0-9a-f]{40}',x['Name'])
assert project+'_thingspanel_network' in x['NetworkSettings']['Networks']
subprocess.run(['docker','rm','-f',cid],check=True,stdout=subprocess.DEVNULL)
