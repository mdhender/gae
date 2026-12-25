# Mysticora VBA inventory

**All 329 reference modules yielded intact source** (10,474,649 bytes).
The February 6, 2008 MDB matched the [required SHA-256](inventory-vba.md#recover-the-reference-build).
Its `MSysDb` directory declared 193 forms, 34 reports, 101 standard modules and one class (`mcls_file_dialog`).
These agree with the probe's 102 other modules.
No names were missing, duplicated, truncated or undecodable.

The extractor matched the directory against `MSysModules2` by name, then used each directory offset inside the length-delimited `_VBA_MODULE` stream.
Twelve rows had additional streams.
Every compressed chunk fit its boundary, every source had one matching `Attribute VB_Name` and a final CRLF, and the last nonblank lines were complete procedure or type endings, declarations or a commented `End Sub`.

## Three latest exports contain different code

| Latest declared export vs. reference | Names |
|---|---:|
| Byte-identical | 96 |
| Encoding or newline only | 0 |
| `vbCrLf` vs. `vbCRLF` only (`mod_file`, `mod_SQL_server_switch`) | 2 |
| Other code differences | 3 |
| Reference without a declared export | 228 |
| Declared export without a reference entry | 18 |

All seven February 4 exports matched byte for byte.
`morg_player_order_compilation` last appeared January 6, 2008 and also matched.
The reference adds `monster_threats` in `mod_temp`, comments out a `Stop` in `morg_download_setups`, and changes nonpositive payment handling in `msim_economy`.
To check the latter at runtime, call `Get_Money_From` with a valid payer and amounts 0 and −1 on identical copies.
Capture stops, warnings, return values and balances.
The reference source predicts a warning only for −1; the export contains a `Stop` and an unconditional warning in that branch.

## How to read the inventory

[inventory.json](inventory.json) groups engine candidates under `modules` by case-folded name.
Each `history` entry records original spelling, identity evidence, type, raw SHA-256, path relative to `channing/` (`!` separates ZIP members), and comparison.
`latest` points to the highest valid snapshot date and sequence for that declaration.
`reference` holds the MDB version separately.
`conflicts` lists ranks with differing hashes, including undated variants.
ZIP times are evidence only.
No filesystem times enter the ranking.

The two Code trees contained 2,073 files and 207 non-directory ZIP members, all readable.
Of 1,959 declared exports, 1,767 came from 104 snapshot folders (41 empty), 110 were loose and 82 were alongside `qsel_text.mdb`.
The latter database itself declares zero modules.
Ten export-only names have dated versions; eight have only undated declarations.
None establish membership in the reference.

Another 48 candidates rely on comments or filenames.
They cannot win a selection.
They include possible copies of `Form_fdlg_spell_effect` and `mcls_file_dialog` and 23 names with no confirmed identity on either side.
The 273 `excluded` records cover containers, separate projects and non-module files.
The GPU client lies outside both roots.
`myr_new_main_form` has its own two-module project; its `Form_fmnu_open` differs from the reference.

`builds` keeps the [historical MDBs](README.md#reference-build) separate.
The 2004, 2005 and 2006 builds yielded 327, 328 and 329 modules respectively, with 14, 305 and 307 byte matches.
The 2005 backup has two `MSysDb` rows (1190 and 1193).
Their directory hashes differ, but both give the same project, names, types and source offsets.

## Reproduce the comparison

From `gae/`, use Python 3.15.3 and MDB Tools 1.0.1 (`mdb-export` on PATH).
The script reads `../channing/` without running VBA or opening linked databases.
It overwrites `inventory.json` and writes local MDBs, decoded directories and unchanged Windows-1252 source under `.amp/in/vba/<build>/`.

```sh
exclude=$(git rev-parse --git-path info/exclude)
grep -qxF '/.amp/in/' "$exclude" || echo '/.amp/in/' >> "$exclude"
python3 -m venv .amp/in/env
.amp/in/env/bin/python -m pip install -r requirements-vba.txt
.amp/in/env/bin/python inventory.py
cp inventory.json .amp/in/first.json
.amp/in/env/bin/python inventory.py
cmp .amp/in/first.json inventory.json
```

Two runs produced identical JSON and identical hashes for all 1,328 local output files.
No source recovery blockers remain.
This comparison does not recover Access queries, macros, layouts or SQL Server dependencies, or demonstrate runtime equivalence.
