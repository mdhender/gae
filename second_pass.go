// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

type pendingOrder struct {
	id              int64
	number          int
	line, condition sql.NullString
}

func (c *moveCompiler) secondPass() error {
	// Compile_Moves opens a dynaset by position alone, with no ORDER BY.
	rows, err := c.DB.Query(`SELECT id_order_to_be_executed,dl_compilation_report_line_number,ds_order_line,ds_condition_line
		FROM tdta_order_to_be_executed WHERE fi_position=? AND db_compile_on_2nd_pass<>0`, c.PositionPlayed)
	if err != nil {
		return err
	}
	var pending []pendingOrder
	for rows.Next() {
		var p pendingOrder
		if err := rows.Scan(&p.id, &p.number, &p.line, &p.condition); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, p)
	}
	if err := rows.Err(); err != nil || len(pending) == 0 {
		return err
	}
	if err := c.appendReport(reportText{"\r\nStarting 2nd compilation pass:", "\r\nBeginne 2. Kompilierungsdurchlauf:"}); err != nil {
		return err
	}
	end := c.number
	for _, p := range pending {
		c.number = p.number
		if err := c.recompile(p); err != nil || c.UnresolvedLine != 0 {
			return err
		}
	}
	c.number = end
	return c.appendReport(reportText{"2nd compilation pass done.\r\n", "2. Kompilierungsdurchlauf beendet.\r\n"})
}

// Without a verified player, Compile_Moves runs the 2nd pass for position 0,
// left by the previous file's reset, with that file's language, urgency and
// retries. Capture such a run before reproducing it.
func (c *moveCompiler) unverifiedSecondPass() error {
	var queued bool
	err := c.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM tdta_order_to_be_executed WHERE fi_position=0 AND db_compile_on_2nd_pass<>0)`).Scan(&queued)
	if err == nil && queued {
		err = errors.New("unresolved 2nd pass for position 0 after an unverified move")
	}
	return err
}

// Pass two gets VBA routine names, not player keywords. Never run arbitrary
// stored text or repeat the watchdog and name replacement from pass one.
func storedCall(s string) (orderCall, bool) {
	m := literalOrder.FindStringSubmatch(s)
	if m == nil || utf8.RuneCountInString(s) > 255 {
		return orderCall{}, false
	}
	_, eval, args, ok := literalArgs(m[4])
	return orderCall{routine: strings.ToLower(m[2]), args: args, eval: s}, ok && eval == m[4]
}

const secondPassError = "morg_order_compilation: Compile_Line_2nd_Pass"

func (c *moveCompiler) recompile(p pendingOrder) error {
	// Both fields are assigned to VBA Strings before either evaluation.
	if !p.line.Valid || !p.condition.Valid {
		return c.writeSimulationLog(c.ModuleDate, true, secondPassError, "Invalid use of Null", 94)
	}
	old := c.OrderCount
	body, ok := storedCall(p.line.String)
	if !ok {
		return c.unresolved()
	}
	var order parameterOrder
	_, err := c.evaluate(&body, &order, true)
	condition := orderCall{eval: p.condition.String}
	if err == nil && c.UnresolvedLine == 0 && !body.pending && strings.Trim(condition.eval, " ") != "" {
		condition, ok = storedCall(p.condition.String)
		if ok {
			_, err = c.evaluate(&condition, nil, true)
		} else {
			condition, err = c.tagCondition(p.condition.String, "", true)
		}
	}
	if errors.Is(err, errBadParameters) {
		// This early exit neither restores the count nor clears the flag.
		return c.simulationLog(c.ModuleDate, true, "morg_player_order_compilation: Compile_2nd_Pass", "Unnecessary 2nd compilation pass made")
	}
	if err != nil || c.UnresolvedLine != 0 {
		c.OrderCount = old
		return err
	}
	cost := c.OrderCount - old
	if body.pending || condition.pending {
		c.SyntaxErrors++
		c.OrderCount = old - cost
		msg := fmt.Sprintf("Line %03d by position #%d contains a syntax error (discovered in 2nd compilation pass).", p.number, c.PositionPlayed)
		if err := c.simulationLog(c.ModuleDate, true, "morg_player_order_compilation: Compile_Line_2nd_Pass", msg); err != nil {
			return err
		}
		if _, err := c.DB.Exec(`DELETE FROM tdta_order_to_be_executed WHERE id_order_to_be_executed=?`, p.id); err != nil {
			return err
		}
		// Line 1428 reads the deleted dynaset row's line number. DAO raises
		// 3021 before the missing-tag report text can be appended.
		return c.writeSimulationLog(c.ModuleDate, true, secondPassError, "No current record.", 3021)
	}
	_, err = c.DB.Exec(`UPDATE tdta_order_to_be_executed SET ds_order_line=?,ds_condition_line=?,db_compile_on_2nd_pass=0 WHERE id_order_to_be_executed=?`, body.eval, condition.eval, p.id)
	if err != nil {
		return err
	}
	c.OrderCount = old
	return c.reportOrder(reportText{"(see line in 1st pass)", "(siehe Zeile im 1. Durchlauf)"}, countNote(cost, reportText{"OK", "OK"}))
}
