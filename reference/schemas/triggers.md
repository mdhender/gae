# SQL Server triggers and game state

Both world backups contain the same 707 triggers on 305 tables.
Their 3,239 steps check references, propagate keys or delete related rows.
None directly computes combat, payments, movement costs or other game results.
The triggers can still change which orders run, what history survives and whether an entire transaction rolls back.
The May 2008 mail backup contains no triggers.

These are **source-derived effects from the October 2005 and May 2008 backups**.
The February engine caches table definitions, not the active server's trigger configuration.
No archived SQL ran.

## One order can affect four other tables

[Day start](../2008-02-06/vba/msim_day_begin.txt#L75-L89) deletes orders for positions that no longer exist.
The [order delete trigger](sql-trigger-effects.tsv#L104-L106) deletes matching `tdta_teach`, `tdta_train` and `tdta_movement` rows, in that order, by `fi_order_to_be_executed`.
If nested triggers run, [deleting a teaching row](sql-trigger-effects.tsv#L212) also deletes `tdta_teacher_restrictions` by **teacher**, without an order predicate.
The VBA logs the DAO affected count; it does not count these tables itself.

[Execute_Orders_Main](../2008-02-06/vba/morg_player_order_execution.txt#L893-L900) then sets `fi_simulation_process=0` on every queued order, despite a comment saying Null.
The [first update check](sql-trigger-effects.tsv#L111) requires a matching `tdta_simulation_process.id_simulation_process` for every updated row.
With a nonempty queue and no process 0, the trigger requests error 44446 and rollback if the statement reaches it.
If DAO raises an error here, the [handler](../2008-02-06/vba/morg_player_order_execution.txt#L915-L922) warns and exits this routine before either order selection.
The archive does not establish the presence of process 0 in the reference run.

## Deletion can mix cleanup and refusal

| Deleted row | Direct deletes in the trigger source | References that can block deletion |
|---|---|---|
| [Report](sql-trigger-effects.tsv#L118-L130) | Nine steps, including map sightings, explored areas and character links | Travel, queued order execution, dungeon adventure or building bookkeeping reports |
| [Building](sql-trigger-effects.tsv#L1062-L1078) | Hidden-place knowledge, report links and character duties targeting the building | Fourteen checks, including traps, dungeons and groups |
| [Character](sql-trigger-effects.tsv#L1124-L1191) | Four triggers contain 43 delete statements, including skills, item links, savings and loans | Twenty-five checks, including title holders and soldier representation |

These counts describe statements, not unique tables or committed rows.
For example, the report trigger deletes two link sets before checking travel reports.
It issues `ROLLBACK TRANSACTION` on a match and has no `RETURN` there.
SQL Server can continue the trigger after rollback; later writes need separate observation.
Do not model a rejection as a guaranteed early return or assume all cleanup persisted.

## Reading the trigger inventory

Find the source table and event in [sql-triggers.tsv](sql-triggers.tsv), then follow `trigger` and numeric `step` in [sql-trigger-effects.tsv](sql-trigger-effects.tsv).
Step order applies within one trigger only.
The names of sibling triggers do not establish their firing order.
Pair `columns` with `target_columns` positionally.
All pairs must match.
For updates, any column in `update_of` activates the step when named in the statement, even if its value stays the same.

| Event | Triggers | Checks with rollback | Direct writes |
|---|---:|---|---|
| INSERT | 255 | 807 parent checks (44447) | None |
| UPDATE | 316 | 811 parent checks and 3 restrictions (44446) | 808 key propagations |
| DELETE | 136 | 596 restrictions (44445) | 214 child deletes |

- `require` compares the number of `inserted` rows with the count after joining the target.
   A mismatch raises the listed error and rolls back the transaction.
   A Null equality does not supply a match.
- `require-if-not-null` adds a scalar `IS NOT NULL` test on the inserted field.
   Only the building insert uses it.
- `restrict` raises the listed error and rolls back if any target row matches a key in `deleted`, the old row set.
- `delete` removes all target rows matching old keys.
- `propagate` matches targets to old keys and assigns the corresponding columns from `inserted`.
   None of the 808 statements pairs individual old rows with new rows.
   A multi-row statement can supply several candidate new keys to a target.
   Do not infer a one-to-one mapping.

## Cases a foreign-key-only implementation would miss

- [Building bookkeeping](sql-trigger-effects.tsv#L1091) exempts a single Null on insert.
  The scalar `SELECT fi_bookkeeping FROM inserted` can fail for multiple rows.
  The [update check](sql-trigger-effects.tsv#L1122) has no Null exemption.
  Neither version's building triggers check `fi_creation_origin`.
- [Spell symbol priorities](sql-trigger-effects.tsv#L2233-L2235) use `UPDATE(fi_method_priority)` for three checks.
  Changing only `fi_max_gob_count_priority` or `fi_effect_radius_priority` does not activate its corresponding trigger check.
  Both fields also have native foreign keys.
- [Order constants](sql-trigger-effects.tsv#L2947-L2950) retain checks on both order and constant IDs in May even though the two matching 2005 foreign keys are absent.
  Eight steps across the child and both parent tables still use those relationships.
- Two steps lack matching foreign keys in either snapshot: [character ID checks itself](sql-trigger-effects.tsv#L1295) and [item ID propagates to itself](sql-trigger-effects.tsv#L1733).
  Neither names a separate child table.

## What the backups establish

The [extractor](../../tools/triggers.py) reads the definitions assembled from `syscomments` by [schema_inventory.py](../../schema_inventory.py).
It reconstructs each complete SQL block from its joins, guards, assignments and error clause, rejects unmatched syntax, and checks all columns in both catalogs.
The [raw hashes](sql-constraints.tsv) agree for 702 definitions.
Three building definitions differ only in outer whitespace.
Two `trel_setup_game_object` headers change from `[trel_setup_game_object]` to `dbo.trel_setup_game_object`.
All bodies agree after trimming outer whitespace.
Only [the building insert](sql-triggers.tsv#L257) changes raw `sysobjects` status.
The inventory records those words without inferring activation.

The `fk_2005` and `fk_2008` columns match [native relationships](sql-relations.tsv) by both tables and the complete column mapping.
A dash means no match.
3,229 steps match a foreign key in both snapshots.
A match alone says nothing about enforcement.
These are `FOR` triggers.
An enforced constraint can reject a statement before the trigger runs, or a native cascade can already have changed its targets.

## Smallest reference checks

Use an isolated copy of the February installation.
Record enabled constraints, cascade settings, trigger order, nesting and recursion before each test.
Capture server errors, DAO errors, warnings, affected counts and all relevant rows before and after, including writes after rollback.

1. Delete one orphaned order with a teaching row and teacher restriction.
   Compare with an order that has no dependents.
   Check for refusal, direct cleanup and nested cleanup separately.
2. Reset one queued order with and without process 0.
   Record whether selection begins and which error reaches VBA.
3. Delete a report linked to a building, a travel record and a character.
   The travel check sits between the two link deletions.
   Inspect both links and the report afterward.
4. Insert a building with Null bookkeeping, then update the column to Null.
   Repeat the insert as one two-row statement.
   Distinguish native constraints, trigger errors and scalar-subquery failure.
