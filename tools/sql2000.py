"""Read selected SQL Server 2000 catalog records in the three archived full backups.

This is a physical schema comparison, not a restore or log replay. Reject other
layouts rather than guessing record boundaries or publishing partial catalogs.
"""
import struct
from collections import defaultdict
from hashlib import sha256


def u16(data, offset):
    return struct.unpack_from('<H', data, offset)[0]


def u32(data, offset):
    return struct.unpack_from('<I', data, offset)[0]


def require(condition, message):
    if not condition:
        raise ValueError(message)


# sysobjects, sysindexes, syscolumns, syscomments and sysreferences.
FIXED = {1: 42, 2: 82, 3: 46, 6: 14, 14: 20}
TYPES = {34: 'image', 35: 'text', 52: 'smallint', 56: 'int', 59: 'real', 61: 'datetime',
         62: 'float', 99: 'ntext', 104: 'bit', 167: 'varchar', 175: 'char', 231: 'nvarchar'}


def pages(data):
    require(data[:4] == b'TAPE', 'not an MTF backup')
    catalog = defaultdict(dict)
    for pos in range(0, len(data) - 8191, 512):
        if data[pos:pos+2] != b'\x01\x01' or u16(data, pos+36) != 1:
            continue
        obj = u32(data, pos+24)
        if obj not in FIXED:
            continue
        page = bytearray(data[pos:pos+8192])
        number = u32(page, 32)
        require(number not in catalog[obj] and u16(page, 14) == FIXED[obj], 'unexpected catalog page')
        # Undo torn-page detection markers in memory, including the slot array.
        if u16(page, 4) & 0x100:
            bits = u32(page, 60)
            for sector in range(1, 16):
                end = sector * 512 + 511
                require(page[end] & 3 == bits & 3, f'torn page {number}')
                page[end] = (page[end] & 252) | ((bits >> (2 * sector)) & 3)
        catalog[obj][number] = page
    for obj in FIXED:
        group = catalog[obj]
        # Backups include obsolete pages. Only follow the chain rooted at the
        # catalog's single first page, checking back pointers at each step.
        number, = [n for n, page in group.items() if not u32(page, 8)]
        previous = 0
        while number:
            page = group.pop(number)
            require(u32(page, 8) == previous, f'broken chain: {obj}:{number}')
            yield obj, page
            previous, number = number, u32(page, 16)
        if group:
            print(f'  Catalog {obj}: excluded {len(group)} pages outside the chain')


def records(data):
    for obj, page in pages(data):
        slots = u16(page, 22)
        limit = 8192 - slots * 2
        for slot in range(slots):
            offset = u16(page, 8190 - slot * 2)
            size = FIXED[obj]
            require(96 <= offset < limit and page[offset] == 0x30 and u16(page, offset+2) == size,
                    f'unexpected record in {obj}')
            # Fixed fields, column count, null bitmap, variable count and end offsets.
            cursor = offset + size
            cursor += 2 + (u16(page, cursor) + 7) // 8
            count = u16(page, cursor)
            start = cursor + 2 + count * 2
            values = []
            for col in range(count):
                end = offset + (u16(page, cursor+2+2*col) & 0x7fff)
                require(start <= end <= limit, f'bad variable field in {obj}')
                values.append(bytes(page[start:end]))
                start = end
            yield obj, page[offset:offset+size], values


def extract(data):
    names, tables, columns = {}, {}, {}
    status = {}
    children, indexes, relations = [], [], []
    texts = defaultdict(dict)
    for obj, row, values in records(data):
        key = u32(row, 4)
        if obj == 1:
            kind = row[8:10].decode('ascii').strip()
            require(key not in names, 'duplicate object ID')
            names[key] = values[0].decode('utf-16le')
            if kind == 'U':
                tables[key] = names[key]
            elif kind in ('TR', 'C', 'D', 'F', 'PK', 'UQ'):
                children.append((key, kind, u32(row, 28)))
                status[key] = u32(row, 16)
        elif obj == 3 and key in tables:
            col = u16(row, 16)
            require((key, col) not in columns, 'duplicate column ID')
            columns[key, col] = (values[0].decode('utf-16le'), TYPES[row[8]], u16(row, 12),
                                 row[14], row[15], row[9], u16(row, 22), u32(row, 24))
        elif obj == 2 and key in tables:
            flags = u32(row, 8)
            if u16(row, 18) in (0, 255) or flags & 0x40:  # heap, LOB, statistics
                continue
            require(len(values[0]) == 32 * u16(row, 28), 'index descriptor size')
            ids = [u16(values[0], n) for n in range(16, len(values[0]), 32)]
            indexes.append((key, values[1].decode('utf-16le'), flags, [c for c in ids if c]))
        elif obj == 14:
            count = u16(row, 18)
            left, right = (struct.unpack(f'<{count}H', v) for v in values)
            relations.append((key, u32(row, 8), left, u32(row, 12), right))
        elif obj == 6 and key in names:
            texts[key][u16(row, 10)] = values[0]

    for obj, expected in {1: 'sysobjects', 2: 'sysindexes', 3: 'syscolumns', 6: 'syscomments',
                          14: 'sysreferences'}.items():
        require(names[obj] == expected, f'wrong catalog {obj}')
    require(set(tables) == {t for t, _ in columns}, 'table without columns')
    require({k for k, kind, _ in children if kind == 'F'} == {r[0] for r in relations}, 'FK count')
    require({(tables[t], names[k]) for k, kind, t in children if kind == 'PK'} ==
            {(tables[t], n) for t, n, flags, _ in indexes if flags & 0x800}, 'primary index mismatch')

    def definition(key):
        parts = texts[key]
        require(parts and sorted(parts) == list(range(1, len(parts)+1)), f'missing definition {names[key]}')
        return b''.join(parts[i] for i in sorted(parts))

    # Verify the FK mask against the system view shipped in each backup.
    view, = [key for key, name in names.items() if name == 'sysconstraints']
    require(b'(status & 256)!=0\t-- CNST_DISABLE' in definition(view), 'unexpected sysconstraints view')
    fields, keys, fks, constraints, enforcement, triggers = [], [], [], [], [], []
    for (table, ordinal), (name, kind, length, prec, scale, state, flags, default) in columns.items():
        fields.append((tables[table], ordinal, name, kind, length, prec, scale, state, flags,
                       names[default] if default else ''))
    for table, name, flags, ids in indexes:
        require(ids, f'empty index {name}')
        keys.append((tables[table], name, int(bool(flags & 0x800)), int(bool(flags & 2)), flags,
                     ','.join(columns[table, c][0] for c in ids)))
    for key, table, left, parent, right in relations:
        for n, (src, dst) in enumerate(zip(left, right), 1):
            fks.append((tables[table], names[key], n, columns[table, src][0],
                        tables[parent], columns[parent, dst][0]))
    for key, kind, table in children:
        if kind in ('F', 'TR'):
            # SQL 2000 uses different bits by object type. See reference/schemas/triggers.md.
            disabled = 0x100 if kind == 'F' else 0x800
            enforcement.append((tables[table], kind, names[key], hex(status[key]),
                                int(not (status[key] & disabled))))
        if kind in ('C', 'D', 'TR'):
            text = definition(key)
            constraints.append((tables[table], kind, names[key], sha256(text).hexdigest(),
                                text.decode('utf-16le') if kind != 'TR' else ''))
            if kind == 'TR':
                # These generated definitions use single-byte Western European text.
                triggers.append((tables[table], names[key], status[key], text.decode('cp1252')))
    return fields, keys, fks, constraints, enforcement, triggers
