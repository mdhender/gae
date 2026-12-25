// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

var likeDate = regexp.MustCompile(`^\d.*[-:./]`)

func literalLong(s string) (int64, bool) {
	n, err := strconv.ParseFloat(s, 64)
	n = math.RoundToEven(n)
	return int64(n), err == nil && n >= math.MinInt32 && n <= math.MaxInt32
}

type parameterOrder struct {
	code                  string
	day, retries, repeats int64
	first                 int
}

// Get_Compiletime_Params consumes enabled slots until a string starts the
// runtime arguments. Empty and Null consume a slot but select its default.
func (c *moveCompiler) parameters(code string, args []string, order *parameterOrder) error {
	var cost float64
	var date, retry, repeat, executor bool
	err := c.DB.QueryRow(`SELECT dd_line_cost,db_date_parameter<>0,db_retry_parameter<>0,
		db_repeat_parameter<>0,db_executor_parameter<>0 FROM tfix_order WHERE id_order_code=?`, code).Scan(&cost, &date, &retry, &repeat, &executor)
	if err != nil {
		return err
	}
	if executor {
		return c.unresolved()
	}
	day := int64(c.ModuleDate)
	var retries, repeats int64
	if date {
		day = int64(c.date)
	}
	if retry {
		retries = min(30, int64(c.retries))
	}
	i := 0
	for slot, enabled := range []bool{date, retry, repeat} {
		if !enabled {
			continue
		}
		if i >= len(args) || args[i] == "Null" {
			i++
			continue
		}
		arg := args[i]
		if arg[0] == '\'' {
			text := arg[1 : len(arg)-1]
			if slot != 0 || !likeDate.MatchString(strings.TrimLeft(text, " ")) {
				break
			}
			day, err = c.dateNumber(text)
			if err != nil {
				return err
			}
			if day < 0 {
				return errBadParameters
			}
		} else {
			n, ok := literalLong(arg)
			if !ok {
				return c.unresolved()
			}
			switch slot {
			case 0:
				day += n
			case 1:
				retries = min(30, n)
			case 2:
				repeats = max(0, min(90, n))
			}
		}
		i++
	}
	if day > math.MaxInt32 || day < math.MinInt32 {
		return c.unresolved()
	}
	// myr_SET_Account_parameter checks a position first. Both routines then
	// check pairs of positive Long parameter IDs and required Variant values.
	c.OrderCount += float64(repeats+1) * cost
	first := i
	for i < len(args) || code == "SETA" && i == first {
		if i >= len(args) || args[i] == "Null" {
			return errBadParameters
		}
		id, ok := literalLong(strings.Trim(args[i], "' "))
		if !ok {
			return c.unresolved()
		}
		if id <= 0 {
			return errBadParameters
		}
		if code == "SETA" && i == first {
			i++
			continue
		}
		if i+1 >= len(args) || args[i+1] == "Null" {
			return errBadParameters
		}
		i += 2
	}
	*order = parameterOrder{code, max(day, 0), max(retries, 0), repeats, first}
	return nil
}

func (c *moveCompiler) queueOrder(order parameterOrder, body, condition orderCall, tag string, cost float64, note reportText) error {
	line := body.display
	var id int64
	err := c.DB.QueryRow(`INSERT INTO tdta_order_to_be_executed(fi_game,fi_position,fi_order,dl_module_day,
		dl_retries_left,dl_repeats_left,ds_order_line,dd_line_cost,db_default_urgency,di_first_runtime_param_index,
		db_compile_on_2nd_pass,dl_compilation_report_line_number,ds_presentation_line,ds_presentation_line_german,ds_condition_line)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,nullif(?,'')) RETURNING id_order_to_be_executed`, c.CurrentGame, c.PositionPlayed, order.code, order.day, order.retries, order.repeats,
		body.eval, cost, c.urgent, order.first, body.pending || condition.pending, c.number, line.en, line.de, condition.eval).Scan(&id)
	if err != nil {
		return err
	}
	if key := strings.ToLower(strings.TrimLeft(tag, " ")); key != "" {
		if c.tags[key] != 0 {
			note.en += "; duplicate tag found - not recorded"
			note.de += "; dopplelte Markierung gefunden - nicht gespeichert"
		} else {
			c.tags[key] = id
			note.en += "; tag recorded (" + tag + ")"
			note.de += "; Markierung gespeichert (" + tag + ")"
		}
	}
	return c.reportOrder(line, note)
}
