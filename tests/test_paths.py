"""Offline tests for the package builder and OnionShare's upload boundary."""
from pathlib import Path
import importlib.util
from contextlib import closing
import io
import os
import tempfile
import unittest
import zipfile

ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location('builder', ROOT/'onionshare'/'package.py')
builder = importlib.util.module_from_spec(spec)
spec.loader.exec_module(builder)
policy = builder.policy

class PathTests(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.base = Path(folder.name)
        self.out = self.base/'target'
        self.out.mkdir()

    def test_web(self):
        for path in ['/', '/index.html', '/mi carpeta/imagen.png', '/guía/']:
            policy.web_name(path)
        for path in ['','//x', '/.git/config', '/a/../b','/%2e%2e/a', '/sub//file',
                     '/abc:stream', '/windows\\file', '/NUL.txt', '/d./', '/d /', '/short~1.txt']:
            with self.subTest(path=path), self.assertRaises(ValueError):
                policy.web_name(path)

    def test_names(self):
        for name in ['file.txt', 'Fotos 2026', 'foto número 2.png', '资料.zip']:
            self.assertEqual(policy.leaf(name), name)
        for name in ['..', 'x/y', 'x\\z', 'C:drive', 'COM¹.txt','x:.txt','NUL.exe','cOnOut$',
                     'file.\x00', 'file. ', 'dir.', 'LPT2 ', 'CON .png', 'a／b','%2f', '.secrets']:
            with self.subTest(name=name), self.assertRaises(ValueError):
                policy.leaf(name)

    def test_changed_selection(self):
        checked = policy.local_selection(self.out)
        self.out.rename(self.base/'saved')
        self.out.mkdir()
        with self.assertRaises(ValueError):
            policy.refresh(self.out, checked)

    def test_reject_links(self):
        private = self.base/'outside'
        private.mkdir()
        link = self.out/'other'
        try:
            link.symlink_to(private, target_is_directory=True)
        except OSError as exc:
            if os.name != 'nt' or getattr(exc, 'winerror', None) != 1314:
                self.skipTest(str(exc))
            # A standard Windows account can still exercise the reparse-point
            # checks on NTFS using a directory junction inside this fixture.
            try:
                from _winapi import CreateJunction
                CreateJunction(str(private), str(link))
            except (ImportError, OSError) as fallback:
                self.skipTest(f'{exc}. Junction unavailable: {fallback}')
            self.addCleanup(link.rmdir)
            self.assertTrue(link.samefile(private))
        with self.assertRaises(ValueError):
            policy.tree(self.out)
        with self.assertRaises(ValueError):
            builder.copy_member(self.out, 'other/file.txt', io.BytesIO(b'ignored'))
        self.assertFalse(list(private.iterdir()))

    def test_hard_link(self):
        orig = self.base/'outside'
        orig.write_bytes(b'original')
        try:
            os.link(orig, self.out/'file')
        except OSError as exc:
            self.skipTest(str(exc))
        with self.assertRaises(ValueError):
            policy.tree(self.out)

    def raw_zip(self, member, local_only=False):
        # writestr('dir\\x', ...) would store 'dir/x' on Windows. Use a
        # same-length marker for the local header and central directory so
        # that we control the exact bytes without changing any ZIP offsets.
        raw = member.encode('ascii')
        marker = b'Z' * len(raw)
        archive = io.BytesIO()
        with zipfile.ZipFile(archive, 'w') as z:
            z.writestr('first/valid.txt', b'first')
            z.writestr(marker.decode('ascii'), b'ignored')
        data = archive.getvalue()
        self.assertEqual(data.count(marker), 2)
        data = data.replace(marker, raw, 1 if local_only else 2)
        archive = io.BytesIO(data)
        with zipfile.ZipFile(archive) as z:
            expected = marker.decode('ascii') if local_only else member
            self.assertEqual(z.infolist()[-1].orig_filename, expected)
        return archive

    def assert_zip_rejected(self, archive, wheel=False):
        with self.assertRaises(ValueError):
            builder.unpack_zip(archive, self.out, wheel=wheel)
        self.assertEqual(list(self.out.iterdir()), [])

    def test_zip(self):
        for member in ['../file', 'folder/name.', 'x:a', 'dir\\x', '/file', 'a/../file',
                       'con.txt', 'dir\\', 'dir/aux.txt', 'x\x00.txt', 'nested//file']:
            with self.subTest(member=member):
                self.assert_zip_rejected(self.raw_zip(member))
        archive = io.BytesIO()
        with zipfile.ZipFile(archive, 'w') as z:
            z.writestr('normal/data.bin', b'OK')
            z.writestr('dir/x', b'slash')
        builder.unpack_zip(archive, self.out)
        self.assertEqual((self.out/'normal'/'data.bin').read_bytes(), b'OK')
        self.assertEqual((self.out/'dir'/'x').read_bytes(), b'slash')
        with self.assertRaises(FileExistsError):
            builder.unpack_zip(archive, self.out)

    def test_zip_local_header(self):
        self.assert_zip_rejected(self.raw_zip('dir\\x', local_only=True))

    def test_zip_collisions(self):
        for pair in [('file', 'FILE'), ('dir', 'Dir/x'), ('dir/x', 'DIR'), ('dir/', 'DIR')]:
            with self.subTest(pair=pair):
                archive = io.BytesIO()
                with zipfile.ZipFile(archive, 'w') as z:
                    z.writestr('first/valid.txt', b'first')
                    for name in pair:
                        z.writestr(name, b'')
                self.assert_zip_rejected(archive)

    def test_zip_wheel(self):
        self.assert_zip_rejected(self.raw_zip('pkg/tests/dir\\x'), wheel=True)
        archive = io.BytesIO()
        with zipfile.ZipFile(archive, 'w') as z:
            z.writestr('pkg/', b'')
            z.writestr('pkg/module.py', b'OK')
            z.writestr('pkg/tests/test.py', b'ignored')
        builder.unpack_zip(archive, self.out, wheel=True)
        self.assertEqual((self.out/'pkg'/'module.py').read_bytes(), b'OK')
        self.assertFalse((self.out/'pkg'/'tests').exists())

    def test_zip_links(self):
        archive = io.BytesIO()
        with zipfile.ZipFile(archive, 'w') as z:
            z.writestr('first/valid.txt', b'first')
            item = zipfile.ZipInfo('shortcut')
            item.create_system = 3
            item.external_attr = 0o120777 << 16
            z.writestr(item, 'other')
        self.assert_zip_rejected(archive)

    def test_zip_reparse(self):
        archive = io.BytesIO()
        with zipfile.ZipFile(archive, 'w') as z:
            z.writestr('first/valid.txt', b'first')
            item = zipfile.ZipInfo('junction/')
            item.create_system = 0
            item.external_attr = 0x410  # FILE_ATTRIBUTE_REPARSE_POINT | DIRECTORY
            z.writestr(item, b'')
        self.assert_zip_rejected(archive)

    def test_upload_stream(self):
        # Use Waitress' on-disk and in-memory body implementations.
        from waitress.buffers import OverflowableBuffer
        for name, ok in [('file.txt', True), ('folder/file.txt', False),
                         ('COM1.zip', False), ('file:stream', False), ('a%2fb', False)]:
            body = (b'--part\r\nContent-Disposition: form-data; name="file[]"; filename="' +
                    name.encode() + b'"\r\nContent-Type: application/octet-stream\r\n\r\n' +
                    b'a' * 135000 + b'\r\n--part--\r\n')
            for threshold in (500, 500000):
                buf = OverflowableBuffer(threshold)
                self.addCleanup(buf.close)
                buf.append(body)
                stream = buf.getfile()
                environ = {'CONTENT_TYPE':'multipart/form-data; boundary=part','wsgi.input':stream}
                if ok:
                    policy.check_multipart(environ)
                else:
                    with self.assertRaises(ValueError):
                        policy.check_multipart(environ)
                self.assertEqual(stream.read(), body)

    def test_receive_request(self):
        # Use the installed request class without starting any server.
        from types import SimpleNamespace
        from queue import Queue
        from werkzeug.test import EnvironBuilder
        import importlib.metadata
        import runpy
        package = importlib.metadata.distribution("onionshare-cli")
        source = package.locate_file("onionshare_cli/web/receive_mode.py")
        request_class = runpy.run_path(str(source))['ReceiveModeRequest']
        app = SimpleNamespace(request_class=request_class)
        policy.protect_receiver(app, self.out, policy.local_selection(self.out))
        common = SimpleNamespace(log=lambda *a: None, human_readable_filesize=str, verbose=False)
        web = SimpleNamespace(common=common, stop_q=Queue(), add_request=lambda *a: None,
            REQUEST_STARTED=1, REQUEST_PROGRESS=2, REQUEST_UPLOAD_FINISHED=3, REQUEST_UPLOAD_CANCELED=4,
            settings=SimpleNamespace(get=lambda *a: 0),
            receive_mode=SimpleNamespace(can_upload=True, cur_history_id=0, uploads_in_progress=[],
                                         add_upload_size=lambda *a: None))
        with closing(EnvironBuilder(path='/upload', method='POST', data={'file[]': (io.BytesIO(b'contents'), 'photo.txt')})) as e:
            env = e.get_environ()
            env.update(web=web, stop_q=web.stop_q)
            policy.check_multipart(env)
            r = app.request_class(env)
            self.assertEqual(r.files['file[]'].filename, 'photo.txt')
            r.close()
            self.assertEqual(Path(r.receive_mode_dir).parent, self.out)
            self.assertEqual((Path(r.receive_mode_dir)/'photo.txt').read_bytes(), b'contents')

if __name__ == '__main__':
    unittest.main(verbosity=2)
