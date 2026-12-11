from copy import deepcopy
import io
import json
import os
from pathlib import Path
import tarfile
import tempfile
import unittest

import release_controller as release


TAG = 'v1.0.4'
COMMIT = 'a' * 40
TREE = 'b' * 40
NAMES = set((Path(__file__).resolve().parents[2] / '.github/release-required-checks.txt').read_text().splitlines())


def encode(value):
    return json.dumps(value).encode()


def evidence(approval, update=lambda files: None):
    github = approval['github']
    checks = [{'name': name, 'provider': 'github-actions', 'conclusion': 'success',
               'url': 'https://github.com/marang/robotgo/actions/runs/9/job/11'} for name in sorted(NAMES)]
    files = {'required-checks.json': encode({'schema_version': '1', 'commit': COMMIT, 'checks': checks})}
    for label, (platform, cgo) in release.MATRIX.items():
        prefix = f'release-evidence-{label}/'
        log = b'ok  go.izoone.com/robotgo'
        files[prefix + 'test.log'] = log
        files[prefix + 'evidence.json'] = encode({
            'schema_version': '1',
            'source': {'commit': COMMIT, 'tree': TREE, 'ref': f'refs/heads/ci/entire/{COMMIT}'},
            'ci': {'provider': 'github-actions', 'run_id': github['run_id'],
                   'run_attempt': github['attempt'], 'matrix': label},
            'runtime_diagnostics': {'runtime': {'goos': platform, 'cgo_enabled': cgo}},
            'toolchain': {'go_version': 'go1.27.5'},
            'test': {'command': 'go test -count=1 ./...', 'result': 'pass',
                     'log_file': 'test.log', 'log_sha256': release.sha256(log)},
        })
    update(files)
    output = io.BytesIO()
    with tarfile.open(fileobj=output, mode='w:gz') as bundle:
        for name in ['.', *[f'./release-evidence-{label}' for label in release.MATRIX]]:
            directory = tarfile.TarInfo(name)
            directory.type = tarfile.DIRTYPE
            bundle.addfile(directory)
        for name, content in files.items():
            entry = tarfile.TarInfo('./' + name)
            entry.size = len(content)
            bundle.addfile(entry, io.BytesIO(content))
    return output.getvalue()


class ReleaseTests(unittest.TestCase):
    def setUp(self):
        self.source = {'tag': TAG, 'commit': COMMIT, 'tree': TREE,
                       'tag_object': 'c' * 40, 'go_version': 'go1.27.5',
                       'commit_time': '2026-11-29T00:30:00Z'}
        self.files = {'go-module.info': encode({'Version': TAG, 'Time': self.source['commit_time']}),
                      'go-module.mod': b'module go.izoone.com/robotgo\n',
                      'go-module.zip': b'immutable worker content',
                      'release-notes.md': b'RobotGo v1.0.4'}
        self.approval = {
            'schema_version': 1, 'source': self.source, 'ovh_run_id': 'ed-' + COMMIT,
            'files': {name: release.sha256(content) for name, content in self.files.items()},
            'github': {'run_id': '9', 'attempt': 1},
        }
        self.run = {'name': release.CHILD, 'status': 'succeeded', 'dagRunId': 'child-9',
                    'params': f'commit={COMMIT} tag={TAG}'}

    def fetch(self, _, path):
        files = {**self.files, 'source.json': encode(self.source)}
        return files[path.removeprefix('module-release/')]

    def test_release_evidence_matches_six_snapshots_and_all_29_checks(self):
        data = evidence(self.approval)
        self.approval['github']['bundle_sha256'] = release.sha256(data)
        release.verify_evidence(self.approval, data, NAMES)

    def test_release_evidence_rejects_missing_cell_and_tampered_log(self):
        def remove(files):
            files.pop('release-evidence-macos-native/evidence.json')

        def tamper(files):
            files['release-evidence-windows-native/test.log'] = b'other log'

        for mutate in (remove, tamper):
            with self.subTest(mutate=mutate.__name__):
                data = evidence(self.approval, mutate)
                self.approval['github']['bundle_sha256'] = release.sha256(data)
                with self.assertRaises(ValueError):
                    release.verify_evidence(self.approval, data, NAMES)

    def test_child_artifact_checks_tag_and_independent_artifact_hash(self):
        files = release.release_files(encode(self.run), self.approval, self.fetch)
        self.assertEqual(self.files['go-module.mod'], files['go-module.mod'])
        self.files['go-module.zip'] += b'tampered'
        with self.assertRaises(ValueError):
            release.release_files(encode(self.run), self.approval, self.fetch)
        changed = deepcopy(self.approval)
        changed['source']['tag_object'] = 'd' * 40
        with self.assertRaises(ValueError):
            release.release_files(encode(self.run), changed, self.fetch)

    def test_interrupted_catalog_is_removed_under_the_lock(self):
        files = release.release_files(encode(self.run), self.approval, self.fetch)
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory) / 'robotgo'
            root.mkdir(mode=0o755)
            partial = root / '.catalog-1234567890abcdef'
            fd = os.open(partial, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
            os.close(fd)
            receipt = release.downloads.publish(files, TAG, COMMIT, public_root=root, owner_uid=os.getuid())
            self.assertEqual('published', receipt['status'])
            self.assertFalse(partial.exists())

    def test_public_version_is_immutable(self):
        files = release.release_files(encode(self.run), self.approval, self.fetch)
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory) / 'robotgo'
            root.mkdir(mode=0o755)
            params = {'public_root': root, 'owner_uid': os.getuid()}
            first = release.downloads.publish(files, TAG, COMMIT, **params)
            duplicate = release.downloads.publish(files, TAG, COMMIT, **params)
            self.assertEqual('published', first['status'])
            self.assertEqual('already-published', duplicate['status'])
            self.assertEqual(TAG + '\n', (root / 'go-module-versions.txt').read_text())
            files['go-module.zip'] += b'conflicting release'
            with self.assertRaises(ValueError):
                release.downloads.publish(files, TAG, COMMIT, **params)
            self.assertEqual(self.files['go-module.zip'], (root / TAG / 'go-module.zip').read_bytes())


if __name__ == '__main__':
    unittest.main()
