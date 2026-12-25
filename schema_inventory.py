"""Extract schema metadata only. Run from gae/ after inventory.py and baseline.py."""
import csv
import hashlib
import json
import re
import shlex
import struct
import subprocess
import zipfile
from collections import Counter, defaultdict
from datetime import datetime
from pathlib import Path

from baseline import ROOT, catalog, write
from tools import sql2000, triggers

WORK = Path('.amp/in/schema')
OUTPUT = Path('reference/schemas')
DOWNLOADS = 'mysticora.com/mysticora.com/downloads/'
ARCHIVES = {
    'engine': DOWNLOADS + 'Myr_Exe.zip!Myr_Exe.mdb',
    'SeaJay': DOWNLOADS + 'SeaJay.zip!SeaJay.mdb',
    'SeaJay-2006': 'mysproj/Backup/SeaJay.zip!SeaJay.mdb',
    'Myr_Pics': DOWNLOADS + 'Myr_Pics.zip!Myr_Pics.mdb',
    'Myr_Setup_front': DOWNLOADS + 'Myr_Setup_front.zip!Myr_Setup_front.mdb',
    'Myr_Mail_front': DOWNLOADS + 'Myr_Mail.zip!Myr_Mail.mdb',
    'NM1-2005': 'mysproj/Backup/Mys2005109.zip!MYSPROJ/Backup/Databases/MSSQL/Myr_NM1_db_200510090200.BAK',
    'NM_orig-2008': DOWNLOADS + 'Myr_NM_orig_db.zip!Myr_NM_orig_db_200805110200.BAK',
    'Mail-2008': DOWNLOADS + 'Myr_Mail_db.zip!Myr_Mail_db_200805110200.BAK',
    'Setup-2008': DOWNLOADS + 'Setup_Website_Database.zip!myr_setup.sql',
    'Website-2020': 'mysticora.com/myr_website.sql.zip!myr_website.sql',
}
JET = {1: 'Boolean', 2: 'Byte', 3: 'Integer', 4: 'Long', 5: 'Currency', 6: 'Single', 7: 'Double',
       8: 'DateTime', 10: 'Text', 11: 'OLE', 12: 'Memo'}
ODBC = {-10: 'ntext', -9: 'nvarchar', -7: 'bit', -6: 'tinyint', -4: 'image', -1: 'text',
        1: 'char', 3: 'decimal', 4: 'int', 5: 'smallint', 6: 'float', 7: 'real', 8: 'double',
        11: 'datetime', 12: 'varchar'}


def jet(path):
    objects = {r['Name']: r for r in catalog('MSysObjects', path)
               if r['Type'] in ('1', '4') and not r['Name'].startswith('MSys')}
    remote = {name: list(struct.iter_unpack('<hHH', bytes.fromhex(r['RmtInfoLong'])))
              for name, r in objects.items() if r['Type'] == '4'}
    request = ''.join(f"{r['Id']}\t{name}\n" for name, r in objects.items())
    raw = subprocess.check_output([WORK / 'jet', path], input=request, text=True, encoding='utf8')
    columns, indexes, relations = [], [], []
    counts = Counter()
    for line in raw.splitlines():
        kind, table, *fields = line.split('\t')
        if kind == 'I':
            name, index_type, flags, *keys = fields
            indexes.append((table, name, index_type, int(flags) & 1, flags, ','.join(keys)))
            continue
        pos, name, code, size, auto, required, zero, default, rule = fields
        if table == 'tfix_mail_account' and name.startswith('ds_') and default:
            default = '[withheld]'
        obj = objects[table]
        source, sql, width, scale = 'local', '', '', ''
        if table in remote:
            source = re.search(r'(?:DSN|DATABASE)=([^;]+)', obj['Connect'], re.I)[1]
            sqlcode, width, scale = remote[table][int(pos)-1]
            sql = ODBC[sqlcode]
        counts[table] += 1
        columns.append((table, int(pos), name, JET[int(code)], size, auto, required, zero,
                        default, rule, source, sql, width, scale))
    if counts.keys() != objects.keys() or any(counts[t] != len(v) for t, v in remote.items()):
        raise ValueError(f'{path}: catalog or ODBC field count mismatch')
    for r in catalog('MSysRelationships', path):
        relations.append(tuple(r[k] for k in ('szObject', 'szRelationship', 'icolumn', 'szColumn',
                                               'szReferencedObject', 'szReferencedColumn', 'grbit')))
    return columns, indexes, relations


