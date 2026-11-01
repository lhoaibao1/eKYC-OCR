import http.client
import json
import socket

class Connection(http.client.HTTPConnection):
    def connect(self):
        self.sock=socket.socket(socket.AF_UNIX,socket.SOCK_STREAM);self.sock.settimeout(self.timeout);self.sock.connect('/run/ember-console/control.sock')

def console(path,body=None):
    conn=Connection('localhost',timeout=5)
    try:
        conn.request('GET' if body is None else 'POST',path,body=None if body is None else json.dumps(body).encode(),headers={'Content-Type':'application/json'})
        response=conn.getresponse();return json.loads(response.read(2*1024*1024)),response.status
    except (OSError,ValueError):return {'error':'Worker lệnh chưa sẵn sàng.'},503
    finally:conn.close()
