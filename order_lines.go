// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

type moveCompiler struct {
	*Engine
	*MasterResult
	openingID        int64
	number           int
	date             int32
	german, urgent   bool
	retries          int32
	tags             map[string]int64
	ifWord, thenWord reportText
}

func (c *moveCompiler) compileOrders(end, german string) error {
	if err := c.loadSettings(); err != nil {
		return err
	}
	// Release the store's single connection before Compile_Line writes anything.
	rows, err := c.DB.Query(`SELECT dm_line FROM ttmp_move_line WHERE id_line>? AND dm_line IS NOT NULL ORDER BY id_line LIMIT 10001`, c.openingID)
	if err != nil {
		return err
	}
	var lines []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return err
		}
		lines = append(lines, s)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	stop, alt := keywordPattern(end), keywordPattern(german)
	pending := ""
	for _, raw := range lines {
		c.number++
		line := moveQuotes.Replace(raw)
		closing := stop.MatchString(line) || alt.MatchString(line)
		if closing {
			if pending == "" {
				break
			}
			line = pending
		} else {
			line = pending + line
			if !strings.HasSuffix(line, ")") {
				// Compile_Moves prepends the space, rather than appending it.
				var joined bool
				pending, joined = strings.CutSuffix(line, "_")
				if !joined {
					pending = " " + line
				}
				continue
			}
			pending = ""
		}
		if err := c.compileLine(line); err != nil || c.UnresolvedLine != 0 {
			return err
		}
		if closing {
			c.number++
			break
		}
	}
	// At EOF an unfinished continuation is lost and EMYS reuses the last number.
	return c.finishReport(end, german)
}

// Get_Compiling_Player sets the position globals once the player is verified.
func (c *moveCompiler) loadSettings() error {
	err := c.DB.QueryRow(`SELECT db_alternative_language<>0,db_default_order_urgency<>0,dl_default_retries
		FROM tkey_Mystic_Realms_position WHERE id_position=?`, c.PositionPlayed).Scan(&c.german, &c.urgent, &c.retries)
	if err != nil {
		return err
	}
	for _, keyword := range []struct {
		code string
		word *reportText
	}{{"IF", &c.ifWord}, {"THEN", &c.thenWord}} {
		err := c.DB.QueryRow(`SELECT coalesce(ds_order_name,''),coalesce(ds_order_name_german,'') FROM tfix_order WHERE id_order_code=?`, keyword.code).Scan(&keyword.word.en, &keyword.word.de)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	return nil
}

const compileLineProc = "morg_player_order_compilation: Compile_Line"
const replaceNamesProc = "morg_player_order_compilation: Replace_Function_Names"

func (c *moveCompiler) syntax(line, note reportText) error {
	c.SyntaxErrors++
	msg := fmt.Sprintf("Line %03d by position #%d contains a syntax error: %s", c.number, c.PositionPlayed, line.en)
	if err := c.simulationLog(c.ModuleDate, true, compileLineProc, msg); err != nil {
		return err
	}
	return c.reportOrder(line, note)
}

type orderDefinition struct {
	code, routine string
	name          reportText
}

func (c *moveCompiler) lookupOrder(name string) (orderDefinition, error) {
	var d orderDefinition
	const fields = `SELECT id_order_code,coalesce(ds_basic_routine,''),ds_order_name,ds_order_name_german,count(*) OVER () FROM tfix_order `
	var count int
	load := func(q string) error {
		return c.DB.QueryRow(fields+q+` LIMIT 1`, name).Scan(&d.code, &d.routine, &d.name.en, &d.name.de, &count)
	}
	en := `WHERE id_order_code=?1 OR ds_order_name=?1 COLLATE NOCASE ORDER BY ds_order_name COLLATE NOCASE`
	de := `WHERE id_order_code_german=?1 OR ds_order_name_german=?1 COLLATE NOCASE ORDER BY ds_order_name_german COLLATE NOCASE`
	if c.german {
		en, de = de, en
	}
	for _, q := range []string{en, de} {
		// The reference sorts descending, then calls MoveLast.
		err := load(q)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err == nil && count > 1 {
			err = c.simulationLog(c.ModuleDate, true, replaceNamesProc, fmt.Sprintf("Multiple possibilities were found for order name '%s' in input line %d while compiling player position #%d", name, c.number, c.PositionPlayed))
		}
		return d, err
	}
	err := load(`WHERE id_order_code=(SELECT fi_order FROM tfix_order_synonym WHERE id_order_synonym=?)`)
	if err == nil {
		err = c.appendRemark(replaceNamesProc, fmt.Sprintf("Using synonym '%s' for %s in input line %d while compiling player position #%d", name, d.code, c.number, c.PositionPlayed))
	}
	return d, err
}

// Restrict evaluation to single calls with literal arguments. An unsupported
// Access expression is a reconstruction boundary, not a player syntax error.
var literalOrder = regexp.MustCompile(`^( *)([\pL_][\pL_0-9]*)( *)\(([^()]*)\)$`)
var numberArg = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)$`)
var textArg = regexp.MustCompile(`^[\pL_][\pL_0-9 ]*:?$`)
var quotedArg = regexp.MustCompile(`^'(?:[^']|'')*'$`)
var displayQuotes = strings.NewReplacer("''", "'", "'", `"`)

