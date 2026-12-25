"""Read Jet 3 VBA and historical exports without loading Access."""
import csv
import hashlib
import io
import json
import re
import struct
import subprocess
import zipfile
from collections import Counter, defaultdict
from datetime import date
from pathlib import Path

from oletools.olevba import decompress_stream

ARCHIVE = Path('../channing')
LOCAL = Path('.amp/in/vba')
CODE = 'mysproj/Program & Game Mechanics/Code'
ROOTS = [CODE, 'mysticora/Code']
BUILDS = {
    'reference': 'mysticora.com/mysticora.com/downloads/Myr_Exe.zip!Myr_Exe.mdb',
    '2004': 'mysproj/Myr_Exe (do not use!).mdb',
    '2005': 'mysproj/Backup/Mys2005109.zip!Myr_Exe.mdb',
    '2006': 'mysproj/Backup/Myr_Exe.zip!Myr_Exe.mdb',
    'form': 'mysticora/Code/myr_new_main_form.zip!myr_new_main_form.mdb',
    'queries': CODE + '/qsel_text.zip!qsel_text.mdb',
}
REFERENCE = 'f362be97e0da7268c2d26ea44e9afcb1018fa82c6007df32f9d24c9c6e5da31e'
NAME = re.compile(rb'^Attribute VB_Name = "([^"\r\n]+)"\r*$', re.M | re.I)


def check(ok, message):
    if not ok:
        raise ValueError(message)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def streams(blob):
    # Jet frames each stream with a byte-length UTF-16 name and a DWORD size.
    pos = 8
    result = {}
    while pos < len(blob):
        end = pos + 1 + blob[pos]
        name = blob[pos+1:end].decode('utf-16le').rstrip('\0')
        size, = struct.unpack_from('<I', blob, end)
        pos = end + 4 + size
        check(pos <= len(blob) and name not in result, f'bad stream {name}')
        result[name] = blob[end+4:pos]
    return result


def inflate(data):
    # oletools tolerates a short last chunk. Bound and decode each independently.
    check(data[:1] == b'\x01', 'bad compressed signature')
    pos = 1
    out = bytearray()
    while pos < len(data):
        header, = struct.unpack_from('<H', data, pos)
        end = pos + 3 + (header & 0xfff)
        check(end <= len(data), f'truncated chunk at {pos}')
        chunk = decompress_stream(b'\x01' + data[pos:end])
        check(0 < len(chunk) <= 4096 and (end == len(data) or len(chunk) == 4096),
              f'bad expanded length {len(chunk)} at {pos}')
        out.extend(chunk)
        pos = end
    return bytes(out)


def directory(data):
    pos = 0

    def record(tag):
        nonlocal pos
        actual, size = struct.unpack_from('<HI', data, pos)
        check(actual == tag, f'dir offset {pos}: expected {tag}, got {actual}')
        pos += 6 + size
        check(pos <= len(data), 'short dir record')
        return data[pos-size:pos]

    for tag in (1, 2, 20):
        record(tag)
    check(record(3) == b'\xe4\x04', 'expected Windows-1252')
    project = record(4).decode('cp1252')
    # Skip variable reference records up to PROJECTMODULES + PROJECTCOOKIE.
    markers = list(re.finditer(rb'\x0f\x00\x02\x00{3}..\x13\x00\x02\x00{3}', data[pos:], re.S))
    check(len(markers) == 1, 'ambiguous module count')
    pos += markers[0].start()
    count, = struct.unpack('<H', record(15))
    record(19)
    modules = {}
    for _ in range(count):
        name = record(25).decode('cp1252')
        check(name.casefold() not in modules, f'duplicate directory name {name}')
        check(record(26) == b'_VBA_MODULE', f'{name}: unexpected stream')
        for tag in (50, 28, 72):
            record(tag)
        offset, = struct.unpack('<I', record(49))
        record(30)
        record(44)
        tag = data[pos]
        check(tag in (33, 34), f'{name}: unexpected module type')
        record(tag)
        while data[pos] in (37, 40):
            record(data[pos])
        record(43)
        kind = 'standard' if tag == 33 else 'class'
        if name.startswith(('Form_', 'Report_')):
            kind = name.split('_')[0].lower()
        modules[name.casefold()] = dict(name=name, type=kind, offset=offset)
    record(16)
    check(pos == len(data), 'unaccounted directory data')
    return project, modules


