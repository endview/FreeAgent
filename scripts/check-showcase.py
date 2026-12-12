"""Check repository-local links used on the GitHub front page, offline."""
import re
from pathlib import Path
from urllib.parse import unquote, urlsplit

ROOT = Path(__file__).resolve().parents[1]
links = re.compile(r'\]\(([^)\s]+)\)|(?:src|href)="([^"]+)"')
errors = []
if (ROOT / 'README.md').read_text(encoding='utf-8') != (ROOT / 'README.zh-CN.md').read_text(encoding='utf-8'):
    errors.append('README.md and README.zh-CN.md must agree')

for page in sorted(ROOT.glob('README*.md')):
    for line_no, line in enumerate(page.read_text(encoding='utf-8').splitlines(), 1):
        for match in links.finditer(line):
            url = urlsplit(match[1] or match[2])
            if url.scheme or url.netloc or not url.path:
                continue
            path = (ROOT / unquote(url.path)).resolve()
            if not path.is_relative_to(ROOT) or not path.exists() or (path.is_file() and not path.stat().st_size):
                errors.append(f'{page.name}:{line_no}: missing or empty target: {url.path}')
if errors:
    raise SystemExit('\n'.join(errors))
