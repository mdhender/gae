"""Verify the source baseline and map Master_Process to the Jet catalog."""
import argparse
import csv
import hashlib
import json
import os
import re
import subprocess
from collections import Counter, defaultdict, deque
from datetime import datetime, timezone
from pathlib import Path

ROOT = Path('reference/2008-02-06')
VBA = ROOT / 'vba'
LOCAL = Path('.amp/in/vba/reference')
MDB = LOCAL / 'project.mdb'


def sha(path):
    with path.open('rb') as file:
        return hashlib.file_digest(file, 'sha256').hexdigest()


def catalog(table, mdb=MDB):
    csv.field_size_limit(128 << 20)
    with subprocess.Popen(['mdb-export', '-b', 'hex', '-T', '%Y-%m-%d %H:%M:%S', mdb, table],
                          stdout=subprocess.PIPE, text=True, encoding='utf8') as proc:
        yield from csv.DictReader(proc.stdout)
    if proc.returncode:
        raise RuntimeError(f'cannot export {table}')


def write(name, header, rows, folder=ROOT):
    with (folder / name).open('w', encoding='utf8', newline='') as out:
        writer = csv.writer(out, delimiter='\t', lineterminator='\n')
        writer.writerow(header.split())
        for row in sorted(rows):
            writer.writerow(['-' if value == '' else value for value in row])


def baseline(inventory, objects, copy):
    VBA.mkdir(parents=True, exist_ok=True)
    timestamps = {}
    for obj in objects:
        prefix = {'-32761': '', '-32768': 'Form_', '-32764': 'Report_'}.get(obj['Type'])
        if prefix is not None:
            key = (prefix + obj['Name']).casefold()
            if key in timestamps:
                raise ValueError(f'duplicate Access object: {key}')
            timestamps[key] = obj['DateUpdate']
    rows = []
    for key, group in inventory['modules'].items():
        ref = group['reference']
        if not ref:
            continue
        target = VBA / (ref['name'] + '.txt')
        stamp = timestamps[key]
        if copy and not target.exists():
            source = LOCAL / target.name
            if sha(source) != ref['sha256']:
                raise ValueError(f'wrong extraction: {source}')
            target.write_bytes(source.read_bytes())
        if sha(target) != ref['sha256']:
            raise ValueError(f'baseline differs from MDB: {target}')
        if copy:
            # Jet dates have no zone. Encode the wall-clock fields consistently on all hosts.
            seconds = datetime.fromisoformat(stamp).replace(tzinfo=timezone.utc).timestamp()
            os.utime(target, (seconds, seconds))
        rows.append((target.name, ref['type'], stamp, ref['sha256']))
    if len(rows) != inventory['builds']['reference']['declared'] or set(VBA.iterdir()) != {VBA / r[0] for r in rows}:
        raise ValueError('baseline file set differs from project directory')
    write('sources.tsv', 'file type access_date_update sha256', rows)
    return [VBA / name for name, kind, *_ in rows if kind == 'standard']


def database(objects):
    tables = {}
    queries = {}
    for obj in objects:
        kind, name = obj['Type'], obj['Name']
        database_name = ''
        if kind == '5':
            queries[obj['Id']] = name
            if name.startswith('~'):
                continue
            source = 'query'
        elif kind == '1':
            source = 'local'
        elif kind == '6':
            source = obj['Database'].split('\\')[-1]
        elif kind == '4':
            source = re.search(r'\bDSN=([^;]+)', obj['Connect'], re.I)[1]
            database_name = re.search(r'\bDATABASE=([^;]+)', obj['Connect'], re.I)[1]
        else:
            continue
        tables[name.casefold()] = (name, source, database_name, obj['ForeignName'], obj['Flags'])
    deps = defaultdict(set)
    seen = set()
    for row in catalog('MSysQueries'):
        name = queries[row['ObjectId']]
        seen.add(row['ObjectId'])
        if name.startswith('~'):
            continue
        # Include subqueries, UNION arms and action targets as well as FROM records.
        for field in ('Name1', 'Name2', 'Expression'):
            for word in re.findall(r'\w+', row[field].casefold()):
                if word in tables and word != name.casefold():
                    deps[name.casefold()].add(word)
    if seen != queries.keys():
        raise ValueError('saved query catalog mismatch')
    return tables, deps