def recover(label, path):
    file, _, member = path.partition('.zip!')
    folder = LOCAL / label
    folder.mkdir(parents=True, exist_ok=True)
    if member:
        with zipfile.ZipFile(ARCHIVE / (file + '.zip')) as archive:
            data = archive.read(member)
    else:
        data = (ARCHIVE / file).read_bytes()
    sha = digest(data)
    check(label != 'reference' or sha == REFERENCE, 'wrong reference MDB')
    mdb = folder / 'project.mdb'
    mdb.write_bytes(data)
    del data
    csv.field_size_limit(128 << 20)
    rows = {}
    directories = {}
    with subprocess.Popen(['mdb-export', '-b', 'hex', mdb, 'MSysModules2'],
                          stdout=subprocess.PIPE, text=True, encoding='utf8') as proc:
        for row in csv.DictReader(proc.stdout):
            key = row['Name'].casefold()
            if key == 'msysdb':
                raw = inflate(streams(bytes.fromhex(row['Module']))['dir'])
                version = row['Version']
                check(version not in directories, 'duplicate MSysDb version')
                directories[version] = digest(raw)
                (folder / f'dir-{version}.bin').write_bytes(raw)
                parsed = directory(raw)
                if len(directories) > 1:
                    check(label != 'reference' and parsed == (project, modules),
                          f'{label}: duplicate or conflicting MSysDb directories')
                project, modules = parsed
                continue
            check(key not in rows, f'duplicate row {key}')
            rows[key] = bytes.fromhex(row['Module'])
    check(proc.returncode == 0, f'{path}: export failed')
    check(directories, f'{label}: missing MSysDb')
    check(rows.keys() == modules.keys(), f'missing {modules.keys()-rows.keys()}, extra {rows.keys()-modules.keys()}')
    sources = {}
    errors = []
    for key, info in modules.items():
        name = info['name']
        try:
            parts = streams(rows[key])
            compressed = parts['_VBA_MODULE'][info['offset']:]
            source = inflate(compressed)
            check(NAME.findall(source) == [name.encode('cp1252')], 'VB_Name mismatch')
            check(source.endswith(b'\r\n') and b'\0' not in source, 'invalid source ending or NUL')
            if label == 'reference':
                last = source.rstrip().splitlines()[-1]
                check(re.fullmatch(rb"'?End (Sub|Function|Type)|(?:Global|Public) .+", last),
                      'unexpected last statement; inspect for truncation')
            check(re.fullmatch(r'\w+', name), 'unsafe source filename')
            (folder / (name + '.txt')).write_bytes(source)
            sources[key] = source
            info.update(sha256=digest(source), bytes=len(source), compressed=len(compressed),
                        extra_streams=len(parts)-1)
        except (ValueError, IndexError, KeyError, struct.error) as exc:
            errors.append(f'{name}: {exc}')
    check(not errors, '\n'.join(errors))
    print(label, project, len(modules), Counter(m['type'] for m in modules.values()), flush=True)
    return dict(path=path, sha256=sha, project=project, declared=len(modules),
                directory_sha256=directories, modules=modules), sources


def compare(data, ref):
    if ref is None:
        return 'absent'
    if data == ref:
        return 'exact'
    if data.lower() == ref.lower():
        return 'case only'
    normalized = data.replace(b'\r\n', b'\n').replace(b'\r', b'\n')
    target = ref.replace(b'\r\n', b'\n')
    if normalized == target:
        return 'newline'
    try:
        if normalized.decode('utf-8-sig') == target.decode('cp1252'):
            return 'encoding' if data.decode('utf-8-sig') == ref.decode('cp1252') else 'encoding+newline'
    except UnicodeDecodeError:
        pass
    return 'different'


def snapshot(folder):
    m = re.fullmatch(r'Modules_(\d{4})_(\d\d)_(\d\d)_(\d\d)', folder)
    if m:
        try:
            day = date(*map(int, m.groups()[:3]))
            return f'{day}_{m[4]}'
        except ValueError:
            pass
    return None


def inputs(path, data, stamp=None):
    yield path, data, stamp
    if path.lower().endswith('.zip'):
        with zipfile.ZipFile(io.BytesIO(data)) as archive:
            for item in archive.infolist():
                if not item.is_dir():
                    yield from inputs(path + '!' + item.filename, archive.read(item), item.date_time)


def exclusion(path):
    if path.endswith('.zip'):
        return 'archive scanned'
    if path in BUILDS.values():
        return 'separate Access project'
    if 'setup test/' in path or path.endswith('/main.txt') or 'work_Rytis01.zip!' in path:
        return 'web setup project'
    if '!' in path and 'qsel_text.zip!' not in path:
        return 'other project: ' + Path(path.split('!')[0]).stem
    if path.endswith('ExecString - replacement for Eval.txt'):
        return 'third-party basExecString example'
    if not path.lower().endswith(('.txt', '.bas', '.cls', '.frm', '/stringfct')):
        return 'not a module export'


