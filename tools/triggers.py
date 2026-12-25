"""Inventory the generated SQL Server triggers, rejecting unrecognized statements."""
import re
from collections import defaultdict

from .sql2000 import require


def parse(table, name, text):
    header, *blocks = re.split(r'/\*.*?\*/', ' '.join(text.split()))
    match = re.fullmatch(r'CREATE TRIGGER (\w+) ON (?:dbo\.(\w+)|\[(\w+)\]) '
                         r'FOR (INSERT|UPDATE|DELETE) AS SET NOCOUNT ON', header.strip())
    require(match and match[1] == name and (match[2] or match[3]) == table and blocks, name)
    event = match[4]
    effects = []
    for ordinal, block in enumerate(blocks, 1):
        # Extract the join and reconstruct the *whole* statement. A new predicate,
        # assignment, guard or side effect must not silently fit an existing category.
        block = block.strip()
        parents = re.findall(r'(\w+)\.(\w+) = inserted\.(\w+)', block)
        children = re.findall(r'deleted\.(\w+) = (\w+)\.(\w+)', block)
        error = re.search(r"RAISERROR (\d+) ('(?:''|[^'])*') ROLLBACK TRANSACTION", block)
        code = error[1] if error else ''
        if children:
            target = children[0][1]
            pairs = [(src, dst) for src, _, dst in children]
            join = ' AND '.join(f'deleted.{src} = {target}.{dst}' for src, dst in pairs)
            if error:
                action = 'restrict'
                sql = f'IF (SELECT COUNT(*) FROM deleted, {target} WHERE ({join})) > 0'
            elif event == 'DELETE':
                action = 'delete'
                sql = f'DELETE {target} FROM deleted, {target} WHERE {join}'
            else:
                action = 'propagate'
                setters = ' , '.join(f'{target}.{dst} = inserted.{src}' for src, dst in pairs)
                sql = f'UPDATE {target} SET {setters} FROM {target}, deleted, inserted WHERE {join}'
        else:
            require(parents and error, f'{name}:{ordinal} missing join or error')
            target = parents[0][0]
            pairs = [(src, dst) for _, dst, src in parents]
            join = ' AND '.join(f'{target}.{dst} = inserted.{src}' for src, dst in pairs)
            test = f'(SELECT COUNT(*) FROM inserted) != (SELECT COUNT(*) FROM {target}, inserted WHERE ({join}))'
            if 'IS NOT NULL' in block:
                action = 'require-if-not-null'
                sql = f'IF ({test} AND ((SELECT {pairs[0][0]} FROM inserted) IS NOT NULL))'
            else:
                action = 'require'
                sql = f'IF {test}'
        if error:
            sql += f' BEGIN {error[0]} END'
        # UPDATE() can test a different column from the one in the join.
        guards = re.findall(r'UPDATE\((\w+)\)', block)
        if event == 'UPDATE':
            guard = ' OR '.join(f'UPDATE({col})' for col in guards)
            sql = f'IF {guard} BEGIN {sql} END'
        require(block == sql, f'unrecognized SQL: {name}:{ordinal}: {block}')
        effects.append((ordinal, guards, action, target, tuple(pairs), code))
    return event, effects


def inventory(rows, definitions):
    snapshots = ('NM1-2005', 'NM_orig-2008')
    require(not definitions['Mail-2008'], 'unexpected mail triggers')
    old, new = ({(t, n): (status, text) for t, n, status, text in definitions[s]} for s in snapshots)
    require(old.keys() == new.keys(), 'trigger sets differ')
    fields = {(s, t, col) for s, t, _, col, *_ in rows['sql-columns']}
    relations = defaultdict(list)
    for s, child, fk, _, col, parent, ref in rows['sql-relations']:
        relations[s, child, parent, fk].append((col, ref))
    keys = defaultdict(list)
    for (s, child, parent, fk), pairs in relations.items():
        keys[s, child, parent, frozenset(pairs)].append(fk)

    triggers, effects = [], []
    fk_steps = defaultdict(list)
    for (table, name), (status, text) in new.items():
        previous, original = old[table, name]
        event, steps = parse(table, name, text)
        require(parse(table, name, original) == (event, steps), f'changed effects: {name}')
        a, b = original.strip(), text.strip()
        require(a.split(' AS', 1)[1] == b.split(' AS', 1)[1], f'changed body: {name}')
        change = 'identical' if text == original else 'whitespace' if a == b else 'table-qualification'
        triggers.append((table, event, name, len(steps), change, hex(previous), hex(status)))
        for ordinal, guards, action, target, pairs, code in steps:
            src, dst = zip(*pairs)
            matches = []
            for s in snapshots:
                require(all((s, table, col) in fields for col in guards), f'unknown guard: {name}:{ordinal}')
                for left, right in pairs:
                    require((s, table, left) in fields and (s, target, right) in fields,
                            f'unknown column: {s} {name}:{ordinal} {left} {right}')
                if action.startswith('require'):
                    key = s, table, target, frozenset(pairs)
                else:
                    key = s, target, table, frozenset(zip(dst, src))
                for fk in keys[key]:
                    fk_steps[s, fk].append(f'{name}:{ordinal}')
                matches.append(','.join(sorted(keys[key])))
            effects.append((table, event, name, ordinal, ','.join(guards), action, ','.join(src),
                            target, ','.join(dst), code, *matches))
    return triggers, effects, fk_steps
