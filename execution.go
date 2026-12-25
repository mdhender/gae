// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"database/sql"
	"fmt"
	"math"
	"strings"
)

type queuedOrder struct {
	id, position int
	condition    string
	high         bool
}

type serialOrders struct {
	*simulationCycle
	rows []queuedOrder
}

// Execute_Orders_SQL_string and Create_Order_Executable_SQL.
func (c *simulationCycle) executableOrders(parallel bool) ([]queuedOrder, error) {
	rows, err := c.DB.Query(`SELECT id_order_to_be_executed,fi_position,coalesce(ds_condition_line,''),
		coalesce(di_execution_priority>0,0)
		FROM tfix_order JOIN tdta_order_to_be_executed ON id_order_code=fi_order
		WHERE fi_game=? AND dl_module_day<=? AND (db_parallel_execution<>0 AND db_executor_parameter<>0)=? AND (
		fi_order_execution_status IN (0,4) OR (fi_order_execution_status=3 AND fi_order COLLATE NOCASE IN ('EXDU','EXID'))
		OR (fi_order_execution_status=2 AND dl_retries_left>0) OR (fi_order_execution_status IN (5,6,7) AND dl_repeats_left>0))
		ORDER BY di_execution_priority,dl_module_day,id_order_to_be_executed`, c.CurrentGame, c.ModuleDate, parallel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var orders []queuedOrder
	for rows.Next() {
		var o queuedOrder
		if err := rows.Scan(&o.id, &o.position, &o.condition, &o.high); err != nil {
			return nil, err
		}
		orders = append(orders, o)
	}
	return orders, rows.Err()
}

// Execute_Orders_Main. Report creation requeries the serial dynaset, but
// the positions keep their original counts and absolute record marks.
func (c *simulationCycle) startOrders() error {
	c.statusText = "Order Execution (cycle 1)"
	if err := c.simulationLog(c.ModuleDate, false, "msim_main: Simulation_Cycle_Main", c.statusText); err != nil {
		return err
	}
	if _, err := c.DB.Exec(`UPDATE tdta_order_to_be_executed SET fi_simulation_process=0`); err != nil {
		return err
	}
	rows, err := c.executableOrders(false)
	if err != nil {
		return err
	}
	serial := serialOrders{c, rows}
	parallelOrders, err := c.executableOrders(true)
	if err != nil {
		return err
	}
	type position struct {
		id, mark, count          int
		done, high, middle, rank int
	}
	var positions []*position
	byID := make(map[int]*position)
	var last *position
	for _, order := range serial.rows {
		last = byID[order.position]
		if last == nil {
			last = &position{id: order.position}
			byID[order.position] = last
			positions = append(positions, last)
		}
		last.count++
		if order.high {
			last.high++
		}
	}
	// Get_Acting_Positions uses l_pos left over from the last serial row
	// for BOTH high-priority terms, even when calculating another position.
	for _, p := range positions {
		p.middle = int(math.Floor((float64(c.Rnd())-0.1)*float64(p.count-last.high)/0.8)) + last.high
	}
	for half := 1; half <= 2; half++ {
		// Execute_Single_Set_Of_Orders shuffles even on the final empty
		// iteration. False conditions advance the mark but not l_orders_done.
		for found := true; found; {
			found = false
			// Shuffle_Positions assigns Single products to Long, then uses
			// straight selection. Equal ranks need not retain their input order.
			for _, p := range positions {
				p.rank = int(math.RoundToEven(float64(c.Rnd() * 10000)))
			}
			for i := range positions {
				mark := i
				for j := i + 1; j < len(positions); j++ {
					if positions[j].rank < positions[mark].rank {
						mark = j
					}
				}
				positions[i], positions[mark] = positions[mark], positions[i]
			}
			for _, p := range positions {
				if half == 1 && p.done >= p.middle {
					continue
				}
				for p.mark < len(serial.rows) {
					order := serial.rows[p.mark]
					p.mark++
					if order.position != p.id {
						continue
					}
					ok, err := c.orderCondition(order)
					if err != nil {
						return err
					}
					if !ok {
						continue
					}
					if err := serial.executeSingle(order); err != nil {
						return err
					}
					p.done++
					found = true
					break
				}
			}
		}
		if half == 1 {
			for _, order := range parallelOrders {
				if err := c.assignParallel(order); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// Get_Executing_GOB and Execute_Parallel_Orders. Both parameter orders
// explicitly return Empty_Game_Object. This path consumes retries even for
// a finished order and never evaluates its condition or creates a thread.
func (c *simulationCycle) assignParallel(o queuedOrder) error {
	var line sql.NullString
	var cached bool
	err := c.DB.QueryRow(`SELECT ds_order_line,coalesce(fi_executing_game_object_type>0 AND dl_executing_game_object_id>0,0)
		FROM tdta_order_to_be_executed WHERE id_order_to_be_executed=?`, o.id).Scan(&line, &cached)
	if err != nil {
		return err
	}
	call, ok := storedCall(line.String)
	if cached || !ok || (call.routine != "myr_set_account_parameter" && call.routine != "myr_set_position_parameter") {
		return fmt.Errorf("unresolved Get_Executing_GOB for order #%d", o.id)
	}
	msg := fmt.Sprintf("Could not determine executor for order #%d. This is either a player error, or else maybe order should be non-parallel?", o.id)
	if err := c.appendRemark("morg_player_order_execution: Get_Executing_GOB", msg); err != nil {
		return err
	}
	_, err = c.DB.Exec(`UPDATE tdta_order_to_be_executed SET fi_order_execution_status=2,dl_retries_left=max(0,coalesce(dl_retries_left,0)-1) WHERE id_order_to_be_executed=?`, o.id)
	return err
}

// Execute_Single_Order. Parameter orders have no acting GOB and do not
// use the player's default map or language. Keep report writes separate
// from the final result, since Simulation_Warning can stop between them.
func (c *serialOrders) executeSingle(o queuedOrder) error {
	const proc = "morg_player_order_execution: Execute_Single_Order"
	var line sql.NullString
	var first sql.NullInt64
	var report int
	err := c.DB.QueryRow(`SELECT ds_order_line,di_first_runtime_param_index,coalesce(fi_execution_report,0)
		FROM tdta_order_to_be_executed WHERE id_order_to_be_executed=?`, o.id).Scan(&line, &first, &report)
	if err != nil {
		return err
	}
	if err := c.appendRemark(proc, fmt.Sprintf("Now executing order #%d %s", o.id, line.String)); err != nil {
		return err
	}
	call, ok := storedCall(line.String)
	if !ok || first.Int64 < 0 {
		return fmt.Errorf("unresolved Execute_Single_Order for order #%d", o.id)
	}
	if !first.Valid && (call.routine == "myr_set_account_parameter" || call.routine == "myr_set_position_parameter") {
		if err := c.warn("morg_order_execution: Get_First_Runtime_Parameter", "Invalid use of Null", 94); err != nil {
			return err
		}
	}
	args := call.args[min(first.Int64, int64(len(call.args))):]
	kind := 3
	switch call.routine {
	case "myr_set_account_parameter":
		if len(args) == 0 {
			return fmt.Errorf("unresolved account position for order #%d", o.id)
		}
		pos, ok := literalLong(strings.Trim(args[0], "' "))
		if !ok {
			return fmt.Errorf("unresolved account position for order #%d", o.id)
		}
		if pos != int64(o.position) {
			kind = 1
		}
		args = args[1:]
	case "myr_set_position_parameter":
	default:
		return fmt.Errorf("unresolved Execute_Single_Order for order #%d", o.id)
	}
	status := 1
	if len(args) == 0 && kind == 3 {
		// Both wrappers fail at UBound or ReDim with no runtime pairs. Their error
		// handlers clear gb_Order_Executed_OK before the report check.
		routine := "myr_SET_Position_parameter"
		if call.routine == "myr_set_account_parameter" {
			routine = "myr_SET_Account_parameter"
		}
		if err := c.warn("morg_player_order_code: "+routine, "Subscript out of range", 9); err != nil {
			return err
		}
	} else {
		report, err = c.executionReport(o, report, kind)
		if err != nil {
			return err
		}
		if kind == 1 {
			return fmt.Errorf("unresolved wrong-position account report for order #%d", o.id)
		}
		if len(args)%2 != 0 {
			// Set_Parameter_Init runs before either routine looks up its owner.
			status, err = c.parameterReport(report, 2, reportText{"Wrong number or arguments given.", "Falsche Anzahl von Parametern gegeben."})
		} else if call.routine == "myr_set_account_parameter" {
			status, err = c.setAccount(o, args)
		} else {
			status, err = c.setPosition(o, report, args)
		}
		if err != nil {
			return err
		}
		if status == 0 {
			if err := c.warn(proc, line.String+" returned a value of 0", 0); err != nil {
				return err
			}
			status = 1
		}
	}
	if report == 0 {
		var last sql.NullInt64
		if err := c.DB.QueryRow(`SELECT max(id_report) FROM tdta_report`).Scan(&last); err != nil {
			return err
		}
		if !last.Valid {
			return c.warn(proc, "Invalid use of Null", 94)
		}
		if err := c.warn(proc, fmt.Sprintf("%s was not linked to a report. Maybe report #%d should be used here?", line.String, last.Int64), 0); err != nil {
			return err
		}
	}
	_, err = c.DB.Exec(`UPDATE tdta_order_to_be_executed SET fi_order_execution_status=?1,dd_no_of_preparation_days=0,
		fi_user_error_type=CASE WHEN ?1=2 THEN 0 ELSE fi_user_error_type END,
		dl_retries_left=CASE WHEN ?1=2 THEN max(0,dl_retries_left-1) ELSE dl_retries_left END,
		dl_repeats_left=CASE WHEN ?1 IN (5,6,7) THEN max(0,dl_repeats_left-1) ELSE dl_repeats_left END
		WHERE id_order_to_be_executed=?2`, status, o.id)
	return err
}
