#!/usr/bin/env python3
"""Package explicit public release inputs; refuse overwrites."""
import argparse
import hashlib
import json
from pathlib import Path
import re
from zipfile import ZipFile, ZIP_DEFLATED


def package(tag, output):
    if not re.fullmatch(r'v\d+\.\d+\.\d+', tag):
        raise ValueError('Expected tag vx.y.z')
    root = Path(__file__).resolve().parents[1]
    version = tag[1:]
    for file in ('extension/manifest.json', 'web/package.json'):
        if json.loads((root / file).read_text())['version'] != version:
            raise ValueError(f'Version mismatch: {file}')
    if f'image: laughingliu/tools:v{version}' not in (root / 'compose.yaml').read_text():
        raise ValueError('Compose image version mismatch')
    deployment = {p: p for p in ('compose.yaml', '.env.example', 'scripts/init.sh')}
    deployment['README.md'] = 'deploy/README.md'
    names = ['manifest.json', 'background.mjs', 'autofill.mjs', 'core.mjs',
             'fields.mjs', 'popup.mjs', 'popup.html', 'popup.css', 'LICENSE', 'README.md']
    names += [f'icons/tools-{size}.png' for size in (16, 32, 48, 128)]
    extension = {p: f'extension/{p}' for p in names}
    output.mkdir(parents=True, exist_ok=True)
    sums = []
    for kind, files in [('deploy', deployment), ('extension', extension)]:
        path = output / f'tools-{kind}-{tag}.zip'
        with ZipFile(path, 'x', compression=ZIP_DEFLATED) as archive:
            for name, source in files.items():
                archive.write(root / source, name)
        with ZipFile(path) as archive:
            assert archive.testzip() is None
            assert set(archive.namelist()) == set(files)
            for name, source in files.items():
                assert archive.read(name) == (root / source).read_bytes()
        sums.append(f'{hashlib.sha256(path.read_bytes()).hexdigest()}  {path.name}')
    with (output / 'SHA256SUMS').open('x') as file:
        file.write('\n'.join(sums) + '\n')
    print('\n'.join(sums))


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('tag')
    parser.add_argument('output', type=Path)
    args = parser.parse_args()
    package(args.tag, args.output)
