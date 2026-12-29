"""Optional one-origin, read-only view. Runs only for a temporary Brave window.

No file service, no CONNECT, no cookies, no requests to the open Internet.
The parent supplies one verified onion URL through stdin and owns our lifetime.
"""
import http.client
import http.server
import json
import re
import secrets
import socket
import ssl
import sys
import threading
from urllib.parse import urlsplit, urljoin, urlunsplit
import socks

HOST = re.compile(r'(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)*[a-z2-7]{56}\.onion')
MAX_BODY = 8 * 1024 * 1024
TYPES = frozenset(('text/html','text/css','text/plain','image/png','image/jpeg',
                   'image/gif','image/webp','image/avif','image/x-icon','image/svg+xml',
                   'font/woff','font/woff2','application/font-woff','font/ttf','font/otf'))
CSP = ("sandbox allow-same-origin; default-src 'none'; img-src 'self' data:; "
       "style-src 'self' 'unsafe-inline'; font-src 'self' data:; form-action 'none'; "
       "base-uri 'self'; frame-ancestors 'none'; object-src 'none'")

def origin(link):
    if len(link)>4096 or '\\' in link or any(ord(c)<32 or ord(c)==127 for c in link):
        raise ValueError("URL")
    u = urlsplit(link)
    if (u.scheme not in ('http','https') or u.username is not None or
            not HOST.fullmatch(u.hostname or '') or len(u.hostname)>253 or
            u.port == 0 or u.netloc.endswith(':')):
        raise ValueError("onion origin")
    return u.scheme, u.hostname, u.port or (443 if u.scheme == 'https' else 80)

class Source(http.client.HTTPConnection):
    def connect(self):
        # Do not evaluate OS/environment proxies, DNS or alternative routes.
        sock = socks.socksocket(socket.AF_INET, socket.SOCK_STREAM)
        try:
            sock.settimeout(45)
            sock.set_proxy(socks.SOCKS5, '127.0.0.1', self.socks_port, rdns=True)
            sock.connect((self.host, self.port))
            self.sock = ssl.create_default_context().wrap_socket(sock, server_hostname=self.host) if self.tls else sock
        except BaseException:
            sock.close()
            raise

