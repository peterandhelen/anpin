#!/usr/bin/env python3
import json
from pathlib import Path
import re
import sys

def validate(data, tag):
    if not re.fullmatch(r'v\d+\.\d+\.\d+-anpin\.\d+', tag):
        raise ValueError('invalid custom tag')
    if data.get('schema') != 1 or data.get('tag') != tag or data.get('isolated_validation') != 'passed':
        raise ValueError('release not validated or tag mismatch')
    if data.get('image_repository') != 'ghcr.io/peterandhelen/anpin':
        raise ValueError('unexpected repository')
    digest, sha = data.get('digest', ''), data.get('source_sha', '')
    if not re.fullmatch(r'sha256:[a-f0-9]{64}', digest) or not re.fullmatch(r'[a-f0-9]{40}', sha):
        raise ValueError('invalid digest or commit')
    return digest, sha

if __name__ == '__main__':
    digest, sha = validate(json.loads(Path(sys.argv[1]).read_text()), sys.argv[2])
    print('ANPIN_DIGEST=' + digest)
    print('ANPIN_SOURCE_SHA=' + sha)
