"""Offline integration checks. No accounts, global settings or Tor access."""
import http.client
import json
import os
from pathlib import Path
import queue
import subprocess
import sys
import tempfile
import threading
import unittest
import zipfile
import io

HOST = "a"*56 + ".onion"
WORKER = Path(__file__).resolve().parents[1] / "onionshare" / "worker.py"

class LocalSession(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.folder = Path(tmp.name)
        self.home = self.folder / "index.html"
        self.home.write_bytes(b"<h1>Hello Privacier</h1>")
        self.events = queue.Queue()

    def expect(self, kind):
        for _ in range(20):
            msg = self.events.get(timeout=15)
            self.assertNotEqual(msg["kind"], "error", msg)
            if msg["kind"] == kind:
                return msg
        self.fail(kind)

    def send(self, **msg):
        self.proc.stdin.write(json.dumps(msg).encode()+b"\n")
        self.proc.stdin.flush()

    def launch(self, mode, paths=(), **opts):
        proc = self.proc = subprocess.Popen([sys.executable,"-I","-B","-u",str(WORKER)],
                                            stdin=subprocess.PIPE,stdout=subprocess.PIPE)
        def read():
            for line in proc.stdout:
                self.events.put(json.loads(line))
        reader = threading.Thread(target=read, daemon=True)
        reader.start()
        def cleanup():
            proc.stdin.close()
            try:
                proc.wait(timeout=6)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()
                raise
            finally:
                reader.join(1)
                proc.stdout.close()
        self.addCleanup(cleanup)
        self.send(mode=mode, paths=list(map(str,paths)), **opts)
        if opts.get("invalid"):
            self.assertEqual(self.events.get(timeout=15)["kind"], "error")
            return
        self.port = self.expect("bound")["port"]
        self.send(host=HOST)
        self.expect("ready")

    def request(self, path="/", status=200, host=HOST, body=None, headers=None):
        client = http.client.HTTPConnection("127.0.0.1", self.port, timeout=5)
        try:
            client.request("POST" if body else "GET",path,body=body,headers={"Host":host,**(headers or {})})
            res = client.getresponse()
            data = res.read()
            self.assertEqual(res.status,status)
            return data,res
        finally:
            client.close()

    def test_send_once(self):
        self.launch("share",[self.home])
        self.assertIn(b"index.html",self.request()[0])
        self.assertEqual(self.request("/download")[0],self.home.read_bytes())
        self.expect("complete")

    def test_folder(self):
        (self.folder/"doc.txt").write_text("test")
        self.launch("share",[self.folder],keep=True)
        for _ in range(2):
            data,_ = self.request("/download")
            with zipfile.ZipFile(io.BytesIO(data)) as z:
                self.assertEqual(z.read("doc.txt"),b"test")

    def test_receive(self):
        self.launch("receive",[self.folder],limit=1)
        self.request()
        body=b'--split\r\nContent-Disposition: form-data; name="file[]"; filename="hello.txt"\r\nContent-Type: text/plain\r\n\r\nPrivacier\r\n--split--\r\n'
        headers={"Content-Type":"multipart/form-data; boundary=split"}
        self.request("/upload",302,body=body,headers=headers)
        self.expect("received")
        self.assertEqual(next(self.folder.rglob("hello.txt")).read_bytes(),b"Privacier")
        self.request("/upload",413,body=b"x",headers={**headers,"Content-Length":"1048577"})

    def test_site(self):
        self.launch("website",[self.folder])
        self.request(host="localhost",status=403)
        self.request(headers={"Origin":"http://other.invalid"},status=403)
        body,response = self.request()
        self.assertEqual(body,self.home.read_bytes())
        self.assertIn("default-src",response.getheader("Content-Security-Policy"))

    def test_hidden(self):
        (self.folder/".env").write_text("hidden")
        self.launch("website",[self.folder],invalid=True)

    def test_chat(self):
        self.launch("chat")
        data,response = self.request()
        cookie = response.getheader("Set-Cookie").split(";")[0]
        headers = {"Cookie":cookie, "Content-Type":"text/plain"}
        url = "/socket.io/?transport=polling&EIO=4"
        conn = self.request(url,headers=headers)[0]
        url += "&sid="+json.loads(conn[1:])["sid"]
        self.request(url,body=b"40/chat,",headers=headers)
        self.assertIn(b"40/chat,",self.request(url,headers=headers)[0])
        self.assertIn("has joined",self.expect("message")["text"])
        self.request(url,body=b'42/chat,["text",{"msg":"from remote"}]',headers=headers)
        self.assertIn("from remote",self.expect("message")["text"])
        self.send(text="from desktop")
        self.assertIn("from desktop",self.expect("message")["text"])
        self.assertIn(b"from desktop",self.request(url,headers=headers)[0])

if __name__ == "__main__":
    unittest.main(verbosity=2)
