#!/usr/bin/python3 -I
"""Publish finalized native release artifacts without executing worker data."""
from datetime import datetime, timezone
import gzip
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import re
import shlex
import stat
import sys
import tarfile
import urllib.parse
import urllib.request

HERE = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location('release_downloads', HERE / 'release_downloads.py')
downloads = importlib.util.module_from_spec(spec)
spec.loader.exec_module(downloads)
require = downloads.require
TAG = re.compile(r'v1\.0\.(?:0|[1-9][0-9]*)')
SHA = re.compile(r'[0-9a-f]{40}')
RUN_ID = re.compile(r'[A-Za-z0-9_-]{1,64}')
MAX_JSON = 1024**2
MAX_FILE = 128 * 1024**2
MAX_EXPANDED = 256 * 1024**2
PARENT = 'robotgo-ovh-release-build'
CHILD = 'robotgo-ovh-module-artifacts'
MODULE = 'go.izoone.com/robotgo'
MODULE_ASSETS = downloads.MODULE_ASSETS


def json_data(raw):
    require(len(raw) <= MAX_JSON, 'oversized JSON')
    def unique(pairs):
        result = {}
        for key, value in pairs:
            require(key not in result, 'duplicate JSON key')
            result[key] = value
        return result
    def invalid(value):
        raise ValueError('non-finite JSON')
    return json.loads(raw, object_pairs_hook=unique, parse_constant=invalid)


def parameters(raw):
    require(isinstance(raw, str), 'missing child parameters')
    values = {}
    for item in shlex.split(raw):
        key, separator, value = item.partition('=')
        require(separator and key not in values, 'invalid or duplicate child parameter')
        values[key] = value
    return values


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, request, file, code, message, headers, new_url):
        return None


def dagu_session():
    base = 'http://127.0.0.1:8080/api/v1'
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect)
    password = (Path.home() / '.config/dagu/bootstrap-password').read_text().strip()
    request = urllib.request.Request(base + '/auth/login', data=json.dumps({
        'username': 'admin', 'password': password}).encode(),
        headers={'Content-Type': 'application/json'}, method='POST')
    with opener.open(request, timeout=20) as response:
        token = json_data(response.read(MAX_JSON + 1))['token']
    del password
    return base, opener, {'Authorization': 'Bearer ' + token}


def child_artifact(run, relative):
    root_name, root_id = os.environ.get('RELEASE_ROOT_NAME'), os.environ.get('RELEASE_ROOT_ID', '')
    # Dagu 2.21 leaves root context unresolved for a top-level run. Its current
    # DAG name and run ID still identify the fixed protected release parent.
    if root_name != PARENT:
        root_name = os.environ.get('RELEASE_PARENT_NAME', '')
        root_id = os.environ.get('RELEASE_PARENT_ID', '')
    require(root_name == PARENT and RUN_ID.fullmatch(root_id), 'missing publisher root identity')
    require(re.fullmatch(r'module-release/(?:source\.json|go-module\.(?:info|mod|zip)|release-notes\.md)', relative),
            'invalid artifact path')
    base, opener, headers = dagu_session()
    route = '/dag-runs/' + root_name + '/' + root_id + '/sub-dag-runs/' + run['dagRunId']
    with opener.open(urllib.request.Request(base + route, headers=headers), timeout=20) as response:
        details = json_data(response.read(MAX_JSON + 1))['dagRunDetails']
    require(details.get('name') == CHILD and details.get('dagRunId') == run['dagRunId']
            and details.get('rootDAGRunName') == root_name and details.get('rootDAGRunId') == root_id
            and details.get('status') == 4 and details.get('artifactsAvailable') is True,
            'child artifacts are not finalized for this publisher root')
    require(parameters(details.get('params')) == parameters(run.get('params')),
            'retained child parameters mismatch')
    url = base + route + '/artifacts/download?' + urllib.parse.urlencode({'path': relative})
    with opener.open(urllib.request.Request(url, headers=headers), timeout=60) as response:
        data = response.read(MAX_FILE + 1)
    require(0 < len(data) <= MAX_FILE, 'retained artifact exceeds bound')
    return data


