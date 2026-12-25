# Supporting database schemas

Use the **June 2008 SeaJay** catalog for administration tables and the **February engine's cached Myr_NM1 links** for the world tables visible to VBA.
Neither world backup matches the engine exactly.
These are offline catalog findings.
Both world catalogs indicate [all 707 triggers were enabled, but most native foreign keys were disabled](triggers.md#which-objects-were-enabled).
No reference run has established which server constraints, triggers or data were active in February.

[Coverage](coverage.tsv) maps all 509 non-system tables in the [engine inventory](../2008-02-06/objects.tsv) to field definitions.
The `evidence` column carries forward the [Master_Process analysis](../2008-02-06/database.md).
A table's presence alone does not establish that a turn uses it.
Each Myr_NM1 table appears twice, once per comparison.

## SeaJay: the engine agrees with the June field order

The engine links 24 tables (340 fields) out of 26 (397 fields) in the June 4 download.
Both SeaJay copies agree on the linked field names, types, sizes, AutoNumber flags, required and empty-string properties, defaults, validation rules and ordered primary keys.
Only `tkey_Mystic_Realms_game` differs in field order: `dl_entry_date_auto_increment` moved from position 85 in 2006 to 14 in 2008.

The engine's `MSysObjects.Lv` property data contains the first occurrences of all 86 game field names in June order.
Only two other SeaJay links have this data: `tkey_Mystic_Realms_position` (48 names) and `trel_Mystic_Realms_position_x_file_format` (4).
Both orders match both copies.
This supports the June layout without dating its contents to February.

For turn processing, start at `tkey_Mystic_Realms_game.id_game`.
Its `fi_simulation_status` references `tfix_Mystic_Realms_simulation_status.id_simulation_status`.
The primary key of `tdta_Mystic_Realms_game_move_log` is `(fi_game, dl_game_date)`.

## Myr_NM1: the two backups disagree with different fields

The engine caches 333 ODBC tables and 2,964 fields.
Both SQL Server backups contain all 333 tables plus `dtproperties`.
Both match the ordered primary key columns and relative order of shared fields.

| Catalog | Foreign keys | Triggers | Difference from the engine |
|---|---:|---:|---|
| `NM1-2005`, October 9 | 850 | 707 | `trel_setup_game_object.dm_special_rule` and `dm_special_rule_german` are `ntext`; the engine caches `text`. |
| `NM_orig-2008`, May 11 | 847 | 707 | `tkey_building.fi_creation_origin` is absent. The engine caches it as `smallint` at ordinal 3. |

The [setup importer](../2008-02-06/vba/morg_download_setups.txt#L2272) writes `rs_building!fi_creation_origin`.
The 2005 column has default `(1)` and references `tfix_creation_origin.id_creation_origin`.
Preserve the field when tracing the importer.
Do not assume the older default or foreign key applied in February.
Five trigger definitions have different hashes, but [all 707 trigger bodies agree](triggers.md) after trimming outer whitespace.

To resolve the building discrepancy, capture the linked field list and import one setup that creates one building on a known February installation.
Record the assigned value, any DAO/ODBC error and the persisted row or rollback.
For the two text fields, capture the native column types and round-trip a character outside the server code page through the reference link.
A cached type alone cannot establish conversion behavior.

## Reading the inventory

[Snapshots](snapshots.tsv) identifies the archive relative to `../channing/`, member after `!`, ZIP timestamp (no time zone), SHA-256 of the uncompressed member and catalog totals.
Jet counts include local and cached ODBC definitions, excluding system tables and links to other MDBs.
The engine has 127 local tables.
Its remaining links outside SeaJay and Myr_NM1 point to Myr_Setup_front (10), Myr_Mail (8), Myr_Setup (4), Myr_Pics (2) and Myr_Website (1).
The mail front end is included separately.
The 2020 website dump is later comparison evidence only.

Join files on `snapshot` and `table`.
A dash marks an absent or inapplicable value; it does not establish `False`, `Null` or an empty string.

| Files | Contents |
|---|---|
| [Jet columns](jet-columns.tsv), [indexes](jet-indexes.tsv), [relations](jet-relations.tsv) | One-based fields, libmdb sizes and escaped properties, index flags and directions, zero-based relationship positions. `RmtInfoLong` supplies the ODBC type, width and scale as three little-endian 16-bit values per field. Width is driver metadata, not storage bytes. Four mail account defaults are withheld. |
| [SQL columns](sql-columns.tsv), [indexes](sql-indexes.tsv), [relations](sql-relations.tsv) | Native column IDs, storage bytes, precision, scale, raw status fields, default object names, index columns and one-based foreign key positions. Column IDs can have gaps. |
| [SQL constraints](sql-constraints.tsv) | Checks (`C`), defaults (`D`) and triggers (`TR`). Hashes cover concatenated `syscomments` bytes. Only checks and defaults include expression text. |
| [SQL triggers](sql-triggers.tsv), [ordered effects](sql-trigger-effects.tsv) | Events, definition differences, catalog status, update guards, joins, writes, rollback errors and matching foreign keys in each world backup. |
| [SQL enforcement](sql-enforcement.tsv) | One row per trigger or foreign key per backup, with raw status, inferred enabled state and matching trigger steps for each key. |
| [MySQL columns](mysql-columns.tsv), [keys](mysql-keys.tsv) | Field definitions, storage engines, keys and constraints from dump DDL. No inserts or current counters. |

[Differences](differences.tsv) compares names case-insensitively and checks shared field order.
Jet comparisons also check the field properties listed above.
SQL Server comparisons check types and character widths for `char`, `varchar` and `nvarchar`.
Both check primary key column order, excluding sort direction. 
MySQL comparisons check only field names and order.
Zero differences does not establish identical constraints or runtime behavior.
Three engine non-primary indexes have no readable key columns in libmdb: one each on `tdta_order_to_be_executed`, `tdta_spell_in_effect` and `tfix_character_trait`.

## Regeneration

From the repository root with the original archives and tracked baseline present, run `python3 -B schema_inventory.py`.
The extractor needs Python 3.11+, `mdb-export`, `pkg-config`, a C compiler and libmdb (tested with MDB Tools 1.0.1).
Keep `.amp/in/` excluded locally: `.amp/in/schema/` holds working MDB copies and the compiled reader.

The [Jet reader](../../tools/jet_schema.c) reads table definitions without following links.
The [SQL Server 2000 reader](../../tools/sql2000.py) targets these three full backups only.
It repairs torn-page marker bits in memory, follows catalog page chains, checks back pointers and excludes disconnected pages.
It does not restore a database or replay its transaction log.
The extracts describe physical catalog records, not a verified transaction-consistent server state.
