# Master_Process starts in SeaJay, not the world database

The first database access in [Master_Process](vba/msim_main.txt#L75-L105) opens a dynaset on `tkey_Mystic_Realms_game` by `id_game`.
Access links that table to **SeaJay.mdb**.
The SQL Server world alone cannot reproduce even the game-status checks.

This inventory uses the February 6 MDB catalog and VBA only.
No archived code ran and no linked store was opened.
[Sim_DB](vba/mstd_current_game_status.txt#L318-L351) caches `CurrentDb` unless replaced.
The destinations below describe the stored links, not a guarantee about a particular run.

## Which stores to reproduce

| Access source | Catalog objects | Static | Report prefix only | Additional order candidates | Role |
|---|---:|---:|---:|---:|---|
| Local Jet tables | 134 | 62 | 53 | 1 | Move staging, worker scratch data, reports; includes seven system tables |
| SeaJay.mdb | 24 | 17 | 0 | 0 | Games, scenarios, positions, players, billing, move log |
| Myr_Setup_front.mdb | 10 | 7 | 0 | 0 | Download status and ID remapping |
| Myr_Pics.mdb | 2 | 1 | 0 | 0 | Picture data |
| Myr_NM1 (ODBC) | 333 | 211 | 0 | 40 | World, order definitions and queue, workers, simulation log |
| Myr_Mail (ODBC) | 8 | 4 | 0 | 0 | Incoming and outgoing messages |
| Myr_Setup (ODBC) | 4 | 2 | 0 | 0 | Setup accounts and positions; VBA also opens this DSN directly |
| Myr_Website (ODBC) | 1 | 1 | 0 | 0 | Move news |
| Named Access queries | 198 | 3 | 0 | 0 | Saved Jet query definitions |

The [object index](objects.tsv) lists all 516 tables and 198 named queries, including objects with no identified caller.
It retains the linked database, foreign name, raw Access flags and query mentions, without connection strings.
`MSysQueries` matched all 1,289 query IDs.
The index excludes 1,091 names beginning with `~`, including embedded control queries.
It does not reconstruct forms or macros.

## Read and write order for one run

| Stage | Source-derived database effects and failure boundaries |
|---|---|
| [Admission](vba/msim_main.txt#L75-L120) | Nonpositive days exit before the game lookup. Missing or busy games exit before writing status. [Set_Game_Simulation_Status](vba/morg_player_order_execution.txt#L112-L126) calls [DSave](vba/mod_database_functionality.txt#L150-L188), which executes an update without checking the affected count. [Get_Scenario](vba/mstd_current_game_status.txt#L62-L90) matches `tfix_database_parameters` against SeaJay scenario names when the cached ID is absent. |
| [GM tasks](vba/msim_main.txt#L447-L474) and optional [mail receipt](vba/msim_main.txt#L489-L518) | The unfinished `tdta_gamemaster_task` count has **no game filter**. The form filter does. A refusal exits the loop. Mail processing can create move files and delete selected `tdta_message` rows joined to `tdta_incoming`. |
| [Preparation](vba/msim_main.txt#L328-L389) | Advance or initialize `dl_current_module_date` and clear `db_current_module_date_updated` before the backup. A false backup result aborts preparation. Copy move files, then persist `Int(Timer * 100)` if the seed is absent, zero or forced. Later iterations force a new seed. [Random_Reset](vba/mstd_math.txt#L646-L656) calls `Rnd(-1)` before `Randomize`. |
| [Compilation](vba/morg_player_order_compilation.txt#L196-L244) | Read `tfix_order`, right-join incoming mail to `ttmp_move_file`, sort creation time then incoming ID descending, and clear `ttmp_move_line`. [Second-pass and billing code](vba/morg_player_order_compilation.txt#L374-L438) revisits `tdta_order_to_be_executed` by position, reads `qsel_Spielteilnehmer` and bills positions. |
| [Day start](vba/msim_day_begin.txt#L75-L110) | Apply ailment losses, delete orders for missing positions, then [rebuild game-specific worker ranges](vba/msim_day_begin.txt#L281-L326) in `tdta_organizational_threads`. Change game status around parallel work. |
| [Execution](vba/morg_player_order_execution.txt#L881-L915) | Reset `fi_simulation_process` on **all** queued orders. [Selection](vba/morg_player_order_execution.txt#L973-L996) restricts by game, date and eligibility, sorting by priority, day and order ID. Run serial pass 1, parallel work using [tdta_simulation_process](vba/morg_player_order_execution.txt#L790-L827), then serial pass 2. Selection order alone does not establish execution order. |
| [Day end](vba/msim_day_end.txt#L252-L300) | Recalculate positions, supply, economy and payments. [Synchronize_Setup_DB](vba/morg_download_setups.txt#L75-L138) updates settings and accounts, downloads setups and stages future downloads. VBA `And` evaluates both operands. Recalculate after downloads, prepare workers, then flush [local results](vba/msim_day_end.txt#L554-L575) to linked tables. |
| [Reports](vba/morg_player_report_generate_all.txt#L117-L161) and [move log](vba/msim_main.txt#L290-L308) | Read positions, cycles and accounts. [Clear report tables](vba/morg_player_report_generate_all.txt#L393-L405) by enumerating all 106 `ttmp_rpt*` tables plus `ttmp_player_main_report`. A false report result skips [Log_Move](vba/msim_main.txt#L740-L764). It otherwise inserts or updates SeaJay’s `tdta_Mystic_Realms_game_move_log` by game and day. Its local error handler warns and exits without returning a failure flag. |
| [Completion](vba/msim_main.txt#L122-L205) | Mark the day updated before the current-day backup. Here a false result only warns. Successful runs with sending enabled release held `tdta_outgoing` rows and [update website news](vba/mod_misc.txt#L793-L829). Restore game status, optionally [update tdta_autosimulation](vba/msim_main.txt#L660-L704). The outer error handler clears the game recordset, warns and resumes next. |

[Simulation_Warning](vba/mstd_error.txt#L80-L165) and [Simulation_Remark](vba/mstd_error.txt#L208-L284) can write `tdta_simulation_log`.
Check game, module date, output settings and record limits before expecting a row.
The [status window](vba/msim_main.txt#L409-L435) counts errors since the run started.

## Follow the evidence, including dynamic calls

1. Look up an object in [references.tsv](references.tsv).
   Each line points to a string literal or the report-prefix rule.
   The three static saved queries are `qsel_Spielteilnehmer` (SeaJay `tkey_Adressen` and `tkey_Spielteilnehmer`), `qsel_character` and `qsel_race` (world `tkey_character` and `tkey_race`, used by [Morality_Of](vba/mstd_game_object.txt#L8079-L8087)).
2. Follow `predecessor` and `call_line` in [procedures.tsv](procedures.tsv) back to the root.
   [baseline.py](../../baseline.py) scans the 101 standard modules for unqualified procedure names outside strings and comments, preferring local definitions.
   It records one shortest candidate path, not every call.
   `static` covers 1,047 procedures and 308 catalog names across possible branches.
   The report-prefix rule adds 53 names without a literal match.
3. Inspect [operations.tsv](operations.tsv) for DAO operations, domain functions, `Eval` and pass-through sites.
   A token is a lead, not proof of a read or write.
   Trace the recordset or assembled SQL in the source.
   `query_mentions` matches catalog tokens in query records, including action targets.
   `catalog` means no match, not unused.
   `-` denotes an absent value.
4. Treat `order-candidate` separately.
   [Compilation](vba/morg_player_order_compilation.txt#L1580-L1637) substitutes `tfix_order.ds_basic_routine`; [execution](vba/morg_player_order_execution.txt#L165-L186) evaluates stored order text through [Eval](vba/morg_player_order_compilation.txt#L930-L953).
   The second scan starts from 72 `myr_` order and 11 expression routines, adding 1,128 procedures and 41 names.
   Only actual mappings, conditions and orders establish which ran.

## Outstanding checks before runtime comparison

- **Data and schema.** Capture linked schemas, keys, defaults, triggers, collation, DSN mappings and a consistent starting snapshot.
  The 51 unresolved name tokens include aliases, partial names and external tables.
  For example, [Download_Positions](vba/morg_download_setups.txt#L1210-L1211) opens setup and remap databases directly.
  Compare a present versus missing `tkey_stp_play_text` and inspect warnings, coat-of-arms ID and download status.
  Absence from the front-end catalog does not establish failure.
- **Backups.** [Backup_All_DBs](vba/mod_database_backup.txt#L533-L590) combines file copies with SQL Server backups of the configured world and a name derived from `Mail_DB.name`.
  [Backup_SQL_Server_DB](vba/mod_database_backup.txt#L665-L704) issues pass-through database and log commands.
  Its handler resumes next, so a SQL error may still yield success.
  Compare a denied SQL backup with a failed file copy on disposable systems; capture status, date, seed and logs.
- **Dynamic paths.** Name matching can include diagnostic text and omit constructed identifiers, qualified calls, form events, SQL callbacks and external routines.
  The project directory references `Myr_Mail.mdb`, `PDF and Mail Library.mde`, `DefaultPrinter.mdb` and DAO 3.51.
  Capture the actual loaded versions, resolved SQL, order dispatch and worker interleaving before claiming coverage.
  A two-game fixture with an unfinished task and queued orders in the other game tests both unfiltered operations above.