def mysql(data):
    # These dumps have one field or key per line. Do not retain INSERTs or counters.
    ddl = data.decode('latin1').replace('\r\n', '\n')
    fields, keys = [], []
    pattern = r'^CREATE TABLE `([^`]+)` \(\n(.*?)^\) ENGINE=(\w+)[^\n]*;'
    blocks = re.findall(pattern, ddl, re.M | re.S)
    if not blocks or len(blocks) != len(re.findall('^CREATE TABLE ', ddl, re.M)):
        raise ValueError('unexpected MySQL DDL layout')
    for table, body, engine in blocks:
        ordinal = 0
        for line in body.splitlines():
            line = line.strip().removesuffix(',')
            if match := re.fullmatch(r'`([^`]+)` (.+)', line):
                ordinal += 1
                fields.append((table, ordinal, match[1], match[2], engine))
            elif re.match(r'(?:(?:PRIMARY|UNIQUE) )?KEY ', line):
                keys.append((table, line))
            else:
                raise ValueError(f'unrecognized DDL in {table}')
    for table, body in re.findall(r'^ALTER TABLE `([^`]+)`\n(.*?);', ddl, re.M | re.S):
        for line in body.splitlines():
            if not line.strip().startswith('ADD CONSTRAINT '):
                raise ValueError(f'unrecognized constraint in {table}')
            keys.append((table, line.strip().removesuffix(',')))
    return fields, keys


HEADERS = {
    'jet-columns': 'table ordinal column jet_type jet_size auto required allow_empty default validation source odbc_type width scale',
    'jet-indexes': 'table index primary unique flags ordered_columns',
    'jet-relations': 'table relationship position column parent parent_column flags',
    'sql-columns': 'table colid column type storage_bytes precision scale typestat colstat default_object',
    'sql-indexes': 'table index primary unique status ordered_columns',
    'sql-relations': 'table constraint position column parent parent_column',
    'sql-constraints': 'table kind object definition_sha256 expression',
    'sql-enforcement': 'table kind object status enabled trigger_steps',
    'mysql-columns': 'table ordinal column definition engine',
    'mysql-keys': 'table definition',
}


def compare(rows):
    # Keep comparisons directional: every application link starts at the reference.
    fields = defaultdict(dict)
    keys = {}
    for kind in ('jet-indexes', 'sql-indexes'):
        for label, table, _, primary, _, _, columns in rows[kind]:
            if int(primary):
                keys[label, table.casefold()] = [c.split(':')[0].casefold() for c in columns.split(',')]
    for kind in ('jet-columns', 'sql-columns', 'mysql-columns'):
        for label, table, pos, name, *rest in rows[kind]:
            if kind == 'jet-columns':
                data_type, width = rest[8:10]
            elif kind == 'sql-columns':
                data_type, width = rest[:2]
                if data_type == 'nvarchar':
                    width //= 2
            else:
                data_type, width = '', ''
            if data_type in ('char', 'varchar', 'nvarchar'):
                data_type = f'{data_type}({width})'
            fields[label, table.casefold()][name.casefold()] = (pos, data_type, rest[:7])
    comparisons, changes = [], []
    with (ROOT / 'objects.tsv').open() as file:
        for r in csv.DictReader(file, delimiter='\t'):
            source, table = r['source'], r['object']
            if source == 'query' or table.startswith('MSys'):
                continue
            name = table if source == 'local' else r['foreign_name'].removeprefix('dbo.')
            primary = source.removesuffix('.mdb') if source.endswith('.mdb') else 'engine'
            original = primary, name.casefold() if source.endswith('.mdb') else table.casefold()
            baseline = fields[original]
            if not baseline:
                raise ValueError(f'missing {primary}.{table}')
            targets = {'Myr_NM1': ['NM1-2005', 'NM_orig-2008'], 'Myr_Mail': ['Mail-2008'],
                       'Myr_Setup': ['Setup-2008'], 'Myr_Website': ['Website-2020'],
                       'SeaJay.mdb': ['SeaJay-2006']}.get(source, [])
            for other in targets or ['']:
                match = fields[other, name.casefold()]
                issues = []
                if other:
                    common = baseline.keys() & match.keys()
                    if sorted(common, key=baseline.get) != sorted(common, key=match.get):
                        issues.append(('', 'common column order'))
                    if other not in ('Setup-2008', 'Website-2020') and keys.get(original) != keys.get((other, name.casefold())):
                        issues.append(('', 'primary key columns'))
                    for col in sorted(baseline.keys() | match.keys()):
                        a, b = baseline.get(col), match.get(col)
                        if not a or not b:
                            issues.append((col, 'comparison-only' if b else 'baseline-only'))
                        elif other == 'SeaJay-2006' and a[2] != b[2]:
                            issues.append((col, 'Jet field properties'))
                        elif a[1] and b[1] and a[1] != b[1]:
                            issues.append((col, f'{a[1]} vs {b[1]}'))
                    changes.extend((source, table, other, *issue) for issue in issues)
                comparisons.append((source, table, r['evidence'], primary, len(baseline), other,
                                    len(match) if other else '', len(issues) if other else ''))
    write('coverage.tsv', 'source table evidence baseline fields comparison other_fields differences', comparisons, OUTPUT)
    write('differences.tsv', 'source table comparison column difference', changes, OUTPUT)