DECL = re.compile(r'^(?:(Public|Private|Friend)\s+)?(?:Static\s+)?(?:Function|Sub)\s+(\w+)', re.I)
TOKEN = re.compile(r'"(?:[^"]|"")*"|\'.*|[.!]?\w+')
OBJECT = re.compile(r'(?:t(?:key|fix|rel|dta|tmp)|q(?:sel|del|upd|xtb|sum|uti))_\w*', re.I)
DB_OPS = set('openrecordset execute opendatabase querydefs tabledefs openquery runsql '
             'dlookup qdlookup dsave dcount dsum dmax dmin dfirst dlast davg eval '
             'addnew edit update delete begintrans committrans rollback dbsqlpassthrough'.split())


def procedures(files):
    # Keep physical line numbers. Ignore comments and never infer calls from strings.
    bodies = {}
    public = defaultdict(list)
    for file in files:
        proc = None
        for line, raw in enumerate(file.read_bytes().decode('cp1252').split('\n'), 1):
            text = raw.strip()
            if not text or text.startswith("'") or text.lower().startswith('rem '):
                continue
            if match := DECL.match(text):
                proc = file.stem + '.' + match[2]
                if proc in bodies:
                    raise ValueError(f'duplicate procedure {proc}')
                bodies[proc] = (line, {})
                if (match[1] or '').lower() != 'private':
                    public[match[2].casefold()].append(proc)
            elif re.match(r'^End\s+(Function|Sub)\b', text, re.I):
                proc = None
            elif proc:
                bodies[proc][1][line] = text
    return bodies, public


def trace(files, tables, deps):
    bodies, public = procedures(files)
    local = {p.casefold(): p for p in bodies}
    root = 'msim_main.Master_Process'
    reached = {}
    sites = []
    operations = []
    usage = {}

    def walk(roots, scope):
        queue = deque((p, '', 0) for p in sorted(roots))
        while queue:
            proc, parent, via = queue.popleft()
            if proc in reached:
                continue
            start, body = bodies[proc]
            reached[proc] = (scope, start, parent, via)
            module = proc.split('.')[0].casefold()
            for line, text in body.items():
                for token in TOKEN.findall(text):
                    if token.startswith("'"):
                        break
                    if token.startswith('"'):
                        for word in set(re.findall(r'\w+', token.casefold())):
                            if word in tables:
                                sites.append((tables[word][0], scope, proc, line))
                                usage.setdefault(word, scope)
                            elif OBJECT.fullmatch(word):
                                sites.append((word, 'unresolved:' + scope, proc, line))
                        continue
                    word = token.casefold()
                    if word.lstrip('.') in DB_OPS:
                        operations.append((proc, line, token, scope))
                    target = local.get(module + '.' + word)
                    for candidate in [target] if target else public.get(word, ()):
                        if candidate != proc:
                            queue.append((candidate, proc, line))
        # Resolve nested saved queries before adding any speculative order roots.
        pending = list(usage)
        while pending:
            for child in deps.get(pending.pop(), ()):
                if child not in usage:
                    usage[child] = scope + ':query'
                    pending.append(child)

    walk([root], 'static')
    # Empty_All_Report_Tables enumerates TableDefs using the prefix in mod_const:52.
    for key, (name, source, *_) in tables.items():
        if source == 'local' and key.startswith('ttmp_rpt'):
            sites.append((name, 'report-prefix', 'morg_player_report_generate_all.Empty_All_Report_Tables', 400))
            usage.setdefault(key, 'report-prefix')
    walk([p for p in bodies if p.lower().startswith(
        ('morg_player_order_code.myr_', 'morg_player_expression_code.myr_'))], 'order-candidate')
    write('procedures.tsv', 'procedure scope declaration_line predecessor call_line',
          [(p, *info) for p, info in reached.items()])
    write('references.tsv', 'object scope procedure line', set(sites))
    write('operations.tsv', 'procedure line token scope', set(operations))
    write('objects.tsv', 'object source database foreign_name flags evidence query_mentions',
          [(*info, usage.get(key, 'catalog'), ','.join(sorted(tables[d][0] for d in deps.get(key, ()))))
           for key, info in tables.items()])
    print('Procedures:', Counter(r[0] for r in reached.values()))
    print('Objects:', Counter(usage.values()))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--copy', action='store_true', help='copy missing modules and restore Access timestamps')
    args = parser.parse_args()
    inventory = json.loads(Path('inventory.json').read_text())
    if sha(MDB) != inventory['builds']['reference']['sha256']:
        raise ValueError('wrong reference MDB')
    objects = list(catalog('MSysObjects'))
    files = baseline(inventory, objects, args.copy)
    tables, deps = database(objects)
    print(Counter(row[1] for row in tables.values()))
    trace(files, tables, deps)


if __name__ == '__main__':
    main()
