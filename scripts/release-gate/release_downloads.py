"""Create immutable static release trees; catalogs are repairable derived data."""
import ctypes
import fcntl
import hashlib
import html
import json
import os
from pathlib import Path
import re
import secrets
import stat

PUBLIC_ROOT = Path('/srv/www/automation.izoone.com/releases/robotgo')
MODULE_ASSETS = {'go-module.info', 'go-module.mod', 'go-module.zip'}
MANIFEST = 'publication-manifest.json'
TAG = r'v(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)'
ASSET = r'[A-Za-z0-9][A-Za-z0-9._-]{0,127}'
MAX_FILE, MAX_TOTAL, MAX_METADATA = 128 * 1024**2, 1024**3, 16 * 1024**2
DIR_FLAGS = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
PUBLICATION_KIND = 'native-ovh-build'


def require(condition, message):
    if not condition:
        raise ValueError(message)


def canonical(value):
    return (json.dumps(value, sort_keys=True, separators=(',', ':')) + '\n').encode()


def name_ok(name):
    return (isinstance(name, str) and re.fullmatch(ASSET, name) and '..' not in name
            and name not in (MANIFEST, 'versions.json', 'index.html', 'go-module-versions.txt'))


def record(files, tag, commit, kind):
    require(isinstance(tag, str) and re.fullmatch(TAG, tag) and isinstance(commit, str)
            and re.fullmatch('[0-9a-f]{40}', commit) and kind == PUBLICATION_KIND, 'invalid release identity')
    require(type(files) is dict and 1 <= len(files) <= 32, 'invalid release file count')
    require(all(name_ok(n) and type(v) is bytes and 0 < len(v) <= MAX_FILE for n, v in files.items())
            and sum(map(len, files.values())) <= MAX_TOTAL, 'invalid release files or size')
    require(not MODULE_ASSETS.intersection(files) or MODULE_ASSETS <= set(files),
            'partial module artifact set')
    provider = 'entire://aws-eu-central-1.entire.io/et/marang/robotgo'
    return {'kind': kind, 'commit': commit, 'provenance': {'origin': provider},
            'files': {n: {'size': len(v), 'sha256': hashlib.sha256(v).hexdigest()} for n, v in files.items()}}


def check(fd, owner, mode, directory=False):
    info = os.fstat(fd)
    require((stat.S_ISDIR(info.st_mode) if directory else stat.S_ISREG(info.st_mode))
            and info.st_uid == owner and stat.S_IMODE(info.st_mode) == mode
            and (directory or info.st_nlink == 1), 'unsafe publication ownership, mode or link')
    return info


def root_fd(path, owner):
    path = Path(path)
    require(path.is_absolute() and '..' not in path.parts, 'public root must be absolute')
    fd = os.open('/', DIR_FLAGS)
    root_owner = os.fstat(fd).st_uid  # Rootless namespaces can map filesystem root to another UID.
    try:
        for part in path.parts[1:]:
            child = os.open(part, DIR_FLAGS, dir_fd=fd)
            os.close(fd)
            fd = child
            info = os.fstat(fd)
            require(info.st_uid in (root_owner, owner) and (not info.st_mode & 0o022 or
                    info.st_uid == root_owner and info.st_mode & stat.S_ISVTX), 'unsafe public ancestor')
        check(fd, owner, 0o755, True)
        return fd
    except BaseException:
        os.close(fd)
        raise


def read(parent, name, owner, limit=MAX_FILE, raw=False):
    fd = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=parent)
    with os.fdopen(fd, 'rb') as stream:
        info = check(stream.fileno(), owner, 0o644)
        require(info.st_size <= limit, 'published file exceeds limit')
        if raw:
            value = stream.read(limit + 1)
            require(len(value) == info.st_size, 'published file changed during read')
            return value
        digest, size = hashlib.sha256(), 0
        for chunk in iter(lambda: stream.read(65536), b''):
            size += len(chunk)
            require(size <= limit, 'published file exceeds limit')
            digest.update(chunk)
        require(size == info.st_size, 'published file changed during read')
        return {'size': size, 'sha256': digest.hexdigest()}


def write(parent, name, data, owner):
    fd = os.open(name, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600, dir_fd=parent)
    with os.fdopen(fd, 'wb') as stream:
        os.fchmod(stream.fileno(), 0o644)
        check(stream.fileno(), owner, 0o644)
        stream.write(data)
        stream.flush()
        os.fsync(stream.fileno())


def tree(parent, tag, owner):
    fd = os.open(tag, DIR_FLAGS, dir_fd=parent)
    try:
        check(fd, owner, 0o755, True)
        raw = read(fd, MANIFEST, owner, MAX_METADATA, True)
        document = json.loads(raw)
        require(type(document) is dict and set(document) == {'schema', 'tag', 'kind', 'commit', 'files', 'provenance'}
                and type(document['schema']) is int and document['schema'] == 1 and document['tag'] == tag,
                'invalid publication manifest')
        files = document['files']
        require(type(files) is dict and 1 <= len(files) <= 32 and all(name_ok(n) and type(v) is dict
                and set(v) == {'size', 'sha256'} and type(v['size']) is int and 0 < v['size'] <= MAX_FILE
                and isinstance(v['sha256'], str) and re.fullmatch('[0-9a-f]{64}', v['sha256'])
                for n, v in files.items()) and sum(v['size'] for v in files.values()) <= MAX_TOTAL,
                'invalid manifest files')
        actual = {n: read(fd, n, owner) for n in files}
        require(set(os.listdir(fd)) == set(files) | {MANIFEST} and actual == files,
                'published tree differs from manifest')
        identity = record({n: b'x' for n in files}, tag, document['commit'], document['kind'])
        require(document['provenance'] == identity['provenance'] and canonical(document) == raw,
                'invalid manifest provenance or encoding')
        return {k: document[k] for k in ('kind', 'commit', 'files', 'provenance')}
    finally:
        os.close(fd)


