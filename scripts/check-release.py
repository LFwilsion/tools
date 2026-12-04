#!/usr/bin/env python3
"""Fail closed on existing release artifacts or unavailable registries."""
import json
import os
import re
import subprocess
from urllib.error import HTTPError
from urllib.request import Request, urlopen


def require_absent(url, headers):
    try:
        with urlopen(Request(url, headers=headers), timeout=30):
            pass
    except HTTPError as error:
        if error.code == 404:
            return
        raise
    raise RuntimeError('Release artifact already exists: ' + url)


def check(tag):
    if not re.fullmatch(r'v\d+\.\d+\.\d+', tag):
        raise ValueError('Expected tag vx.y.z')
    subprocess.run(['git', 'merge-base', '--is-ancestor', 'HEAD', 'refs/remotes/origin/main'], check=True)
    repo = os.environ['GITHUB_REPOSITORY']
    require_absent(f'https://api.github.com/repos/{repo}/releases/tags/{tag}',
                   {'Authorization': 'Bearer ' + os.environ['GH_TOKEN'],
                    'Accept': 'application/vnd.github+json'})
    with urlopen('https://auth.docker.io/token?service=registry.docker.io&scope=repository: laughingliu/tools:pull'.replace(' ', ''), timeout=30) as response:
        token = json.load(response)['token']
    headers = {'Authorization': 'Bearer ' + token,
               'Accept': 'application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.docker.distribution.manifest.v2+json, application/vnd.oci.image.manifest.v1+json'}
    for suffix in ('', '-amd64', '-arm64'):
        require_absent(f'https://registry-1.docker.io/v2/laughingliu/tools/manifests/{tag}{suffix}', headers)
    print('Release preflight passed: main ancestry and unused version.')


if __name__ == '__main__':
    check(os.environ['RELEASE_TAG'])
