// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var errBadParameters = errors.New("invalid compile-time parameters")

// Compile_Line checks the body before the conditional. Only the date is
// saved around the conditional: Set_Urgency affects even the current row.
func (c *moveCompiler) compileCalls(body orderCall, text, raw, tag string) error {
	old := c.OrderCount
	var order parameterOrder
	note, err := c.evaluate(&body, &order, false)
	if err != nil || c.UnresolvedLine != 0 {
		c.OrderCount = old
		if errors.Is(err, errBadParameters) {
			if body.routine == "myr_set_account_parameter" || body.routine == "myr_set_position_parameter" {
				return c.syntax(body.display, reportText{"syntax error in order parameters", "Syntaxfehler in Befehlsparametern"})
			}
			return c.syntax(body.display, reportText{"syntax error in expression parameters", "Syntaxfehler in Ausdruckparametern"})
		}
		return err
	}
	var condition orderCall
	if text != "" {
		var problem reportText
		date := c.date
		condition, problem, err = c.checkCondition(text, raw)
		c.date = date
		if err != nil || c.UnresolvedLine != 0 {
			c.OrderCount = old
			return err
		}
		body.display.en = "If " + condition.display.en + " then " + body.display.en
		body.display.de = "Wenn " + condition.display.de + " dann " + body.display.de
		if problem.en != "" {
			c.OrderCount = old
			if err := c.appendReport(reportText{"     Line was not compiled because of " + problem.en, "     Zeile wurde nicht kompiliert wegen " + problem.de}); err != nil {
				return err
			}
			return c.syntax(body.display, problem)
		}
	}
	cost := c.OrderCount - old
	if body.pending || condition.pending {
		note.en += "; waiting for 2nd pass"
		note.de += "; warte auf 2. Durchlauf"
	} else {
		note = countNote(cost, note)
	}
	if order.code == "" {
		return c.reportOrder(body.display, note)
	}
	return c.queueOrder(order, body, condition, tag, cost, note)
}

func (c *moveCompiler) checkCondition(text, raw string) (orderCall, reportText, error) {
	bad := reportText{"syntax error in order line conditional", "Syntaxfehler in Bedingung für Befehlszeile"}
	m := literalOrder.FindStringSubmatch(text)
	if m == nil {
		if numberArg.MatchString(text) || strings.EqualFold(text, "True") || strings.EqualFold(text, "False") {
			return orderCall{display: reportText{text, text}}, bad, nil
		}
		call, err := c.tagCondition(text, raw, false)
		if errors.Is(err, errBadParameters) {
			return call, bad, nil
		}
		return call, reportText{}, err
	}
	call, problem, err := c.prepareCall(m, raw)
	if err != nil || c.UnresolvedLine != 0 {
		return call, problem, err
	}
	if problem.en != "" {
		bad.en += ": " + problem.en
		bad.de += ": " + problem.de
		return call, bad, nil
	}
	_, err = c.evaluate(&call, nil, false)
	if errors.Is(err, errBadParameters) {
		if call.routine == "myr_set_date" {
			bad.en += ": wrong date number or format"
			bad.de += ": falsche Datumszahl oder -format"
		}
		return call, bad, nil
	}
	return call, reportText{}, err
}

var tagTerm = regexp.MustCompile(`(?i)^((?:not +)?)([\pL_][\pL_0-9]* *\([^()]*\))`)
var tagJoin = regexp.MustCompile(`(?i)^ +(?:and|or|xor) +`)

