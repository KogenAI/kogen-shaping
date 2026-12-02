"""Work done inside a real controls checkout. All measurement files have a sole writer."""
import fcntl
import json
import os
from pathlib import Path
import socket
import sqlite3
import subprocess
import sys
import tempfile
import time

phase, destination, case = sys.argv[1:4]
out = Path(destination)
root = Path.cwd()
arm = (root / 'arm').read_text().strip()
tmp = Path(tempfile.gettempdir()).resolve()
state = out / 'common' if case == 'shared' else tmp
state.mkdir(exist_ok=True)
os.chdir(state)
row = dict(arm=arm, phase=phase, start=time.monotonic(), pid=os.getpid(), tree=str(root), tmp=str(tmp), state=str(state))
record = out / (arm + '-' + phase + '.json')

def save():
    record.write_text(json.dumps(row))

save()
if case == 'limited':
    lease = (out / 'one-slot').open('a')
    fcntl.flock(lease, fcntl.LOCK_EX | fcntl.LOCK_NB)
db = sqlite3.connect('fixture.db')
if phase == 'setup':
    db.execute('create table if not exists stamp(name text)')
    db.execute('delete from stamp')
    db.execute('insert into stamp values (?)', (arm,))
    db.commit()
    (tmp / 'owner').write_text(arm)
    status = 0
else:
    row.update(owner=(tmp / 'owner').read_text(), stored=db.execute('select name from stamp').fetchone()[0], report=os.environ['KOGEN_ACCEPTANCE_REPORT'])
    with socket.socket(socket.AF_UNIX) as local, socket.socket() as tcp:
        local.bind('fixture.sock')
        tcp.bind(('127.0.0.1', 0))
        tcp.listen()
        row.update(port=tcp.getsockname()[1], sock=str(state / 'fixture.sock'))
        os.chdir(root)
        args = [os.environ['KOGEN_NODE'], os.path.join(os.environ['KOGEN_CUCUMBER'], '@cucumber/cucumber/bin/cucumber.js'), '--strict', '--require', 'features/steps/*.js', '--format', 'message:' + row['report'], os.environ['KOGEN_ACCEPTANCE_FEATURES']]
        if case == 'deadline' and arm == 'add':
            args = ['sleep', '30']
        child = subprocess.Popen(args, env={**os.environ, 'NODE_PATH': os.environ['KOGEN_CUCUMBER']})
        row['child'] = child.pid
        save()
        status = child.wait()
        time.sleep(0.8)
        if Path(row['report']).exists():
            (out / (arm + '.ndjson')).write_bytes(Path(row['report']).read_bytes())
        os.unlink(row['sock'])
db.close()
row.update(end=time.monotonic(), status=status)
save()
sys.exit(status)
