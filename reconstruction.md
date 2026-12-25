# Reconstruct one observable behavior at a time

Use [the February 6, 2008 VBA](reference/2008-02-06/vba/) for every routine, including forms, reports and error handlers.
Keep these files unchanged.
Make corrections in the GAE, even when the difference looks like a bug in Access.
The [historical comparison](vba-findings.md) explains why mixing exports would change behavior.

## Verify the baseline

The source is the `Myr_Exe.mdb` member of `mysticora.com/mysticora.com/downloads/Myr_Exe.zip` under `../channing/`.
Its SHA-256 is `f362be97e0da7268c2d26ea44e9afcb1018fa82c6007df32f9d24c9c6e5da31e`.
The [manifest](reference/2008-02-06/sources.tsv) covers 101 standard modules, one class, 193 forms and 34 reports.
Preserve Windows-1252 bytes, CRLFs, whitespace and `Attribute` lines.

From `gae/`, verify the files without the archive on macOS:

```sh
awk -F '\t' 'NR>1 { print $4 "  reference/2008-02-06/vba/" $1 }' reference/2008-02-06/sources.tsv | shasum -a 256 -c -
```

To regenerate, follow the [inventory setup](vba-findings.md#reproduce-the-comparison) and run `.amp/in/env/bin/python inventory.py` once to recover the local MDB and modules.
Then run `.amp/in/env/bin/python baseline.py --copy`.
This copies missing files, refuses changed source, restores modification times and rebuilds the dependency indexes.
Omit `--copy` to verify the existing sources and regenerate only the indexes and manifest.

Git does not preserve modification times.
The manifest records `MSysObjects.DateUpdate` for each module or owning form/report, matched by type and name.
This is an object timestamp, not necessarily its last VBA edit.
Jet supplies no time zone.
The script encodes the clock fields as UTC for reproducibility, without inferring the original zone.

## Start with the game row, then advance one day

Follow [Master_Process](reference/2008-02-06/vba/msim_main.txt#L62-L205) in execution order.
The [database inventory](reference/2008-02-06/database.md) identifies the stores and the limits of static tracing.

1. **Capture the entry checks.**
   Start with zero days, a missing game and a game already running.
   Compare the Boolean result, warning path, globals and absence of status writes.
   Then use an idle game and verify the status write before checking unfinished GM tasks.
   This first slice needs the SeaJay game record, not a complete world simulation.
2. **Reproduce preparation.**
   Capture the date, completion flag, previous-day backup result, move files, seed and first random draws.
   Compare a first day, a completed prior day and a retry.
   Force a failed backup in isolation and inspect writes made before the failure.
   Do not assume rollback.
3. **Compile one move.**
   Capture the file order, incoming mail row, player and position, `tfix_order` mapping, both compilation passes, costs, errors and queued rows.
   Resolve the actual routine from the reference data before implementing an order.
   Do not evaluate arbitrary VBA in the GAE.
4. **Run one day end to end.**
   Start with no orders, then a single order and a failing order.
   Compare resets, execution passes, worker assignments, payments, setup imports, report contents, move log and final status.
   Expand to ties, concurrent workers and multiple days only after the first differing step is understood.

## Decide what a passing comparison means

For each case retain the build hash, source routine and lines, before-state of all affected stores, input files, options, clock, locale, random inputs and worker schedule.
Capture return values, prompts, warnings, report bytes, ordered writes and after-state, including partial changes on error.
Mark expectations **source-derived** or **observed**.
A reproducible observation on the same build and inputs takes precedence.

Compare at each boundary rather than only at the end of a turn.
Check `Null`, `Empty`, `Nz`, VBA coercion and rounding, eager expression evaluation, DAO cursor order and `Resume` behavior wherever they affect the result.
For example, test `Get_Money_From` with a valid payer at zero and −1: both paths should return false without a debit, but only the negative amount calls `Simulation_Warning`.
Check the log settings before expecting a stored row.

Use disposable copies for any future Access run.
Isolate mail, website updates, backups, shell commands and shutdown from real services.
Keep the archive read-only.
If a linked schema or runtime is missing, record the competing outcomes and the smallest distinguishing run.
Do not fill gaps from game documentation or other builds.