def scan(reference):
    history = defaultdict(list)
    excluded = []
    seen = set()
    folders = {}
    for root in ROOTS:
        base = ARCHIVE / root
        check(base.is_dir(), f'missing {root}')
        for file in sorted(base.rglob('*')):
            if file.is_dir():
                if file.name.startswith('Modules_'):
                    folders[file.name] = len(list(file.iterdir()))
                continue
            for path, data, stamp in inputs(str(file.relative_to(ARCHIVE)), file.read_bytes()):
                check(path not in seen, f'duplicate input {path}')
                seen.add(path)
                item = dict(path=path, sha256=digest(data), bytes=len(data))
                if stamp:
                    item['zip_time'] = stamp
                reason = exclusion(path)
                names = NAME.findall(data) if path.endswith(('.txt', '.frm', '.cls', '.bas')) else []
                if reason:
                    if names:
                        item['declarations'] = [n.decode('cp1252') for n in names]
                    excluded.append(dict(item, reason=reason))
                    continue
                check(len(names) <= 1, f'multiple declarations: {path}')
                file_name = Path(path.split('!')[-1])
                comment = re.search(rb"^' +MODULE: +(\w+)", data, re.M | re.I)
                if names:
                    name, identity = names[0].decode('cp1252'), 'declared'
                elif comment:
                    name, identity = comment[1].decode('cp1252'), 'uncertain comment'
                else:
                    name, identity = file_name.stem, 'uncertain filename'
                key = name.casefold()
                kind = 'standard' if names else 'unknown'
                if key.startswith(('form_', 'report_', 'mcls_')):
                    kind = 'class' if key.startswith('mcls_') else key.split('_')[0]
                item.update(name=name, identity=identity, type=kind,
                            snapshot=snapshot(file_name.parent.name), match=compare(data, reference.get(key)))
                history[key].append(item)
    accounted = [i['path'] for group in history.values() for i in group] + [i['path'] for i in excluded]
    check(len(accounted) == len(seen) and set(accounted) == seen, 'input accounting mismatch')
    ranked = sum(bool(i['snapshot']) for group in history.values() for i in group)
    check(ranked == sum(folders.values()), 'unaccounted snapshot entries')
    return history, excluded, folders


def select(items, ref):
    items.sort(key=lambda i: (i['snapshot'] or '', i['path']))
    declared = [i for i in items if i['identity'] == 'declared']
    dated = [i for i in declared if i['snapshot']]
    latest = None
    if dated:
        top = [i for i in dated if i['snapshot'] == dated[-1]['snapshot']]
        if len({i['sha256'] for i in top}) == 1:
            latest = top[0]
            reason = 'highest valid date and sequence'
        else:
            reason = 'conflicting top snapshot'
    elif declared:
        reason = 'undated declarations only'
    else:
        reason = 'uncertain identity only' if items else 'no export'
    if not ref:
        status = 'export only' if declared else 'unconfirmed only'
    elif latest:
        status = latest['match']
    else:
        status = 'unresolved' if declared else 'reference only'
    variants = defaultdict(set)
    for item in items:
        variants[item['snapshot'] or 'undated'].add(item['sha256'])
    return dict(reference=ref, history=items, latest=latest and latest['path'], reason=reason,
                status=status, conflicts=sorted(k for k, v in variants.items() if len(v) > 1))


def main():
    builds = {}
    for label, path in BUILDS.items():
        build, sources = recover(label, path)
        builds[label] = build
        if label == 'reference':
            reference = sources
            continue
        for key, info in build['modules'].items():
            info['match'] = compare(sources[key], reference.get(key))
        build['comparison'] = Counter(i['match'] for i in build['modules'].values())
        build['missing_from_build'] = sorted(reference.keys() - sources.keys())
    ref = builds['reference'].pop('modules')
    history, excluded, folders = scan(reference)
    modules = {key: select(history[key], ref.get(key)) for key in sorted(ref.keys() | history.keys())}
    recent = [i for group in history.values() for i in group if i['snapshot'] == '2008-02-04_00']
    check(len(recent) == 7 and all(i['match'] == 'exact' for i in recent), 'February 4 mismatch')
    older = modules['morg_player_order_compilation']['latest']
    check(older and '/Modules_2008_01_06_00/' in older, 'missing incremental export')
    summary = dict(status=Counter(m['status'] for m in modules.values()),
                   occurrences=Counter(i['identity'] for group in history.values() for i in group),
                   excluded=len(excluded), source_bytes=sum(map(len, reference.values())))
    result = dict(summary=summary, builds=builds, modules=modules, excluded=excluded, snapshots=folders)
    Path('inventory.json').write_text(json.dumps(result, sort_keys=True, indent=2) + '\n', encoding='utf8')
    print(summary)


if __name__ == '__main__':
    main()