def replace_catalog(parent, name, data, owner):
    try:
        if read(parent, name, owner, MAX_METADATA, True) == data:
            return False
    except FileNotFoundError:
        pass
    temporary = '.catalog-' + secrets.token_hex(8)
    write(parent, temporary, data, owner)
    try:
        os.replace(temporary, name, src_dir_fd=parent, dst_dir_fd=parent)
        os.fsync(parent)
    finally:
        try:
            os.unlink(temporary, dir_fd=parent)
        except FileNotFoundError:
            pass
    return True


def rename_new(parent, source, destination):
    library = ctypes.CDLL(None, use_errno=True)
    function = library.renameat2
    function.argtypes = (ctypes.c_int, ctypes.c_char_p, ctypes.c_int, ctypes.c_char_p, ctypes.c_uint)
    if function(parent, source.encode(), parent, destination.encode(), 1):
        code = ctypes.get_errno()
        raise OSError(code, os.strerror(code), destination)


def index(registry):
    rows = []
    for tag in sorted(registry, key=lambda v: tuple(map(int, v[1:].split('.'))), reverse=True):
        links = ''.join('<li><a href="' + tag + '/' + name + '">' + html.escape(name) + '</a></li>'
                        for name in sorted(registry[tag]['files']))
        rows.append('<section><h2>' + tag + '</h2><p>' + registry[tag]['kind'] + '</p><ul>' + links + '</ul></section>')
    return ('<!doctype html><html lang="en"><meta charset="utf-8"><title>robotgo releases</title>'
            '<h1>robotgo releases</h1>' + ''.join(rows) + '</html>\n').encode()


def publish(files, tag, commit, *, public_root=PUBLIC_ROOT, kind='native-ovh-build', owner_uid=7047744):
    files = files.copy() if type(files) is dict else files
    expected = record(files, tag, commit, kind)
    require(type(owner_uid) is int and os.geteuid() == owner_uid, 'fixed publication owner required')
    manifest = canonical({'schema': 1, 'tag': tag, **expected})
    parent = root_fd(public_root, owner_uid)
    stage = None
    try:
        fcntl.flock(parent, fcntl.LOCK_EX)
        registry = {}
        for name in os.listdir(parent):
            if re.fullmatch(TAG, name):
                registry[name] = tree(parent, name, owner_uid)
            elif name in ('versions.json', 'index.html', 'go-module-versions.txt'):
                read(parent, name, owner_uid, MAX_METADATA, True)
            elif re.fullmatch(r'\.pending-' + TAG + '-[0-9a-f]{16}', name):
                fd = os.open(name, DIR_FLAGS, dir_fd=parent)
                try:
                    require(os.fstat(fd).st_uid == owner_uid and stat.S_IMODE(os.fstat(fd).st_mode) in (0o700, 0o755), 'unsafe staging directory')
                finally:
                    os.close(fd)
            elif re.fullmatch(r'\.catalog-[0-9a-f]{16}', name):
                fd = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=parent)
                try:
                    info = os.fstat(fd)
                    require(stat.S_ISREG(info.st_mode) and info.st_uid == owner_uid
                            and stat.S_IMODE(info.st_mode) in (0o600, 0o644)
                            and info.st_nlink == 1 and info.st_size <= MAX_METADATA,
                            'unsafe staging catalog')
                    os.unlink(name, dir_fd=parent)
                finally:
                    os.close(fd)
            else:
                raise ValueError('unexpected public root entry')
        existed = tag in registry
        require(not existed or registry[tag] == expected, 'immutable release conflicts with existing tag')
        if not existed:
            candidate = '.pending-' + tag + '-' + secrets.token_hex(8)
            os.mkdir(candidate, 0o700, dir_fd=parent)
            stage = candidate
            fd = os.open(stage, DIR_FLAGS, dir_fd=parent)
            try:
                for name, data in {**files, MANIFEST: manifest}.items():
                    write(fd, name, data, owner_uid)
                os.fchmod(fd, 0o755)
                os.fsync(fd)
                rename_new(parent, stage, tag)
                stage = None
                os.fsync(parent)
            finally:
                os.close(fd)
            registry[tag] = expected
        repaired = replace_catalog(parent, 'versions.json', canonical(registry), owner_uid)
        repaired |= replace_catalog(parent, 'index.html', index(registry), owner_uid)
        module_versions = ''.join(tag + '\n' for tag in sorted(registry,
            key=lambda value: tuple(map(int, value[1:].split('.'))))
            if registry[tag]['kind'] == 'native-ovh-build' and MODULE_ASSETS <= set(registry[tag]['files']))
        repaired |= replace_catalog(parent, 'go-module-versions.txt', module_versions.encode(), owner_uid)
        return {'status': 'already-published' if existed else 'published', 'tag': tag, 'commit': commit,
                'kind': kind, 'files': len(files), 'manifest_sha256': hashlib.sha256(manifest).hexdigest(),
                'catalog_repaired': existed and repaired}
    finally:
        if stage is not None:
            fd = os.open(stage, DIR_FLAGS, dir_fd=parent)
            try:
                for name in os.listdir(fd):
                    os.unlink(name, dir_fd=fd)
            finally:
                os.close(fd)
            os.rmdir(stage, dir_fd=parent)
        os.close(parent)