class Handler(http.server.BaseHTTPRequestHandler):
    protocol_version = 'HTTP/1.0'
    def log_message(self, *args):
        pass
    def setup(self):
        super().setup()
        self.connection.settimeout(12)

    def reply(self, status, data=b'', mime='text/plain; charset=utf-8', location=None):
        self.send_response_only(status)
        self.send_header('Content-Type', mime)
        self.send_header('Content-Length', str(len(data)))
        self.send_header('Connection','close')
        self.send_header('Content-Security-Policy', CSP)
        self.send_header('Referrer-Policy','no-referrer')
        self.send_header('X-Content-Type-Options','nosniff')
        self.send_header('Cache-Control','no-store')
        self.send_header('Cross-Origin-Resource-Policy','same-origin')
        if location:
            self.send_header('Location', location)
        self.end_headers()
        if self.command=='GET':
            self.wfile.write(data)

    def do_CONNECT(self):
        self.reply(403)
    do_POST = do_PUT = do_DELETE = do_CONNECT

    def do_GET(self):
        s = self.server
        if (self.headers.get_all('Host') != [s.alias] or
            self.headers.get('Sec-Fetch-Site','none') not in ('same-origin','none') or
            self.headers.get('Origin',s.local) != s.local or
            self.headers.get('Transfer-Encoding') or self.headers.get('Content-Length','0') != '0'):
            return self.reply(403)
        try:
            u = urlsplit(self.path)
            if (len(self.path)>8192 or '\\' in self.path or u.fragment or
                ((u.scheme or u.netloc) and (u.scheme!='http' or u.netloc!=s.alias)) or
                not (u.path or '/').startswith('/') or u.path.startswith('//')):
                return self.reply(403)
            route = urlunsplit(('', '', u.path or '/', u.query, ''))
            if not route.isascii():
                return self.reply(400)
        except ValueError:
            return self.reply(400)
        scheme, host, port = s.target
        c = Source(host,port)
        c.socks_port, c.tls = s.socks_port, scheme == 'https'
        try:
            # Construct a new request. The caller never sets the peer or Host.
            c.request(self.command, route, headers={'Host': s.authority,'Connection':'close',
                        'Accept-Encoding':'identity','User-Agent':'Privacier-Reader/1'})
            with c.getresponse() as r:
                if r.status in (301,302,303,307,308):
                    try:
                        location=r.getheader('Location')
                        if not location or not location.isascii():
                            raise ValueError("invalid redirect")
                        target=urljoin(s.remote+route, location)
                        if origin(target)!=s.target:
                            raise ValueError("different origin")
                    except ValueError:
                        return self.reply(403,b'Reader: redirect to a different origin blocked.')
                    v=urlsplit(target)
                    return self.reply(302, location=urlunsplit(('http',s.alias,v.path or '/',v.query,v.fragment)))
                if not 200 <= r.status <= 599:
                    return self.reply(502)
                mime=r.headers.get_content_type().lower()
                if (mime not in TYPES or r.getheader('Content-Encoding','identity').lower()!='identity'
                        or r.headers.get_content_disposition()=='attachment'):
                    return self.reply(415,b'Reader: unsupported content.')
                if r.length is not None and r.length > MAX_BODY:
                    return self.reply(413)
                data=r.read(MAX_BODY+1)
                if len(data)>MAX_BODY:
                    return self.reply(413)
                if mime in ('text/html','text/css','image/svg+xml'):
                    data=s.same_origin.sub(s.local.encode('ascii'), data)
                if mime.startswith('text/'):
                    charset=r.headers.get_content_charset() or 'utf-8'
                    mime += '; charset=' + (charset if re.fullmatch(r'[A-Za-z0-9._-]{1,36}',charset) else 'utf-8')
                return self.reply(r.status,data,mime)
        except (OSError, ValueError, http.client.HTTPException):
            self.reply(502,b'Reader: unable to reach the selected onion service through Tor or validate TLS.')
        finally:
            c.close()
    do_HEAD = do_GET

class Reader(http.server.ThreadingHTTPServer):
    allow_reuse_address=False
    def __init__(self, link):
        self.target=origin(link)
        self.authority=urlsplit(link).netloc.lower()
        self.remote=self.target[0]+'://'+self.authority
        self.socks_port=9050
        self.slots=threading.BoundedSemaphore(10)
        self.same_origin=re.compile(
            rb'(?<![a-z0-9:+./-])(?:'+self.target[0].encode()+rb':)?//'+
            re.escape(self.authority.encode('ascii'))+rb'''(?=[/?#'"\s)]|$)''', re.I)
        super().__init__(('127.0.0.1',0),Handler)
        self.alias='pv-'+secrets.token_hex(16)+'.localhost:'+str(self.server_port)
        self.local='http://'+self.alias

    def process_request(self, request, client_address):
        if not self.slots.acquire(blocking=False):
            self.shutdown_request(request)
            return
        try:
            super().process_request(request,client_address)
        except BaseException:
            self.slots.release()
            raise

    def process_request_thread(self, *args):
        try:
            super().process_request_thread(*args)
        finally:
            self.slots.release()

    def handle_error(self,*args):
        pass  # Never emit addresses, paths or request headers.

def main():
    if sys.platform=='win32':
        import ctypes
        if ctypes.windll.shell32.IsUserAnAdmin():
            return 1
    message = json.loads(sys.stdin.buffer.readline(32768))
    with Reader(message['url']) as server:
        thread=threading.Thread(target=server.serve_forever,daemon=True)
        thread.start()
        print(server.alias,flush=True)
        sys.stdin.buffer.read(1)  # Parent closes the pipe when Brave exits.
        server.shutdown()
    return 0

if __name__=='__main__':
    try:
        sys.exit(main())
    except Exception:
        sys.exit(1)
