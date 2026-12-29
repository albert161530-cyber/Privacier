"""Offline check of curl's actual default config and SOCKS hostname framing."""
import json
import os
from pathlib import Path
import re
import shutil
import socket
import struct
import subprocess
import tempfile
import threading
import unittest

root = Path(__file__).resolve().parents[1]


def exact(sock, size):
    data = bytearray()
    while len(data) < size:
        block = sock.recv(size-len(data))
        if not block:
            raise EOFError("short SOCKS handshake")
        data += block
    return bytes(data)


class CurlOnion(unittest.TestCase):
    def test_config_delegates_original_hostname(self):
        exe = str(Path(os.environ['SystemRoot'])/'System32'/'curl.exe') if os.name == 'nt' else shutil.which('curl')
        self.assertTrue(exe)
        source = (root/'engine/curl_session_windows.go').read_text('utf-8')
        config = json.loads(re.search(r'(?m)^const curlDefaults = (".*")$', source)[1])
        self.assertIn('socks5h://127.0.0.1:9050', config)
        host = 'sub.' + 'b' * 56 + '.onion'
        seen = []
        errors = []
        with socket.socket() as server, tempfile.TemporaryDirectory() as tmp:
            server.bind(('127.0.0.1', 0))
            server.listen(1)
            server.settimeout(5)
            def serve():
                try:
                    conn, _ = server.accept()
                    with conn:
                        conn.settimeout(5)
                        version, count = exact(conn, 2)
                        self.assertEqual(version, 5)
                        self.assertIn(0, exact(conn, count))
                        conn.sendall(b'\x05\x00')
                        self.assertEqual(exact(conn, 4), b'\x05\x01\x00\x03')
                        seen.append(exact(conn, exact(conn, 1)[0]).decode('ascii'))
                        self.assertEqual(struct.unpack('!H', exact(conn, 2))[0], 8080)
                        conn.sendall(b'\x05\x00\x00\x01\x7f\x00\x00\x01\x00\x00')
                        data = b''
                        while b'\r\n\r\n' not in data:
                            data += exact(conn, 1)
                            self.assertLess(len(data), 16384)
                        self.assertIn(b'GET /news?q=1 HTTP/1.1', data)
                        self.assertIn(('Host: '+host+':8080').encode(), data)
                        conn.sendall(b'HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nOK')
                except Exception as err:
                    errors.append(repr(err))
            env = {k:v for k,v in os.environ.items() if not k.lower().endswith('proxy')}
            for key in ('CURL_HOME', 'HOME', 'USERPROFILE', 'XDG_CONFIG_HOME', 'APPDATA'):
                env.pop(key, None)
            # Exercise the same fallback directory as the Windows helper.
            env['USERPROFILE' if os.name == 'nt' else 'HOME'] = tmp
            if os.name == 'nt':
                env['APPDATA'] = str(Path(tmp)/'Roaming')
            # Only replace the listening port. curl receives no proxy option.
            config = config.replace(':9050', ':'+str(server.getsockname()[1]))
            (Path(tmp)/'.curlrc').write_bytes(('# Privacier-DNS-'+'a'*32+'\r\n'+config).encode())
            worker = threading.Thread(target=serve, daemon=True)
            worker.start()
            result = subprocess.run([exe,'http://'+host+':8080/news?q=1'],env=env,cwd=tmp,
                                    stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=8)
            worker.join(6)
            self.assertEqual(result.returncode, 0, (result.stderr, errors))
            self.assertEqual(errors, [])
            self.assertEqual(seen, [host])
            self.assertEqual(result.stdout, b'OK')

    def test_windows_device_policy(self):
        source = (root/'engine/paths_windows.go').read_text('utf-8')
        pattern = re.compile(json.loads(re.search(r'var reservedDevice = regexp.MustCompile\((".+")\)', source)[1]))
        for part in ['CON.txt','aUx.txt','CON .log','prn.ini','LPT².html','COM¹','CoNin$.log','NUL','COM9.tmp','lpt3.exe']:
            self.assertTrue(pattern.fullmatch(part.partition('.')[0].strip()), part)
        for part in ['console','auxiliary','null','content','com10','lpt11']:
            self.assertFalse(pattern.fullmatch(part), part)

    def test_profile_programs(self):
        source = (root/'desktop/UdpPrograms.cs').read_text('utf-8')
        rows = re.findall(r'new\("([^"]+)","([^"]+)","([^"]+\.exe)"', source)
        for profile, count, samples in (
            ('game', 10, {'steam.exe', 'cs2.exe', 'dota2.exe'}),
            ('music', 7, {'spotify.exe', 'applemusic.exe', 'tidal.exe'}),
            ('stream', 10, {'netflix.exe', 'vlc.exe', 'obs64.exe'}),
        ):
            files = [exe.lower() for group, _, exe in rows if group == profile]
            self.assertEqual(len(files), count)
            self.assertEqual(len(set(files)), count)
            self.assertTrue(samples.issubset(files))


if __name__ == '__main__':
    unittest.main()
