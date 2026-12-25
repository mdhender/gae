# Mysticora Game Adjudication Engine (GAE)

**Behavioral compatibility with the February 6, 2008 build of `Myr_Exe.mdb` defines correctness.**
Given the same starting state, orders, configuration and random inputs, the GAE must reproduce the original engine's results, state changes, reports and failures.
This includes bugs and results that are plainly wrong.

For example, if a failed order consumes resources in the reference build, the GAE must consume those resources too.
A compatibility test should check both the failure and the remaining balance.
Preserve execution order whenever it affects the outcome, including the order of random draws.

Do not consult game rules, design documents or manuals to infer intent, settle discrepancies or fill gaps during reconstruction.
When the evidence is inconclusive, record the uncertainty and describe a test that would distinguish the possible outcomes.

## GAE datastore

The Go engine stores game data in SQLite through `database/sql` and the pure Go driver `modernc.org/sqlite`.
The engine and its compatibility tests run without CGO, Microsoft Access or SQL Server.
The [original schemas](reference/schemas/README.md) guide the SQLite schema. Where database semantics differ, the reference build defines the expected behavior.

## Reference build

The original engine runs Visual Basic for Applications (VBA) in Microsoft Access and stores the game world in SQL Server.
The [VBA inventory](vba-findings.md) identified four copies of the engine under `../channing/`.

| Location under `channing/` | Date | Uncompressed size |
|---|---|---:|
| mysticora.com/mysticora.com/downloads/Myr_Exe.zip | Feb 6, 2008 | 125.7 MiB |
| mysproj/Backup/Myr_Exe.zip | Feb 1, 2006 | 133.4 MiB |
| mysproj/Backup/Mys2005109.zip (`Myr_Exe.mdb` member) | Oct 9, 2005 | 57.2 MiB |
| mysproj/Myr_Exe (do not use!).mdb | Mar 22, 2004 | 66 MiB |

Use the 2004, 2005 and 2006 builds for historical comparison only.
If a historical turn or report disagrees with the reference build, check its provenance before treating it as a regression test.

## VBA source

Use the [329 recovered modules](reference/2008-02-06/vba/) from the reference database as the source baseline.
Start with the [reconstruction strategy](reconstruction.md) and the [database dependencies of `Master_Process`](reference/2008-02-06/database.md).
The [source manifest](reference/2008-02-06/sources.tsv) records each Access object’s update time and source hash.

| Module | Purpose |
|---|---|
| msim_main.txt | Master simulation process |
| morg_player_order_compilation.txt | Player order compilation |
| morg_player_order_execution.txt | Order execution |
| morg_player_order_code.txt | Individual order implementation code |
| msim_character_actions_training.txt | Character training |
| msim_organizational_actions.txt | Organizational actions |

The dated directories contain incremental exports.
Compare each module with its counterpart in the reference database before relying on it.
The latest surviving text export may differ from the code the reference build ran.

## Simulation order

`Master_Process` can run multiple game days.
For each day, `Simulation_Cycle_Main` calls these routines in order:

```diagram
              Master_Process
                    │
                    ▼
         Simulation_Cycle_Main
                    │
                    ▼
       Simulation_Cycle_Preparation
                    │
                    ▼
             Compile_Moves
                    │
                    ▼
    Beginning_of_Simulation_Day_Resets
                    │
                    ▼
          Execute_Orders_Main
                    │
                    ▼
       End_of_Simulation_Day_Checks
                    │
                    ▼
       Generate_All_Player_Reports
                    │
                    ▼
                Log_Move
```

## Supporting databases

The [schema inventory](reference/schemas/README.md) maps engine tables to archived catalogs and records where they disagree.

The following archives are in `../channing/mysticora.com/mysticora.com/downloads/`.

| Archive | Size | Purpose |
|---|---:|---|
| `Myr_Exe.zip` | 36 MB | Simulation engine |
| `Myr_NM_orig_db.zip` | 37 MB | Original game world database |
| `Myr_Pics.zip` | 15 MB | Game pictures |
| `Myr_Mail.zip` | 3 MB | Mail processing application |
| `Myr_Mail_db.zip` | 1.8 MB | Mail database |
| `Myr_Setup_front.zip` | 1.2 MB | Player setup application |
| `SeaJay.zip` | 272 KB | Company, player and game administration |
| `Myr_Restore_Game.zip` | 98 KB | Game restoration utility |

VBA source alone may not explain every outcome.
Trace the queries, configuration and database operations the reference build uses when establishing expected results.