func literalArgs(s string) (display, eval string, args []string, ok bool) {
	if strings.Trim(s, " ") == "" {
		return s, s, nil, true
	}
	parts := strings.Split(s, ",")
	for i, p := range parts {
		v := strings.Trim(p, " ")
		switch {
		case v == "" && len(p) <= 2, strings.EqualFold(v, "Null"):
			v = "Null"
		case numberArg.MatchString(v), quotedArg.MatchString(v), strings.EqualFold(v, "True"), strings.EqualFold(v, "False"):
		case textArg.MatchString(v):
			v = "'" + v + "'"
			parts[i] = v
		default:
			return "", "", nil, false
		}
		args = append(args, v)
	}
	display = displayQuotes.Replace(strings.Join(parts, ","))
	for i, p := range parts {
		if strings.Trim(p, " ") == "" {
			parts[i] = "Null"
		}
	}
	return display, strings.Join(parts, ","), args, true
}

func (c *moveCompiler) unresolved() error {
	if c.number == 0 {
		return errors.New("unsupported queued expression without a compilation line number")
	}
	c.UnresolvedLine = c.number
	return nil
}

func stripTag(line string) (string, string) {
	if label, rest, found := strings.Cut(line, ":"); found && utf8.RuneCountInString(label) <= 30 && !strings.Contains(label, "(") && strings.Contains(rest, "(") {
		return strings.TrimLeft(rest, " "), label
	}
	return line, ""
}

// Get_Conditional consumes the opening parenthesis in IF(, but does not
// strip a matching closing one. English THEN takes priority over German.
func (c *moveCompiler) splitCondition(line string) (string, string) {
	trimmed := strings.TrimLeft(line, " ")
	for _, suffix := range []string{" ", "("} {
		for _, word := range []string{c.ifWord.en, c.ifWord.de} {
			prefix := word + suffix
			if word == "" || len(trimmed) < len(prefix) || !strings.EqualFold(trimmed[:len(prefix)], prefix) {
				continue
			}
			rest := trimmed[len(prefix):]
			for _, then := range []string{c.thenWord.en, c.thenWord.de} {
				if then == "" {
					continue
				}
				if at := keywordPattern(" " + then + " ").FindStringIndex(rest); at != nil {
					return strings.TrimLeft(rest[at[1]:], " "), strings.Trim(rest[:at[0]], " ")
				}
			}
			return line, ""
		}
	}
	return line, ""
}

