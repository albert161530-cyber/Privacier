"""Local HTTP + SOCKS5 integration. No external traffic or real onion service."""
import http.client
import importlib.util
from pathlib import Path
import queue
import socketserver
import threading
import unittest
import ssl
from unittest import mock

ROOT=Path(__file__).resolve().parents[1]
spec=importlib.util.spec_from_file_location("brave_reader",ROOT/'onionshare/brave_reader.py')
mod=importlib.util.module_from_spec(spec)
spec.loader.exec_module(mod)
HOST='a'*56+'.onion'

class FakeTor(socketserver.StreamRequestHandler):
    def handle(self):
        self.connection.settimeout(5)
        if self.rfile.read(3)!=b'\x05\x01\x00':
            return
        self.wfile.write(b'\x05\x00')
        if self.rfile.read(4)!=b'\x05\x01\x00\x03':
            return
        target=self.rfile.read(self.rfile.read(1)[0]).decode('ascii')
        port=int.from_bytes(self.rfile.read(2),'big')
        self.wfile.write(b'\x05\x00\x00\x01\x7f\x00\x00\x01\x00\x50')
        first=self.rfile.readline(8192)
        if not first:
            return
        headers=http.client.parse_headers(self.rfile)
        self.server.seen.put((target,port,first,headers))
        self.wfile.write(self.server.reply)

class BraveTests(unittest.TestCase):
    def setUp(self):
        self.tor=socketserver.ThreadingTCPServer(('127.0.0.1',0),FakeTor)
        self.tor.seen=queue.Queue()
        self.tor.reply=b'HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: 2\r\n\r\nok'
        self.reader=mod.Reader('http://'+HOST+':8080/story')
        self.reader.socks_port=self.tor.server_address[1]
        for server in (self.tor,self.reader):
            thread=threading.Thread(target=server.serve_forever,args=(.03,),daemon=True)
            thread.start()
            self.addCleanup(server.server_close)
            self.addCleanup(server.shutdown)

    def call(self,path='/index',method='GET',headers=None):
        c=http.client.HTTPConnection('127.0.0.1',self.reader.server_port,timeout=6)
        try:
            c.request(method,path,headers={'Host':self.reader.alias,**(headers or {})})
            with c.getresponse() as resp:
                return resp.status,resp.headers,resp.read()
        finally:
            c.close()

    def test_remote_dns_and_isolated_origin(self):
        self.tor.reply=(b'HTTP/1.0 200 OK\r\nContent-Type: text/html\r\nSet-Cookie: test=1\r\n\r\n'
                        +f'<img src="http://{HOST}:8080/p"><a href="//{HOST}:8080/story">'.encode())
        with mock.patch('socket.gethostbyname',side_effect=AssertionError('local lookup')):
            status,h,data=self.call(self.reader.local+'/article?a=1',headers={'Authorization':'private','Cookie':'never','Referer':'private'})
        self.assertEqual(status,200)
        target,port,line,headers=self.tor.seen.get_nowait()
        self.assertEqual((target,port,line),(HOST,8080,b'GET /article?a=1 HTTP/1.1\r\n'))
        self.assertEqual(headers['Host'],HOST+':8080')
        self.assertFalse(any(key in headers for key in ['Cookie','Authorization','Referer']))
        self.assertNotIn('Set-Cookie',h)
        self.assertIn("default-src 'none'",h['Content-Security-Policy'])
        self.assertNotIn('allow-scripts',h['Content-Security-Policy'])
        self.assertEqual(data.count(self.reader.local.encode()),2)

    def test_headers_and_wrong_destinations(self):
        for method,path,extra in [('POST','/',{}),('CONNECT','example.org:443',{}),
               ('GET','http://other.invalid/',{}),('GET','/',{'Host':'localhost'}),
               ('GET','/',{'Origin':'http://site.invalid'}),('GET','/',{'Sec-Fetch-Site':'cross-site'}),
               ('GET','/',{'Transfer-Encoding':'chunked'})]:
            with self.subTest(method=method,path=path,headers=extra):
                self.assertEqual(self.call(path,method,extra)[0],403)
        self.assertTrue(self.tor.seen.empty())

    def test_redirect_stays_on_selected_origin(self):
        for location in ['https://example.invalid/', 'http://'+'b'*56+'.onion/', 'http://127.0.0.1/']:
            self.tor.reply=b'HTTP/1.1 302 Found\r\nLocation: '+location.encode()+b'\r\n\r\n'
            self.assertEqual(self.call()[0],403)
        self.tor.reply=b'HTTP/1.0 302 Found\r\nLocation: ./news?today=1#head\r\n\r\n'
        status,h,_=self.call('/dir/file')
        self.assertEqual((status,h['Location']),(302,self.reader.local+'/dir/news?today=1#head'))

    def test_image_and_limits(self):
        self.tor.reply=b'HTTP/1.0 200 OK\r\nContent-Type: image/png\r\n\r\npng'
        self.assertEqual(self.call()[2],b'png')
        self.tor.reply=b'HTTP/1.0 200 OK\r\nContent-Type: text/css\r\nContent-Length: 99000000\r\n\r\n'
        self.assertEqual(self.call()[0],413)
        self.tor.reply=b'HTTP/1.0 200 OK\r\nContent-Type: application/octet-stream\r\n\r\nblocked'
        self.assertEqual(self.call()[0],415)

    def test_invalid_origins(self):
        for url in ('http://localhost/','http://'+HOST+'.example/','ftp://'+HOST,'https://u@'+HOST,
                    'file:///tmp','http://'+HOST+':0','http://'+HOST+'\\x','http://'+HOST+':65536'):
            with self.assertRaises(ValueError):
                mod.origin(url)
        self.assertEqual(mod.origin('https://sub.'+HOST+'/'),('https','sub.'+HOST,443))

    def test_tls_error_never_retries_over_http(self):
        self.reader.target=('https',HOST,443)
        with mock.patch.object(ssl.SSLContext,'wrap_socket',side_effect=ssl.SSLCertVerificationError()) as tls:
            self.assertEqual(self.call()[0],502)
            self.assertEqual(tls.call_count,1)
            self.assertEqual(tls.call_args.kwargs['server_hostname'],HOST)
        self.assertTrue(self.tor.seen.empty())

    def test_new_alias_for_each_session(self):
        with mod.Reader('https://'+HOST) as other:
            self.assertNotEqual(other.alias,self.reader.alias)
            self.assertEqual(other.server_address[0],'127.0.0.1')
            self.assertEqual(other.socks_port,9050)
            self.assertEqual(self.call(headers={'Host':other.alias})[0],403)

if __name__=='__main__':
    unittest.main(verbosity=2)