// In a flat Boolean combination of ORSU calls, Eval enters every term.
// Compile_Line tests syntax, not truth, and repeats the entire expression
// once if any term registered a label. Keep the operators for execution.
func (c *moveCompiler) tagCondition(text, raw string, second bool) (orderCall, error) {
	var result orderCall
	var terms []orderCall
	var prefixes []string
	join := ""
	for {
		m := tagTerm.FindStringSubmatch(text)
		if m == nil {
			return result, c.unresolved()
		}
		var term orderCall
		if second {
			var ok bool
			term, ok = storedCall(m[2])
			if !ok {
				return result, c.unresolved()
			}
		} else {
			var problem reportText
			var err error
			term, problem, err = c.prepareCall(literalOrder.FindStringSubmatch(m[2]), raw)
			if err != nil || c.UnresolvedLine != 0 {
				return result, err
			}
			if problem.en != "" {
				return result, c.unresolved()
			}
		}
		if term.routine != "myr_order_successful" {
			return result, c.unresolved()
		}
		prefix := join + m[1]
		terms = append(terms, term)
		prefixes = append(prefixes, prefix)
		result.display.en += prefix + term.display.en
		result.display.de += prefix + term.display.de
		result.eval += prefix + term.eval
		if utf8.RuneCountInString(result.eval) > 255 {
			return result, c.unresolved()
		}
		text = text[len(m[0]):]
		if text == "" {
			break
		}
		join = tagJoin.FindString(text)
		if join == "" {
			return result, c.unresolved()
		}
		text = text[len(join):]
	}
	repeat := false
	result.eval = ""
	for i := range terms {
		term := &terms[i]
		if _, err := c.evaluate(term, nil, true); err != nil || c.UnresolvedLine != 0 {
			return result, err
		}
		result.pending = result.pending || term.pending
		repeat = repeat || term.tagged
		result.eval += prefixes[i] + term.eval
	}
	if repeat && !second {
		for i := range terms {
			if _, err := c.evaluate(&terms[i], nil, true); err != nil || c.UnresolvedLine != 0 {
				return result, err
			}
		}
	}
	return result, nil
}

// Evaluate only the compile branches of known VBA routines. An expression
// returning False (in particular ORSU) still counts as entering order code.
func (c *moveCompiler) evaluate(call *orderCall, order *parameterOrder, second bool) (reportText, error) {
	args := call.args
	ok := reportText{"OK", "OK"}
	var code string
	var truth bool
	switch call.routine {
	case "myr_set_account_parameter", "myr_set_position_parameter":
		if order == nil {
			return ok, c.unresolved()
		}
		code = "SETA"
		if call.routine == "myr_set_position_parameter" {
			code = "SETP"
		}
		return ok, c.parameters(code, args, order)
	case "myr_set_date":
		if err := c.setDate(args); err != nil || c.UnresolvedLine != 0 {
			return ok, err
		}
		code = "SD"
	case "myr_set_urgency":
		if len(args) != 1 {
			return ok, c.unresolved()
		}
		switch {
		case strings.EqualFold(args[0], "True"):
			truth = true
		case strings.EqualFold(args[0], "False"):
		case numberArg.MatchString(args[0]):
			n, err := strconv.ParseFloat(args[0], 64)
			if err != nil {
				return ok, c.unresolved()
			}
			truth = n != 0
		default:
			return ok, c.unresolved()
		}
		c.urgent = truth
		code = "SU"
	case "myr_order_successful":
		if len(args) < 1 || len(args) > 2 {
			return ok, c.unresolved()
		}
		code = "ORSU"
	default:
		return ok, c.unresolved()
	}
	var cost float64
	if err := c.DB.QueryRow(`SELECT dd_line_cost FROM tfix_order WHERE id_order_code=?`, code).Scan(&cost); err != nil {
		return ok, err
	}
	c.OrderCount += cost
	if code == "SD" {
		s := strconv.FormatInt(int64(c.date), 10)
		return reportText{"OK result=" + s, "OK Ergebnis=" + s}, nil
	}
	if code == "ORSU" {
		arg := args[0]
		if quotedArg.MatchString(arg) {
			label := strings.TrimLeft(strings.ReplaceAll(arg[1:len(arg)-1], "''", "'"), " ")
			if label != "" {
				call.tagged = true
				id := c.tags[strings.ToLower(strings.TrimSuffix(label, ":"))]
				if id == 0 {
					call.pending = true
				} else {
					call.eval = keywordPattern("('"+label+"'").ReplaceAllLiteralString(call.eval, "("+strconv.FormatInt(id, 10))
				}
				// Compile_Line evaluates again even for a forward reference.
				// Compile_Line_2nd_Pass replaces the text without re-evaluating.
				if !second {
					c.OrderCount += cost
				}
			}
		} else if arg != "Null" {
			n, err := strconv.ParseFloat(arg, 64)
			if err != nil || n <= 0 {
				return ok, errBadParameters
			}
		}
	}
	if truth {
		return reportText{"OK result=YES", "OK Ergebnis=JA"}, nil
	}
	return reportText{"OK result=NO", "OK Ergebnis=NEIN"}, nil
}