func (c *moveCompiler) compileLine(raw string) error {
	line, tag := stripTag(raw)
	line, condition := c.splitCondition(line)
	line, inner := stripTag(line)
	if tag == "" {
		tag = inner
	}
	m := literalOrder.FindStringSubmatch(line)
	if m == nil {
		// EMYS flushes a pending bare word. Anomaly correction quotes it,
		// so Eval returns a literal without entering any order routine.
		word := strings.Trim(line, " ")
		if textArg.MatchString(word) && !strings.EqualFold(word, "Null") && !strings.EqualFold(word, "True") && !strings.EqualFold(word, "False") {
			s := `"` + word + `"`
			checked, allowed, err := c.watchdog(moveQuotes.Replace(s))
			if err != nil {
				return err
			}
			if allowed && checked == moveQuotes.Replace(s) && utf8.RuneCountInString(s) <= 255 {
				return c.syntax(reportText{s, s}, reportText{"syntax error: unknown or no order called", "Syntaxfehler: unbekannter oder kein Befehl aufgerufen"})
			}
		}
		return c.unresolved()
	}
	body, problem, err := c.prepareCall(m, raw)
	if err != nil || c.UnresolvedLine != 0 {
		return err
	}
	if problem.en != "" {
		return c.syntax(body.display, reportText{"syntax error: " + problem.en, "Syntaxfehler: " + problem.de})
	}
	return c.compileCalls(body, condition, raw, tag)
}

type orderCall struct {
	routine, eval   string
	args            []string
	display         reportText
	tagged, pending bool
}

func (c *moveCompiler) prepareCall(m []string, raw string) (call orderCall, problem reportText, err error) {
	display, eval, args, ok := literalArgs(m[4])
	if !ok {
		return call, problem, c.unresolved()
	}
	call.args = args
	d, err := c.lookupOrder(m[2])
	if errors.Is(err, sql.ErrNoRows) {
		name := m[2]
		if strings.ContainsAny(name, "0123456789") {
			return call, problem, c.unresolved()
		}
		if err := c.appendRemark(replaceNamesProc, fmt.Sprintf("Could not recognize order named '%s' in input line %d while compiling player position #%d", name, c.number, c.PositionPlayed)); err != nil {
			return call, problem, err
		}
		note, err := c.template(508, reportText{name, name})
		if err != nil {
			return call, problem, err
		}
		if note.en == "" {
			note = reportText{"unknown order", "unbekannter Befehl"}
		}
		s := m[1] + name + m[3] + "(" + display + ")"
		call.display = reportText{s, s}
		return call, note, nil
	}
	if err != nil {
		return call, problem, err
	}
	call.display = reportText{m[1] + d.name.en + "(" + display + ")", m[1] + d.name.de + "(" + display + ")"}
	call.routine = strings.ToLower(d.routine)
	prefix := m[1] + d.routine + m[3] + "("
	before := prefix + moveQuotes.Replace(display) + ")"
	checked, allowed, err := c.watchdog(before)
	if err != nil {
		return call, problem, err
	}
	if !allowed {
		msg := fmt.Sprintf("WATCHDOG ALERT: Position #%d being played by player#%d attempted illegal function call in line: %s", c.PositionPlayed, c.PlayerAccount, raw)
		return call, reportText{"illegal function call", "verbotener Befehlsaufruf"}, c.simulationLog(c.ModuleDate, true, compileLineProc, msg)
	}
	call.eval = prefix + eval + ")"
	if checked != before || utf8.RuneCountInString(call.eval) > 255 {
		return call, problem, c.unresolved()
	}
	return call, problem, nil
}

func countNote(cost float64, note reportText) reportText {
	// mstd_math.Round uses Fix and Frac, not CLng's ties-to-even conversion.
	n := math.Round(cost*100) / 100
	value := costText(n)
	if n == math.Trunc(n) {
		s := strconv.FormatFloat(n, 'f', 0, 64)
		value = reportText{s, s}
	}
	return reportText{note.en + "; no. of orders=" + value.en, note.de + "; Befehlsanzahl=" + value.de}
}

func (c *moveCompiler) setDate(args []string) error {
	if len(args) > 1 {
		return c.unresolved()
	}
	date := int64(c.date)
	if len(args) == 1 && args[0] != "Null" {
		arg := args[0]
		if arg[0] == '\'' {
			var err error
			date, err = c.dateNumber(arg[1 : len(arg)-1])
			if err != nil {
				return err
			}
		} else {
			n, ok := literalLong(arg)
			if !ok {
				return c.unresolved()
			}
			date += n
		}
	}
	if date > math.MaxInt32 || date < math.MinInt32 {
		return c.unresolved()
	}
	if date <= 0 {
		return errBadParameters
	}
	c.date = int32(date)
	return nil
}
