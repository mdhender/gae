// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"database/sql"
	"fmt"
)

// Execute_Parallel_Orders requeries after the first serial half. Assign all
// orders before testing any conditions or changing the simulation status.
func (c *simulationCycle) executeParallel() error {
	orders, err := c.executableOrders(true, 0)
	if err != nil {
		return err
	}
	threads := make(map[location]int)
	var process int
	for _, o := range orders {
		area, err := c.parallelArea(o)
		if err != nil {
			return err
		}
		if area.kind == 0 {
			continue
		}
		process = threads[area]
		if process == 0 {
			err := c.DB.QueryRow(`INSERT INTO tdta_simulation_process(db_being_executed) VALUES(0) RETURNING id_simulation_process`).Scan(&process)
			if err != nil {
				return err
			}
			threads[area] = process
		}
		if _, err := c.DB.Exec(`UPDATE tdta_order_to_be_executed SET fi_simulation_process=? WHERE id_order_to_be_executed=?`, process, o.id); err != nil {
			return err
		}
	}
	if len(threads) == 0 {
		return nil
	}
	const status = `UPDATE tkey_Mystic_Realms_game SET fi_simulation_status=? WHERE id_game=?`
	if _, err := c.DB.Exec(status, 2, c.CurrentGame); err != nil {
		return err
	}
	// Execute_Parallel_Orders_Main selects processes without ORDER BY.
	// Capture two areas with opposite coordinate and creation order and
	// record the first claim before assigning either one the next Rnd draw.
	if len(threads) > 1 {
		return fmt.Errorf("unresolved parallel process order for %d areas", len(threads))
	}
	if _, err := c.DB.Exec(`UPDATE tdta_simulation_process SET db_being_executed=1 WHERE id_simulation_process=?`, process); err != nil {
		return err
	}
	rows, err := c.executableOrders(true, process)
	if err != nil {
		return err
	}
	set := orderSet{simulationCycle: c, rows: rows, process: process}
	if err := set.execute(false); err != nil {
		return err
	}
	if _, err := c.DB.Exec(`UPDATE tdta_simulation_process SET db_finished=1 WHERE id_simulation_process=?`, process); err != nil {
		return err
	}
	_, err = c.DB.Exec(status, 1, c.CurrentGame)
	return err
}

// Get_Executing_GOB uses both cached IDs before considering Eval. An
// empty executor costs a retry; a missing location costs the counter
// selected by the previous execution status instead.
func (c *simulationCycle) parallelArea(o queuedOrder) (location, error) {
	const proc = "morg_player_order_execution: Execute_Parallel_Orders"
	var line sql.NullString
	var kind, id int
	err := c.DB.QueryRow(`SELECT ds_order_line,coalesce(fi_executing_game_object_type,0),coalesce(dl_executing_game_object_id,0)
		FROM tdta_order_to_be_executed WHERE id_order_to_be_executed=?`, o.id).Scan(&line, &kind, &id)
	if err != nil {
		return location{}, err
	}
	if kind <= 0 || id <= 0 {
		call, ok := storedCall(line.String)
		if !ok || (call.routine != "myr_set_account_parameter" && call.routine != "myr_set_position_parameter") {
			return location{}, fmt.Errorf("unresolved Get_Executing_GOB for order #%d", o.id)
		}
		msg := fmt.Sprintf("Could not determine executor for order #%d. This is either a player error, or else maybe order should be non-parallel?", o.id)
		if err := c.appendRemark("morg_player_order_execution: Get_Executing_GOB", msg); err != nil {
			return location{}, err
		}
		_, err = c.DB.Exec(`UPDATE tdta_order_to_be_executed SET fi_order_execution_status=2,dl_retries_left=max(0,coalesce(dl_retries_left,0)-1) WHERE id_order_to_be_executed=?`, o.id)
		return location{}, err
	}
	if kind > 39 {
		return location{}, c.warn(proc, fmt.Sprintf("Order #%d(%s) has no valid executing GOB", o.id, line.String), 0)
	}
	area, err := c.orderLocation(kind, id)
	if err != nil {
		return location{}, err
	}
	if area.kind != 0 && area.kind != 4 {
		return location{}, c.warn(proc, fmt.Sprintf("Parallel order #%d(%s) cannot be assigned to an area.", o.id, line.String), 0)
	}
	if area.kind == 0 {
		_, err = c.DB.Exec(`UPDATE tdta_order_to_be_executed SET fi_order_execution_status=2,
			dl_retries_left=CASE WHEN fi_order_execution_status=2 THEN max(0,dl_retries_left-1) ELSE dl_retries_left END,
			dl_repeats_left=CASE WHEN fi_order_execution_status IN (5,6,7) THEN max(0,dl_repeats_left-1) ELSE dl_repeats_left END
			WHERE id_order_to_be_executed=?`, o.id)
	}
	return area, err
}