APPROVALS = Path('/etc/entire-dagu/robotgo-release-approvals')
RELEASE_FILES = MODULE_ASSETS | {'release-notes.md'}
MATRIX = {
    'linux-native': ('linux', True), 'linux-purego': ('linux', False),
    'macos-native': ('darwin', True), 'macos-purego': ('darwin', False),
    'windows-native': ('windows', True), 'windows-purego': ('windows', False),
}
DIGEST = re.compile(r'[0-9a-f]{64}')
MAIN_CI = 'robotgo-ovh-ci'
OVH_RUN = re.compile(r'ed-[0-9a-f]{40}')
PUBLIC_DOWNLOADS = 'https://get.izoone.com/robotgo/'
PUBLIC_MODULE = 'https://go.izoone.com/proxy/go.izoone.com/robotgo/@v/'


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def protected_file(directory, name, limit):
    parent = os.open(directory, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        parent_stat = os.fstat(parent)
        require(parent_stat.st_uid == 0 and not parent_stat.st_mode & 0o022,
                'untrusted release approval directory')
        fd = os.open(name, os.O_RDONLY | os.O_NOFOLLOW, dir_fd=parent)
        with os.fdopen(fd, 'rb') as stream:
            info = os.fstat(stream.fileno())
            require(stat.S_ISREG(info.st_mode) and info.st_uid == 0 and info.st_nlink == 1
                    and not info.st_mode & 0o022 and 0 < info.st_size <= limit,
                    'untrusted release approval file')
            content = stream.read(limit + 1)
        require(len(content) == info.st_size, 'release approval file changed')
        return content
    finally:
        os.close(parent)


def evidence_files(data):
    expected = {'required-checks.json'}
    expected.update(f'release-evidence-{label}/{name}'
                    for label in MATRIX for name in ('evidence.json', 'test.log'))
    with gzip.GzipFile(fileobj=io.BytesIO(data)) as stream:
        content = stream.read(MAX_EXPANDED + 1)
    require(len(content) <= MAX_EXPANDED, 'release evidence expands beyond bound')
    paths = {}
    directories = {'.'} | {f'release-evidence-{label}' for label in MATRIX}
    max_entries = len(expected) + len(directories)
    with tarfile.open(fileobj=io.BytesIO(content), mode='r:') as bundle:
        for index, item in enumerate(bundle):
            name = item.name.removeprefix('./').removesuffix('/')
            require(index < max_entries, 'too many evidence entries')
            if item.isdir():
                require(name in directories, 'unexpected evidence directory')
                directories.remove(name)
                continue
            require(item.isfile() and name in expected and name not in paths
                    and 0 < item.size <= MAX_FILE, 'invalid or duplicate evidence entry')
            with bundle.extractfile(item) as member:
                paths[name] = member.read(item.size + 1)
            require(len(paths[name]) == item.size, 'truncated evidence entry')
    require(set(paths) == expected, 'missing release evidence')
    return paths


def verify_evidence(approval, data, names):
    github = approval['github']
    source = approval['source']
    require(sha256(data) == github['bundle_sha256'], 'unapproved evidence checksum')
    paths = evidence_files(data)
    checks = json_data(paths['required-checks.json'])
    require(checks['schema_version'] == '1' and checks['commit'] == source['commit'],
            'required checks target another source')
    rows = checks['checks']
    require(len(names) == 29 and len(rows) == len(names)
            and {row['name'] for row in rows} == names, 'release check coverage differs')
    for row in rows:
        require(row['provider'] == 'github-actions' and row['conclusion'] == 'success'
                and re.fullmatch(r'https://github\.com/marang/robotgo/actions/runs/[1-9][0-9]*/job/[1-9][0-9]*',
                                 row['url']), 'required release check did not pass')
    for label, (platform, cgo) in MATRIX.items():
        prefix = f'release-evidence-{label}/'
        row = json_data(paths[prefix + 'evidence.json'])
        require(row['schema_version'] == '1'
                and row['source'] == {'commit': source['commit'], 'tree': source['tree'],
                                      'ref': f"refs/heads/ci/entire/{source['commit']}"}
                and row['ci'] == {'provider': 'github-actions', 'run_id': github['run_id'],
                                  'run_attempt': github['attempt'], 'matrix': label}
                and row['runtime_diagnostics']['runtime']['goos'] == platform
                and row['runtime_diagnostics']['runtime']['cgo_enabled'] is cgo
                and row['toolchain']['go_version'] == source['go_version'],
                'release snapshot identity differs')
        require(row['test'] == {'command': 'go test -count=1 ./...', 'result': 'pass',
                                'log_file': 'test.log', 'log_sha256': sha256(paths[prefix + 'test.log'])},
                'release snapshot test output differs')


def verify_native_ci(approval):
    run_id = approval['ovh_run_id']
    commit = approval['source']['commit']
    base, opener, headers = dagu_session()
    route = f'/dag-runs/{MAIN_CI}/{run_id}'
    with opener.open(urllib.request.Request(base + route, headers=headers), timeout=20) as response:
        details = json_data(response.read(MAX_JSON + 1))['dagRunDetails']
    params = parameters(details['params'])
    require(details['name'] == MAIN_CI and details['dagRunId'] == run_id
            and details['status'] == 4 and details['artifactsAvailable'] is True
            and params.get('commit') == commit and params.get('ref') == 'refs/heads/main',
            'required native main CI did not pass')
    url = base + route + '/artifacts/download?path=source-evidence.json'
    with opener.open(urllib.request.Request(url, headers=headers), timeout=20) as response:
        evidence = json_data(response.read(MAX_JSON + 1))
    require(evidence['dagName'] == MAIN_CI and evidence['dagRunId'] == run_id
            and evidence['sourceSHA'] == evidence['sha'] == commit and evidence['ref'] == 'refs/heads/main',
            'native main CI source receipt differs')


def approved_release(tag, commit):
    require(TAG.fullmatch(tag) and SHA.fullmatch(commit), 'invalid release identity')
    approval = json_data(protected_file(APPROVALS, tag + '.json', MAX_JSON))
    source = approval['source']
    github = approval['github']
    require(approval['schema_version'] == 1 and source['tag'] == tag
            and source['commit'] == commit and SHA.fullmatch(source['tree'])
            and SHA.fullmatch(source['tag_object']) and source['tag_object'] != commit
            and re.fullmatch(r'go[0-9]+\.[0-9]+\.[0-9]+', source['go_version'])
            and type(github['attempt']) is int and github['attempt'] > 0
            and re.fullmatch(r'[1-9][0-9]*', github['run_id'])
            and DIGEST.fullmatch(github['bundle_sha256']) and OVH_RUN.fullmatch(approval['ovh_run_id']),
            'invalid exact release approval')
    require(set(approval['files']) == RELEASE_FILES
            and all(DIGEST.fullmatch(value) for value in approval['files'].values()),
            'invalid approved release file set')
    names = set((HERE / 'release-required-checks.txt').read_text().splitlines())
    verify_evidence(approval, protected_file(APPROVALS, tag + '.evidence.tar.gz', MAX_FILE), names)
    verify_native_ci(approval)
    return approval


def release_files(raw, approval, fetch=child_artifact):
    source = approval['source']
    tag, commit = source['tag'], source['commit']
    run = json_data(raw)
    require(run.get('name') == CHILD and run.get('status') == 'succeeded'
            and RUN_ID.fullmatch(run['dagRunId']), 'expected successful native release child')
    identity = parameters(run.get('params'))
    require(identity.pop('WEBHOOK_PAYLOAD', '') == '', 'unexpected child webhook payload')
    require(identity == {'tag': tag, 'commit': commit}, 'child parameters mismatch')
    require(json_data(fetch(run, 'module-release/source.json')) == source,
            'tagged source or toolchain differs from approval')

    files = {}
    for name in sorted(RELEASE_FILES):
        data = fetch(run, 'module-release/' + name)
        require(0 < len(data) <= MAX_FILE and sha256(data) == approval['files'][name],
                'module bytes differ from the independently approved build')
        files[name] = data
    require(json_data(files['go-module.info']) == {'Version': tag, 'Time': source['commit_time']},
            'module info differs from release identity')
    require(re.findall(rb'(?m)^module\s+([^\r\n]+)', files['go-module.mod']) == [MODULE.encode()],
            'module declaration differs')
    files['checksums.txt'] = ''.join(f'{sha256(files[name])}  {name}\n' for name in sorted(files)).encode()
    files['build-metadata.json'] = downloads.canonical({'source': source, 'github': approval['github'], 'ovh_run_id': approval['ovh_run_id']})
    return files


def verify_publication(approval, receipt):
    tag, commit = approval['source']['tag'], approval['source']['commit']
    require(receipt['status'] in ('published', 'already-published') and receipt['tag'] == tag
            and receipt['commit'] == commit and DIGEST.fullmatch(receipt['manifest_sha256']),
            'publication receipt differs')
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect)

    def download(url, limit):
        with opener.open(url, timeout=20) as response:
            data = response.read(limit + 1)
        require(0 < len(data) <= limit, 'public release readback exceeds bound')
        return data

    target = PUBLIC_DOWNLOADS + tag + '/'
    manifest = download(target + downloads.MANIFEST, MAX_JSON)
    require(sha256(manifest) == receipt['manifest_sha256'], 'public manifest digest differs')
    published = json_data(manifest)
    require(published['tag'] == tag and published['commit'] == commit, 'public source differs')
    for name, digest in approval['files'].items():
        require(published['files'][name]['sha256'] == digest, 'public file digest differs')
        if name in MODULE_ASSETS:
            ext = name.removeprefix('go-module.')
            require(sha256(download(PUBLIC_MODULE + tag + '.' + ext, MAX_FILE)) == digest,
                    'public module proxy differs')
    require(sha256(download(target + 'go-module.zip', MAX_FILE)) == approval['files']['go-module.zip'],
            'release download bytes differ')
    require(tag.encode() in download(PUBLIC_MODULE + 'list', MAX_JSON).splitlines(),
            'version missing from module catalog')
    return {**receipt, 'url': target, 'module': MODULE}


def main(argv=None):
    argv = sys.argv[1:] if argv is None else argv
    try:
        require(len(argv) == 3 and os.getuid() == 7047744 and sys.flags.isolated
                and os.environ.get('RELEASE_PARENT_NAME') == PARENT, 'protected release controller required')
        operation, tag, commit = argv
        require(operation in ('verify', 'publish', 'readback'), 'unsupported release operation')
        approval = approved_release(tag, commit)
        if operation == 'verify':
            print(json.dumps(approval['source'], sort_keys=True))
        elif operation == 'readback':
            print(json.dumps(verify_publication(approval, json_data(sys.stdin.buffer.read(MAX_JSON + 1))), sort_keys=True))
        else:
            files = release_files(sys.stdin.buffer.read(MAX_JSON + 1), approval)
            print(json.dumps(downloads.publish(files, tag, commit), sort_keys=True))
    except (OSError, ValueError, TypeError, KeyError, AttributeError, EOFError, tarfile.TarError, RuntimeError):
        print('RobotGo release approval or publication rejected', file=sys.stderr)
        return 1
    return 0


if __name__ == '__main__':
    sys.exit(main())
