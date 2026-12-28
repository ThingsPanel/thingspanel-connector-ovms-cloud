import hashlib,json,subprocess,pathlib,tempfile,sys
def copy(image,td):
    cid=subprocess.check_output(['docker','create','--platform','linux/amd64',image],text=True).strip()
    try:
        dst=pathlib.Path(td)/'app';subprocess.run(['docker','cp',cid+':/app',str(dst)],check=True,stdout=subprocess.DEVNULL);return hashlib.sha256(dst.read_bytes()).hexdigest()
    finally: subprocess.run(['docker','rm',cid],check=True,stdout=subprocess.DEVNULL)
x,y=[json.loads(subprocess.check_output(['docker','image','inspect',r]))[0] for r in sys.argv[1:]]
# Docker COPY adds public fixture CA, RUN appends CA/removes temp file: two layers only.
assert y['RootFS']['Layers'][:len(x['RootFS']['Layers'])]==x['RootFS']['Layers'] and len(y['RootFS']['Layers'])==len(x['RootFS']['Layers'])+2
for v in (x,y):assert v['Config']['User']=='65534:65534' and v['Config']['Entrypoint']==['/app']
with tempfile.TemporaryDirectory() as t:assert copy(sys.argv[1],t)==copy(sys.argv[2],t)
