# Inventory the Mysticora adjudication engine

Work from `gae/` with `../channing/` as a read-only archive.
Build and run a repeatable local inventory of the engine's VBA modules, identify the latest surviving export of each, and verify whether the February 2008 `Myr_Exe.mdb` contains recoverable source for its entire VBA project.
Stop at source recovery and comparison.
Do not implement the engine yet.

The GAE must reproduce the original engine's behavior, including bugs, wrong results, ordering, side effects and failures.
Use the February 2008 engine as the reference build.
Keep evidence from other builds separate.
Do not consult game documentation, design documents or rules to infer intent, resolve discrepancies or fill gaps.
Preserve the code as found.
If behavior is uncertain, record what would distinguish the alternatives in a future compatibility test.

## Recover the reference build

Read `Myr_Exe.mdb` from `../channing/mysticora.com/mysticora.com/downloads/Myr_Exe.zip` without running macros, opening linked databases or executing archived code.
The expected SHA-256 of the uncompressed MDB is `f362be97e0da7268c2d26ea44e9afcb1018fa82c6007df32f9d24c9c6e5da31e`.
Keep working copies and recovered source local under `gae/`, separate from tracked tools and reports.

A read-only probe found a Jet 3 database.
`mdb-export -b hex` on `MSysModules2` exposes the `Module` blobs.
The `MSysDb` row holds VBA project metadata.
Decode its compressed directory and use the declared module names and count as an independent checklist.
The other rows contain compressed VBA source that `oletools.olevba.decompress_stream` can decode.
Respect stream boundaries: some rows contain trailing data, and the first occurrence of `Attrib` can be in compiled data.
Verify chunk lengths, matching `Attribute VB_Name` declarations, unique names and intact source endings.
Report any missing, duplicate, truncated or undecodable streams by name.
The probe recovered 329 names: 193 forms, 34 reports and 102 other modules.
Derive these counts independently and explain differences.
Distinguish complete VBA source coverage from recovery of queries, macros, form layouts, SQL Server dependencies or proof of runtime equivalence.

## Inventory the historical exports

Scan `../channing/mysproj/Program & Game Mechanics/Code/` recursively, including loose files and dated `Modules_YYYY_MM_DD_NN` directories, and `../channing/mysticora/Code/`.
Check relevant nested archives for additional engine modules.
Record exclusions and unreadable inputs.
Keep the GPU client and unrelated projects out of the engine inventory.
Treat `../channing/mysproj/Backup/Myr_Exe.zip` and `../channing/mysproj/Myr_Exe (do not use!).mdb` as historical comparisons only.

Group by VBA project and case-insensitive declared module name, retaining original spelling, type and path.
Flag uncertain filename-based identities and conflicting variants.
The dated folders are incremental.
Rank exports per module by valid snapshot date and sequence, not by the newest directory or copied filesystem timestamps.
Retain undated and ambiguous candidates with their evidence rather than inventing a winner.
Record raw SHA-256 hashes and provenance for every occurrence, including archive member paths.
Compare raw bytes first and label any encoding or newline-only matches separately.
Keep the latest historical export and the reference MDB version in separate fields.
Never silently substitute one for the other or assume an export-only module belongs in the reference build.

## Deliver and verify

Leave rerunnable tools with exact dependency and run instructions, a deterministic machine-readable inventory, and a short findings report under `gae/`.
Show each module's version history, latest selection and rationale, reference match status, and any unresolved gaps.
Summarize exact matches, formatting differences, substantive differences and modules unique to either side.
Verify that every project directory entry and every candidate file is accounted for.
Check the seven exports in `Modules_2008_02_04_00` against the MDB byte for byte and verify an older-only export such as `morg_player_order_compilation` is still considered.
Run the inventory twice and compare outputs.
Report whether complete VBA extraction succeeded, the evidence, and any remaining blockers.
