# Mysticora GAE reconstruction

- Match the February 6, 2008 `Myr_Exe.mdb` [reference build](README.md#reference-build), including its bugs, wrong results and failures.
- Fix discrepancies in the GAE, even when the GAE's result seems more reasonable.
- Do not consult game rules, manuals or design documents to infer intent, resolve discrepancies or fill gaps.

## Datastore

- Use SQLite through Go's `database/sql` and `modernc.org/sqlite` for the GAE.
  Keep Access and SQL Server as reference sources only.
- Exercise database behavior against disposable SQLite databases in compatibility tests.
  Use a temporary file when checking persistence across connections.

## Establish expected behavior

- Keep `../channing/` read-only.
  Use the [VBA inventory procedure](inventory-vba.md) to identify reference source and distinguish it from historical exports.
- Prefer reproducible observations from the reference build over interpretations of its code.
  Check the inputs, configuration and build identity before resolving a conflict.
- Trace the relevant VBA routines, Access queries and database operations.
  Use older builds and unverified turns only as leads.
- When evidence is insufficient, record the competing outcomes and the smallest reference run that would distinguish them.
  Leave the behavior unresolved unless the user explicitly approves a variance.
- Approved variance: run parallel order processes sequentially by ascending `id_simulation_process` until [issue #1](https://github.com/mdhender/gae/issues/1) establishes the reference order.
  Preserve the VBA ordering and random draws within each process.

## Test compatibility

- For each reconstructed behavior, add a regression test that cites the reference routine or captured run.
  Distinguish source-derived expectations from observed results.
- Reproduce the starting state, orders, configuration and random inputs.
  Preserve processing order and random draws, including those consumed on failed paths.
- Compare reports, errors and resulting state as well as return values.
  If an order fails after changing a balance, assert both the error and the balance.
- Check VBA and database semantics where they affect outcomes, especially `Null` versus `Empty`, numeric coercion, rounding and error handling.
- Change expected results only for reference evidence or an explicitly approved variance.
  Label variance expectations separately from reference observations.
  Report any differences that remain unverified.

## Validate changes locally

- Run `go test ./...` locally to validate changes.
- This project does not use CI.
  Do not create GitHub Actions workflows or other CI configuration.
- Do not subscribe to CI or workflow results after pushing.

## Markdown style

- Use one line per sentence in Markdown files, including in list items.
  This makes diffs easier to review.
