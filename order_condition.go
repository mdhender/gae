// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Is_Orders_Conditional_OK and Evaluate_Player_Order. Restrict Eval to the
// literal calls and flat ORSU expressions emitted by the compiler.
func (c *simulationCycle) orderCondition(order queuedOrder) (bool, error) {
	text := strings.Trim(order.condition, " ")
	if text == "" {
		return true, nil
	}
	unknown := fmt.Errorf("unresolved Is_Orders_Conditional_OK for order #%d", order.id)
	if utf8.RuneCountInString(order.condition) > 255 {
		return false, unknown
	}
	if call, ok := storedCall(text); ok {
		switch call.routine {
		case "myr_set_urgency":
			if len(call.args) != 1 {
				return false, unknown
			}
			return c.urgent, nil
		case "myr_set_date":
			if len(call.args) > 1 {
				return false, unknown
			}
			if len(call.args) == 0 || call.args[0] == "Null" {
				return c.ModuleDate != 0, nil
			}
			arg := call.args[0]
			if quotedArg.MatchString(arg) {
				date, err := c.dateNumber(arg[1 : len(arg)-1])
				return date != 0, err
			}
			// Execution returns CLng directly, without adding the default date.
			if date, ok := literalLong(arg); ok {
				return date != 0, nil
			}
			return false, unknown
		}
	}
	// Access precedence: Not, And, Or, Xor. Evaluate every term even
	// when the result is already known, since a lookup can issue a warning.
	and, or, xor := true, false, false
	for {
		m := tagTerm.FindStringSubmatch(text)
		if m == nil {
			return false, unknown
		}
		call, ok := storedCall(m[2])
		if !ok || call.routine != "myr_order_successful" || len(call.args) < 1 || len(call.args) > 2 {
			return false, unknown
		}
		value, err := c.orderSuccessful(call.args)
		if err != nil {
			return false, err
		}
		if m[1] != "" {
			value = !value
		}
		and = and && value
		text = text[len(m[0]):]
		if text == "" {
			return xor != (or || and), nil
		}
		join := tagJoin.FindString(text)
		if join == "" {
			return false, unknown
		}
		text = text[len(join):]
		switch strings.ToLower(strings.TrimSpace(join)) {
		case "or":
			or, and = or || and, true
		case "xor":
			xor, or, and = xor != (or || and), false, true
		}
	}
}

// myr_ORder_SUccessful (185-263) looks up the order globally, even when
// it belongs to another game. Half success counts unless explicitly excluded.
func (c *simulationCycle) orderSuccessful(args []string) (bool, error) {
	const proc = "morg_player_expression_code: myr_ORder_SUccessful"
	if quotedArg.MatchString(args[0]) {
		return false, c.warn(proc, "String given for order", 0)
	}
	id, err := strconv.ParseInt(args[0], 10, 32)
	if err != nil {
		return false, fmt.Errorf("unresolved ORSU order number %q", args[0])
	}
	if id <= 0 {
		return false, c.warn(proc, fmt.Sprintf("Illegal order #%d given", id), 0)
	}
	var status sql.NullInt64
	err = c.DB.QueryRow(`SELECT fi_order_execution_status FROM tdta_order_to_be_executed WHERE id_order_to_be_executed=?`, id).Scan(&status)
	if err == sql.ErrNoRows || err == nil && !status.Valid {
		return false, c.warn(proc, fmt.Sprintf("Unknown order #%d given", id), 0)
	}
	if err != nil {
		return false, err
	}
	half := true
	if len(args) == 2 && args[1] != "Null" {
		switch strings.ToLower(args[1]) {
		case "true":
		case "false":
			half = false
		default:
			n, err := strconv.ParseFloat(args[1], 64)
			if err != nil {
				return false, fmt.Errorf("unresolved ORSU half-success argument %q", args[1])
			}
			half = n != 0
		}
	}
	return status.Int64 == 7 || half && status.Int64 == 6, nil
}
