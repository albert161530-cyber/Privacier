"""Filesystem policy shared by the isolated OnionShare worker and its packager."""
import os
from pathlib import Path
import re
import stat
import tempfile
import time
import unicodedata

_DEVICE = re.compile(r"(?:con|prn|aux|nul|conin\$|conout\$|(?:com|lpt)[0-9])", re.I)
_ALIAS = re.compile(r"~[0-9]+(?:\.|$)")
_ESCAPE = re.compile(r"%[0-9a-f]{2}", re.I)

def leaf(value, public=True):
    """Check both the exact component and its Unicode compatibility spelling."""
    for v in (value, unicodedata.normalize("NFKC", value)):
        if (not v or len(v) > 255 or v.rstrip(". ") != v or
                any(c in '\\/:*?"<>|' or ord(c) < 32 or ord(c) == 127 for c in v) or
                (public and (v.startswith(".") or _ESCAPE.search(v))) or
                _ALIAS.search(v) or _DEVICE.fullmatch(v.split(".", 1)[0].rstrip(" "))):
            raise ValueError("invalid path component")
    return value

def archive_name(name):
    if len(name) > 4096:
        raise ValueError("long archive path")
    return tuple(leaf(s, False) for s in name.split("/"))

def web_name(path):
    # The WSGI server has already decoded the URL. Never unquote it again.
    if not path.startswith("/") or "//" in path or len(path) > 4096:
        raise ValueError("invalid URL path")
    if path != "/":
        for part in path[1:].removesuffix("/").split("/"):
            leaf(part)

def inspect_entry(p, public=False):
    st = p.lstat()
    flags = getattr(st, "st_file_attributes", 0)
    if (flags & stat.FILE_ATTRIBUTE_REPARSE_POINT or
            not (stat.S_ISDIR(st.st_mode) or stat.S_ISREG(st.st_mode)) or
            (stat.S_ISREG(st.st_mode) and st.st_nlink != 1)):
        raise ValueError("linked or special entry")
    if public:
        leaf(p.name)
        if flags & (stat.FILE_ATTRIBUTE_HIDDEN | stat.FILE_ATTRIBUTE_SYSTEM):
            raise ValueError("private entry")
    return st

def local_selection(p):
    if not p.is_absolute() or not p.name or ".." in p.parts or p.anchor.startswith(("\\\\", "//")):
        raise ValueError("local selection required")
    for parent in reversed(p.parents):
        inspect_entry(parent)
    return inspect_entry(p)

def refresh(p, original):
    if not os.path.samestat(original, local_selection(p)):
        raise ValueError("changed selection")

def tree(p):
    st = inspect_entry(p, True)
    if stat.S_ISDIR(st.st_mode):
        for child in p.iterdir():
            tree(child)

def check_multipart(environ):
    """Preflight part names on Waitress' buffered stream before Flask opens files.

    Use the same decoder as the bundled Werkzeug. Discard body events and rewind
    for OnionShare, preserving its quotas and avoiding a second file copy.
    """
    from werkzeug.http import parse_options_header
    from werkzeug.sansio.multipart import MultipartDecoder, File, NeedData, Epilogue
    from werkzeug.exceptions import RequestEntityTooLarge
    content_type, opts = parse_options_header(environ.get("CONTENT_TYPE", ""))
    if content_type.lower() != "multipart/form-data":
        return
    boundary = opts.get("boundary", "").encode("ascii")
    if not 1 <= len(boundary) <= 200:
        raise ValueError("invalid multipart boundary")
    parser = MultipartDecoder(boundary, max_form_memory_size=2**21, max_parts=1000)
    stream = environ["wsgi.input"]
    if not stream.seekable() or stream.tell() != 0:
        raise ValueError("unbuffered upload")
    try:
        while True:
            block = stream.read(65536)
            parser.receive_data(block or None)
            while True:
                event = parser.next_event()
                if isinstance(event, Epilogue):
                    return
                if isinstance(event, NeedData):
                    break
                if isinstance(event, File) and event.filename:
                    leaf(event.filename)
            if not block:
                raise ValueError("incomplete upload")
    except RequestEntityTooLarge as err:
        raise ValueError("multipart limit") from err
    finally:
        stream.seek(0)

def protect_receiver(app, destination, original):
    # Keep OnionShare's own upload checks, name sanitization and progress logic.
    # Avoid predictable date directories that could already contain junctions.
    class LocalRequest(app.request_class):
        def _create_receive_directory(self):
            if self.receive_mode_dir is not None:
                return
            refresh(destination, original)
            self.receive_mode_dir = tempfile.mkdtemp(
                prefix=time.strftime("Privacier-%Y%m%d-%H%M%S-"), dir=destination)
            inspect_entry(Path(self.receive_mode_dir))

        def _get_file_stream(self, total_content_length, content_type, filename=None, content_length=None):
            if filename:
                leaf(filename)
            return super()._get_file_stream(total_content_length, content_type, filename, content_length)

        def _unique_filename(self, filename):
            name = leaf(super()._unique_filename(filename))
            folder = Path(self.receive_mode_dir)
            if folder.parent != destination:
                raise ValueError("unexpected destination")
            refresh(destination, original)
            inspect_entry(folder)
            if os.path.lexists(folder / name) or os.path.lexists(folder / (name + ".part")):
                raise ValueError("unexpected file")
            return name
    app.request_class = LocalRequest
