# GAE

The best source for the Mysticora game adjudication engine is **`Myr_Exe.mdb`**, supplemented by the exported Visual Basic for Applications (VBA) source code in `mysproj/Program & Game Mechanics/Code/`.

The original engine was implemented in Microsoft Access, with SQL Server providing the game world database.

## 1. The original adjudication engine

There are three copies of the engine in the archive.

| Location under `channing/` | Date | Uncompressed size |
|---|---|---:|
| mysticora.com/mysticora.com/downloads/Myr_Exe.zip | Feb 6, 2008 | 125.7 MiB |
| mysproj/Backup/Myr_Exe.zip | Feb 1, 2006 | 133.4 MiB |
| mysproj/Myr_Exe (do not use!).mdb | Mar 22, 2004 | 66 MiB |

**I would use the February 2008 version as the primary reference.** It is the newest copy I found, and both ZIP archives pass integrity checks.

The original Installation documentation explicitly describes `Myr_Exe.mdb` as the database front-end and simulation routines.

## 2. The readable source code

The most immediately useful discovery is the Code directory, which contains approximately **201 MB of source code and development material**, including dated module exports going back to 2001.

These are plain-text VBA files, so we can study them without installing Microsoft Access.

The latest populated export directory I found is Modules_2008_02_04_00.

| Module | Purpose |
|---|---|
| msim_main.txt | Master simulation process |
| morg_player_order_compilation.txt | Player order compilation |
| morg_player_order_execution.txt | Order execution |
| morg_player_order_code.txt | Individual order implementation code |
| msim_character_actions_training.txt | Character training |
| msim_organizational_actions.txt | Organizational actions |

The dated directories appear to be incremental exports rather than complete snapshots.
We would need to collect the newest available version of each module and compare them against the Access database.

## 3. How the adjudication engine works

I inspected the actual Simulation_Cycle_Main routine.
It establishes the following processing sequence:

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

This is particularly useful because it establishes the actual execution order independently of the design documents.

The engine simulates individual game days, with the master process capable of running multiple simulation cycles.

## 4. The supporting databases

The website downloads directory also contains what appears to be a coordinated distribution of the original game system.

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
| `Design_Documentation.zip` | 2.8 MB | Technical design documentation |
| `Game_World_Documentation.zip` | 6.5 MB | Game world documentation |
| `Rules_Documentation.zip` | 2.4 MB | Game rules |

I would treat `Myr_NM_orig_db.zip` as nearly as important as the engine itself.
The database may contain configuration tables, stored procedures, game constants and other behavior that cannot be recovered from VBA alone.

## 5. Supporting design documents

These documents are already available in the Hugo documentation:

- Simulation Master Process
- Simulation Day Checks Beginning
- Simulation Day Checks End
- Turn Cycle System
- Gamemaster Manual

## My recommendation

If the objective is to reconstruct or reimplement Mysticora, I would use this order of authority:

1. **February 2008 `Myr_Exe.mdb`** for the implemented behavior.
2. **`Myr_NM_orig_db.zip`** for the database schema, configuration and game data.
3. **The exported VBA modules** for readily accessible implementation details.
4. **Historical player turns and reports** for regression tests.
5. **Design documents and rules** for understanding intent and resolving ambiguities.

The distinction between implemented behavior and documented intent matters here.
The project evolved over many years, and some design documents substantially predate the surviving implementation.

The archive looks promising enough that we may be able to reconstruct much of the original adjudication engine directly from its source, rather than reverse-engineering it from the game rules.
