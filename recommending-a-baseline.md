# Recommending a Baseline

**I recommend using the complete February 6, 2008 MDB extraction as the sole source baseline for reconstruction.**
The three substantive differences reinforce that choice.

## Review of the three differences

### 1. `msim_economy` — behaviorally significant

The latest historical export is from November 25, 2004.

| Behavior | Historical export | February 2008 MDB |
|---|---|---|
| Payment of zero | `Stop`, then warning if resumed | Returns `False` silently |
| Negative payment | `Stop`, then warning if resumed | Warns and returns `False` |
| Empty estate productivity recordset | Generic warning | Warning includes estate ID |

The payment differences are particularly important because `Get_Money_From` is called throughout the engine, including harbor fees and criminal fines.

Both the 2005 and 2006 MDBs match the 2008 version byte for byte.
The historical export demonstrably predates these changes.

**Recommendation:** Use the MDB version.
This is also a good early compatibility test candidate.

### 2. `morg_download_setups` — significant failure-path difference

The latest historical export is from January 6, 2008.

In `Download_Coat_of_Arms`, the reference version:

- Comments out an executable `Stop`.
- Adds a comment documenting a missing `tkey_stp_play_text` table or query.
- Adds a seemingly unreachable `Resume` after the existing error-handler resume statement.

The important finding is in the calling routine.
If the lookup fails and the error handler completes normally, the function returns the default `Long` value of zero.
The caller can then update the position and mark the download successful.

That is precisely the kind of potentially incorrect behavior the reconstruction must preserve.

**Recommendation:** Use the MDB version.
Verify the missing-table path against an isolated reference run before establishing its expected database effects.

### 3. `mod_temp` — additional diagnostic routine

The latest historical export is from November 25, 2004.

The reference adds a 16-line procedure, monster_threats, which reads a recordset named `xx`, calculates character threat levels, prints them and updates the records.

Neither the 2005 nor 2006 MDB contains this addition.
I found no callers elsewhere in the recovered VBA project.

**Recommendation:** Retain the MDB source, but defer reconstruction of this routine until evidence establishes that it participates in adjudication.
Access macros or other external callers remain unverified.

## Recommended source baseline

| Source | Role |
|---|---|
| February 2008 MDB extraction | Authoritative reconstruction source |
| February 2006 MDB | Historical comparison |
| October 2005 MDB | Historical comparison |
| March 2004 MDB | Historical comparison |
| Dated text exports | Change history and corroboration |
| Undated exports | Investigative evidence only |

I would **not assemble a composite source tree** from the historical exports.
None of the three differing reference modules has a byte-identical counterpart anywhere in the historical text inventory.

## Where I would begin

Start with msim_main.txt, specifically `Master_Process` and `Simulation_Cycle_Main`, and trace their dependencies outward.

The following four modules have the additional advantage of matching their latest historical exports exactly:

| Module | Responsibility |
|---|---|
| `msim_main` | Simulation orchestration |
| `morg_player_order_compilation` | Order compilation |
| `morg_player_order_execution` | Order execution |
| `mstd_error` | Error handling and simulation logging |

Before implementing Go code, I would inventory the Access queries, linked tables and SQL Server dependencies reachable from those entry points.
We now have strong evidence for complete VBA source coverage.
Database behavior is the next significant uncertainty.

All behavioral conclusions above are source-derived, not runtime observations.
