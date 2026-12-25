// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import "fmt"

// msim_main.Simulation_Cycle_Main step 3, through msim_day_begin's
// Set_Game_Simulation_Status immediately before Execute_Parallel_Day_Begin_Threads.
func (e *Engine) beginDayResets(result *MasterResult) error {
	const proc = "msim_day_begin: Beginning_of_Simulation_Day_Resets"
	e.statusText = "Beginning-of-day Resets (cycle 1)"
	if err := e.simulationLog(e.ModuleDate, false, "msim_main: Simulation_Cycle_Main", e.statusText); err != nil {
		return err
	}
	if err := e.appendRemark(proc, "Beginning_of_Simulation_Day_Resets"); err != nil {
		return err
	}

	// Apply_Health_And_Fatigue_Loss_By_Ailments (891-939) comments out
	// both saves and the +1, leaving duration assigned to itself. A Null
	// assigned to either Double fails before that row's Edit. The
	// character query's OR bypasses the game filter for health loss.
	for _, pass := range []struct{ query, update string }{
		{`SELECT r.rowid, c.dd_current_freshness-a.dn_fatigue_reduction IS NULL OR c.dd_current_health-a.dn_health_loss*r.di_multiple_application IS NULL
		FROM tkey_character c JOIN trel_character_x_ailment r ON r.fi_character=c.id_character
		JOIN tfix_ailment a ON a.id_ailment=r.fi_ailment
		WHERE r.db_momentarily_ineffective=0 AND
		((c.cf_physical_game=?1 AND a.dn_fatigue_reduction>0) OR a.dn_health_loss*r.di_multiple_application>0)
		ORDER BY c.id_character`, `UPDATE trel_character_x_ailment SET dl_ailment_duration=dl_ailment_duration WHERE rowid=?`},
		{`SELECT r.rowid, s.dn_freshness-a.dn_fatigue_reduction IS NULL OR s.dn_unwounded-a.dn_health_loss IS NULL
		FROM tkey_soldier_unit s JOIN tkey_group g ON g.id_group=s.fi_group
		JOIN trel_soldier_unit_x_ailment r ON r.fi_soldier_unit=s.id_soldier_unit
		JOIN tfix_ailment a ON a.id_ailment=r.fi_ailment
		WHERE g.cf_physical_game=?1 AND r.db_momentarily_ineffective=0 AND
		(a.dn_fatigue_reduction>0 OR a.dn_health_loss>0)
		ORDER BY s.id_soldier_unit`, `UPDATE trel_soldier_unit_x_ailment SET dl_ailment_duration=dl_ailment_duration WHERE rowid=?`},
	} {
		rows, err := e.DB.Query(pass.query, e.CurrentGame)
		if err != nil {
			return err
		}
		// Release the single SQLite connection before replaying the edits.
		var ids []int64
		var invalid bool
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id, &invalid); err != nil {
				rows.Close()
				return err
			}
			if invalid {
				break
			}
			ids = append(ids, id)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := e.DB.Exec(pass.update, id); err != nil {
				return err
			}
		}
		if invalid {
			result.Warning = "Invalid use of Null"
			_, err := e.writeSimulationLog(e.ModuleDate, true, proc, result.Warning, 94)
			return err
		}
	}

	// The reference deletes across games, testing position alone.
	deleted, err := e.DB.Exec(`DELETE FROM tdta_order_to_be_executed
		WHERE fi_position NOT IN (SELECT id_position FROM tkey_Mystic_Realms_position)`)
	if err != nil {
		return err
	}
	n, err := deleted.RowsAffected()
	if err != nil {
		return err
	}
	if n > 0 {
		if err := e.appendRemark(proc, fmt.Sprintf("Deleted %d order(s) because they belonged to positions that do not exist anymore.", n)); err != nil {
			return err
		}
	}

	// Prepare_Parallel_Execution_Threads (281-359) clears every status for
	// this game. Move 1000 from the first row includes 1001 IDs per range.
	if _, err := e.DB.Exec(`DELETE FROM tdta_organizational_threads WHERE fi_game=?`, e.CurrentGame); err != nil {
		return err
	}
	_, err = e.DB.Exec(`WITH objects(kind,id) AS (
		SELECT 6,id_character FROM tkey_character WHERE id_character>0 AND cf_ordering_game=?1
		UNION ALL
		SELECT 25,id_soldier_unit FROM tkey_soldier_unit JOIN tkey_group ON id_group=fi_group
		WHERE id_soldier_unit>0 AND cf_ordering_game=?1
	), numbered AS (
		SELECT kind,id,(row_number() OVER (PARTITION BY kind ORDER BY id)-1)/1001 AS batch FROM objects
	)
	INSERT INTO tdta_organizational_threads(fi_game,fi_Mystic_Realms_simulation_status,fi_gobject_type,dl_lower_bound,dl_upper_bound)
	SELECT ?1,3,kind,min(id),max(id) FROM numbered GROUP BY kind,batch ORDER BY kind,batch`, e.CurrentGame)
	if err != nil {
		return err
	}
	_, err = e.DB.Exec(`UPDATE tkey_Mystic_Realms_game SET fi_simulation_status=3 WHERE id_game=?`, e.CurrentGame)
	return err
}
