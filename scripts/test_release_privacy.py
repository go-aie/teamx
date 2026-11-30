import base64
import importlib.util
import io
import tarfile
import unittest

from pathlib import Path

spec = importlib.util.spec_from_file_location('privacy', Path(__file__).with_name('check-release-privacy.py'))
privacy = importlib.util.module_from_spec(spec)
spec.loader.exec_module(privacy)


def archive(name, data):
    buffer = io.BytesIO()
    with tarfile.open(fileobj=buffer, mode='w:gz') as output:
        member = tarfile.TarInfo(name)
        member.size = len(data)
        output.addfile(member, io.BytesIO(data))
    return buffer.getvalue()


class PrivacyTests(unittest.TestCase):
    def scan(self, content, name='binary', rules=None):
        counts = {'files': 0, 'bytes': 0}
        privacy.scan_stream(io.BytesIO(content), name, privacy.needles(rules or ['private-fixture']), counts)
        return counts

    def test_chunk_boundary_and_encoded_binary(self):
        for content in [b'x' * (1024 * 1024 - 4) + b'private-fixture',
                        b'\x00' + base64.b64encode(b'private-fixture'),
                        b'https%3A%2F%2Fprivate.invalid']:
            with self.subTest(size=len(content)):
                with self.assertRaises(ValueError):
                    self.scan(content, rules=['private-fixture', 'https://private.invalid'])

    def test_nested_compressed_archives(self):
        nested = archive('licenses.tar.gz', archive('text', b'private-fixture'))
        with self.assertRaises(ValueError):
            self.scan(nested, 'release.tar.gz')

    def test_archive_paths_and_links(self):
        with self.assertRaises(ValueError):
            self.scan(archive('private-fixture', b'public'), 'source.tar.gz')
        output = io.BytesIO()
        with tarfile.open(fileobj=output, mode='w:gz') as tar:
            member = tarfile.TarInfo('link')
            member.type = tarfile.SYMTYPE
            member.linkname = 'private-fixture'
            tar.addfile(member)
        with self.assertRaises(ValueError):
            self.scan(output.getvalue(), 'source.tar.gz')

    def test_clean_nested_archive_and_invalid_rules(self):
        result = self.scan(archive('licenses.tar.gz', archive('text', b'public')), 'release.tar.gz')
        self.assertEqual(result, {'files': 3, 'bytes': 6})
        for value in [None, {}, [''], [1]]:
            with self.assertRaises(ValueError):
                privacy.needles(value)


if __name__ == '__main__':
    unittest.main()