def main():
    WORK.mkdir(parents=True, exist_ok=True)
    OUTPUT.mkdir(parents=True, exist_ok=True)
    flags = subprocess.check_output(['pkg-config', '--cflags', '--libs', 'libmdb'], text=True)
    subprocess.run(['cc', '-Wall', '-Wextra', '-Werror', 'tools/jet_schema.c', *shlex.split(flags),
                    '-o', WORK / 'jet'], check=True)
    manifest, rows, definitions = [], defaultdict(list), {}
    for label, location in ARCHIVES.items():
        archive, member = location.split('!')
        with zipfile.ZipFile(Path('../channing') / archive) as z:
            timestamp = datetime(*z.getinfo(member).date_time).isoformat()
            data = z.read(member)
        digest = hashlib.sha256(data).hexdigest()
        if label == 'engine' and digest != json.loads(Path('inventory.json').read_text())['builds']['reference']['sha256']:
            raise ValueError('reference hash mismatch')
        print(label, timestamp)
        if member.endswith('.mdb'):
            path = WORK / (label + '.mdb')
            path.write_bytes(data)
            prefix, result = 'jet', jet(path)
        elif member.endswith('.BAK'):
            prefix = 'sql'
            *result, definitions[label] = sql2000.extract(data)
        else:
            prefix, result = 'mysql', mysql(data)
        manifest.append((label, location, timestamp, digest, len({r[0] for r in result[0]}), len(result[0])))
        for key, records in zip([k for k in HEADERS if k.startswith(prefix+'-')], result, strict=True):
            rows[key].extend((label, *record) for record in records)
        del data
    compare(rows)
    catalog_rows, effects, fk_steps = triggers.inventory(rows, definitions)
    rows['sql-enforcement'] = [
        (snapshot, table, kind, name, status, enabled, ','.join(sorted(fk_steps.get((snapshot, name), ()))))
        for snapshot, table, kind, name, status, enabled in rows['sql-enforcement']
    ]
    write('sql-triggers.tsv', 'table event trigger steps definition_change status_2005 status_2008',
          catalog_rows, OUTPUT)
    write('sql-trigger-effects.tsv', 'table event trigger step update_of action columns target target_columns error fk_2005 fk_2008',
          effects, OUTPUT)
    for key, header in HEADERS.items():
        write(key+'.tsv', 'snapshot '+header, rows[key], OUTPUT)
    write('snapshots.tsv', 'snapshot member zip_timestamp sha256 tables fields', manifest, OUTPUT)


if __name__ == '__main__':
    main()
