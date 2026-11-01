"""Loopback CONNECT bridge for UAT's Ember client. One pinned AI origin, encrypted end to end."""
import os
import select
import socket
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

TARGET_HOST = os.environ.get('EMBER_TARGET_HOST', 'ember.103.72.97.99.nip.io')
TARGET_IP = os.environ.get('EMBER_TARGET_IP', '103.72.97.99')
TARGETS = {TARGET_HOST + ':443': (TARGET_IP, 443), TARGET_IP + ':30443': (TARGET_IP, 30443)}
slots = threading.BoundedSemaphore(6)


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_CONNECT(self):
        if self.path not in TARGETS:
            self.send_error(403, 'Only the pinned Ember Studio and voice endpoints are allowed')
            return
        if not slots.acquire(blocking=False):
            self.send_error(503, 'Ember bridge is busy')
            return
        try:
            # No proxy DNS: pin the destination IP. The Go client still validates Studio's TLS certificate/SNI.
            upstream = socket.create_connection(TARGETS[self.path], timeout=8)
            with upstream:
                self.send_response(200, 'Connection Established')
                self.end_headers()
                self.wfile.flush()
                self.close_connection = True
                self.connection.settimeout(12)
                upstream.settimeout(12)
                deadline = time.monotonic() + 180
                while time.monotonic() < deadline:
                    ready, _, _ = select.select([self.connection, upstream], [], [], 15)
                    for source in ready:
                        data = source.recv(65536)
                        if not data:
                            return
                        (upstream if source is self.connection else self.connection).sendall(data)
        except OSError:
            self.close_connection = True
        finally:
            slots.release()


if __name__ == '__main__':
    server = ThreadingHTTPServer(('127.0.0.1', 31448), Handler)
    server.daemon_threads = True
    print('Ember UAT bridge ready: loopback to the pinned Studio origin only.', flush=True)
    server.serve_forever()
