// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"fmt"
	"math"
)

// Execute_Orders_Main, Execute_Orders_SQL_string and Create_Order_Executable_SQL.
// Stop before evaluating the first condition, order or parallel executor.
func (c *simulationCycle) startOrders() error {
	c.statusText = "Order Execution (cycle 1)"
	if err := c.simulationLog(c.ModuleDate, false, "msim_main: Simulation_Cycle_Main", c.statusText); err != nil {
		return err
	}
	if _, err := c.DB.Exec(`UPDATE tdta_order_to_be_executed SET fi_simulation_process=0`); err != nil {
		return err
	}
	// Both dynasets have the same sort keys. Neither changes before the
	// first execution, so retain just the first parallel ID and serial heads.
	rows, err := c.DB.Query(`SELECT id_order_to_be_executed,fi_position,coalesce(ds_condition_line,'')<>'',
		coalesce(di_execution_priority>0,0),db_parallel_execution<>0 AND db_executor_parameter<>0 AS parallel
		FROM tfix_order JOIN tdta_order_to_be_executed ON id_order_code=fi_order
		WHERE fi_game=? AND dl_module_day<=? AND parallel IS NOT NULL AND (
		fi_order_execution_status IN (0,4) OR (fi_order_execution_status=3 AND fi_order COLLATE NOCASE IN ('EXDU','EXID'))
		OR (fi_order_execution_status=2 AND dl_retries_left>0) OR (fi_order_execution_status IN (5,6,7) AND dl_repeats_left>0))
		ORDER BY di_execution_priority,dl_module_day,id_order_to_be_executed`, c.CurrentGame, c.ModuleDate)
	if err != nil {
		return err
	}
	defer rows.Close()
	type position struct {
		first, count, high, middle, rank int
		conditional                      bool
	}
	var positions []*position
	byID := make(map[int]*position)
	var last *position
	var parallelID int
	for rows.Next() {
		var id, pos int
		var conditional, high, parallel bool
		if err := rows.Scan(&id, &pos, &conditional, &high, &parallel); err != nil {
			return err
		}
		if parallel {
			if parallelID == 0 {
				parallelID = id
			}
			continue
		}
		last = byID[pos]
		if last == nil {
			last = &position{first: id, conditional: conditional}
			byID[pos] = last
			positions = append(positions, last)
		}
		last.count++
		if high {
			last.high++
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// Get_Acting_Positions uses l_pos left over from the last serial row
	// for BOTH high-priority terms, even when calculating another position.
	for _, p := range positions {
		p.middle = int(math.Floor((float64(c.Rnd())-0.1)*float64(p.count-last.high)/0.8)) + last.high
	}
	for half := 1; half <= 2; half++ {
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
			if half == 1 && p.middle <= 0 {
				continue
			}
			if p.conditional {
				return fmt.Errorf("unresolved Is_Orders_Conditional_OK for order #%d", p.first)
			}
			return fmt.Errorf("unresolved Execute_Single_Order for order #%d", p.first)
		}
		if parallelID != 0 {
			return fmt.Errorf("unresolved Get_Executing_GOB for order #%d", parallelID)
		}
	}
	return nil
}
