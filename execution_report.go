// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
)

// Get_Current_Orders_Report for orders without an acting object. Create_Report
// inserts position zero; the order link precedes the position update.
func (c *orderSet) executionReport(o queuedOrder, id, kind int) (int, error) {
	if id == 0 {
		var font sql.NullBool
		err := c.DB.QueryRow(`SELECT db_use_non_proportional_font<>0 FROM tfix_report_type WHERE id_report_type=?`, kind).Scan(&font)
		if err != nil && err != sql.ErrNoRows {
			return 0, err
		}
		if !font.Valid {
			if err := c.warn("mstd_report: Create_Report", "Invalid use of Null", 94); err != nil {
				return 0, err
			}
		} else {
			err = c.DB.QueryRow(`INSERT INTO tdta_report(fi_game,fi_player_position,dl_module_day,fi_report_type,db_public,db_non_proportional_font)
				VALUES(?,0,?,?,0,?) RETURNING id_report`, c.CurrentGame, c.ModuleDate, kind, font.Bool).Scan(&id)
			if err != nil {
				return 0, err
			}
		}
		if _, err := c.DB.Exec(`UPDATE tdta_order_to_be_executed SET fi_execution_report=? WHERE id_order_to_be_executed=?`, id, o.id); err != nil {
			return 0, err
		}
		// Requery_Orders_To_Be_Executed runs before saving this order's result.
		c.rows, err = c.executableOrders(false, c.process)
		if err != nil {
			return 0, err
		}
		if _, err := c.DB.Exec(`UPDATE tdta_report SET fi_player_position=? WHERE id_report=? AND coalesce(fi_player_position,0)=0`, o.position, id); err != nil {
			return 0, err
		}
	}
	// Append_CR_To_Report edits only nonempty languages lacking a CRLF.
	var en, de sql.NullString
	err := c.DB.QueryRow(`SELECT dm_text,dm_text_german FROM tdta_report WHERE id_report=?`, id).Scan(&en, &de)
	if err == sql.ErrNoRows {
		return id, c.warn("mstd_report: Append_CR_To_Report", "Called with non-existing report", 0)
	}
	if err != nil {
		return 0, err
	}
	changed := false
	for _, field := range []*sql.NullString{&en, &de} {
		if field.String != "" && !strings.HasSuffix(field.String, "\r\n") {
			field.String += "\r\n"
			changed = true
		}
	}
	if changed {
		_, err = c.DB.Exec(`UPDATE tdta_report SET dm_text=?,dm_text_german=? WHERE id_report=?`, en, de, id)
	}
	return id, err
}

// Get_Text does not require db_template_text and increments dl_times_used
// after warnings, unlike Fill_Template_Text in the compilation report.
func (c *simulationCycle) getText(id int) (reportText, error) {
	const proc = "mstd_string_and_text: Get_Text"
	var en, de sql.NullString
	err := c.DB.QueryRow(`SELECT dm_text,dm_text_german FROM tkey_text WHERE id_text=?`, id).Scan(&en, &de)
	if err == sql.ErrNoRows {
		return reportText{}, c.warn(proc, fmt.Sprintf("Unknown text #%d", id), 0)
	}
	if err != nil {
		return reportText{}, err
	}
	if !en.Valid {
		if err := c.warn(proc, fmt.Sprintf("Empty english text in text #%d", id), 0); err != nil {
			return reportText{}, err
		}
	}
	if !de.Valid {
		if err := c.warn(proc, fmt.Sprintf("Empty german text in text #%d", id), 0); err != nil {
			return reportText{}, err
		}
	}
	_, err = c.DB.Exec(`UPDATE tkey_text SET dl_times_used=dl_times_used+1 WHERE id_text=?`, id)
	return reportText{en.String, de.String}, err
}

// SETP_Param_SQL. Only these fixed identifiers enter SQL.
var positionFields = map[int64]string{
	1: "fi_Urlaubsvertretung", 2: "fi_send_report_mode", 3: "fi_receive_move_mode", 4: "fi_compression_format", 9: "fi_default_map",
	5: "db_password_protect_compressed", 6: "db_alternative_language", 7: "dl_default_retries",
	8: "db_default_order_urgency", 10: "db_translate_messages", 11: "db_numeric_report",
	12: "db_show_compiler_report", 13: "db_show_position_data", 14: "db_show_character_data",
	15: "db_show_building_data", 16: "db_show_habitation_data", 17: "db_show_estate_data",
	18: "db_show_group_data", 19: "db_group_events_by_object", 20: "db_sort_objects_by_id",
}

// Set_Position_Parameter and Set_Parameter_RS_Update. Each pair writes immediately;
// Set_Parameter_Finalize appends the accumulated text once at the end.
func (c *simulationCycle) setPosition(o queuedOrder, report int, args []string) (int, error) {
	status := 7
	var text reportText
	accepted := 0
	for i := 0; i < len(args); i += 2 {
		param, ok := literalLong(strings.Trim(args[i], "' "))
		field := positionFields[param]
		if !ok || field == "" {
			return 0, fmt.Errorf("unresolved SETP parameter %s for order #%d", args[i], o.id)
		}
		var previous sql.NullInt64
		if err := c.DB.QueryRow(`SELECT `+field+` FROM tkey_Mystic_Realms_position WHERE id_position=?`, o.position).Scan(&previous); err != nil {
			return 0, err
		}
		old := previous.Int64
		boolean := strings.HasPrefix(field, "db_")
		foreign := strings.HasPrefix(field, "fi_")
		raw := args[i+1]
		if quotedArg.MatchString(raw) {
			raw = strings.ReplaceAll(raw[1:len(raw)-1], "''", "'")
		}
		number := strings.Trim(raw, " ")
		var n int64
		var problem reportText
		valid := true
		switch {
		case foreign:
			var err error
			n, valid, problem, err = c.parameterID(field, raw)
			if err != nil {
				return 0, err
			}
		case numberArg.MatchString(number):
			if param == 7 {
				n, ok = literalLong(number)
				if !ok {
					return 0, fmt.Errorf("unresolved SETP retry overflow for order #%d", o.id)
				}
			} else {
				value, err := strconv.ParseFloat(number, 64)
				if err != nil {
					return 0, err
				}
				if value != 0 {
					n = 1
				}
			}
		case param != 7 && strings.EqualFold(raw, "true"):
			n = 1
		case param != 7 && strings.EqualFold(raw, "false"):
		case quotedArg.MatchString(args[i+1]):
			valid = false
		default:
			return 0, fmt.Errorf("unresolved SETP value for order #%d", o.id)
		}
		// SeaJay validates >=0. Capture SETP(7,-1) to distinguish an
		// assignment failure from an Update failure and record Jet's warning.
		if param == 7 && n < 0 {
			return 0, fmt.Errorf("unresolved negative retry validation for order #%d", o.id)
		}
		if boolean && old != 0 {
			old = 1
		}
		result := 1 // unchanged on; switched on/off are 3/4
		if valid {
			if !previous.Valid || old != n {
				result = 3
			}
			if boolean && n == 0 {
				result++
			}
			if _, err := c.DB.Exec(`UPDATE tkey_Mystic_Realms_position SET `+field+`=? WHERE id_position=?`, n, o.position); err != nil {
				return 0, err
			}
			accepted++
		} else {
			if !foreign {
				template, err := c.getText(9857)
				if err != nil {
					return 0, err
				}
				problem, err = fillNumbered(9857, template, true, reportText{"3", "3"}, reportText{raw, raw})
				if err != nil {
					return 0, err
				}
			}
			if !previous.Valid {
				return 0, fmt.Errorf("unresolved Null previous SETP value for order #%d", o.id)
			}
			// Set_Parameter_Status reverses the unchanged Boolean codes
			// on invalid input and replaces the supplied value with the old one.
			if boolean && old != 0 {
				result = 2
			}
			n = old
		}
		part, err := c.positionText(int(param), result, n, problem)
		if err != nil {
			return 0, err
		}
		text.en = concatSentences(text.en, part.en)
		text.de = concatSentences(text.de, part.de)
	}
	if accepted*2 < len(args) {
		status = 5
		if accepted > 0 {
			status = 6
		}
	}
	return c.parameterReport(report, status, text)
}

func (c *simulationCycle) parameterReport(report, status int, text reportText) (int, error) {
	const proc = "mstd_report: Add_Text_to_Report"
	if report <= 0 {
		return status, c.warn(proc, fmt.Sprintf("Invalid report #%d given", report), 0)
	}
	if text == (reportText{}) {
		return status, c.warn(proc, fmt.Sprintf("Text to be added to report #%d was empty.", report), 0)
	}
	// Append_CR_To_Report already terminated existing text in both languages.
	res, err := c.DB.Exec(`UPDATE tdta_report SET dm_text=CASE WHEN ?1='' THEN dm_text ELSE coalesce(dm_text,'')||?1 END,
		dm_text_german=CASE WHEN ?2='' THEN dm_text_german ELSE coalesce(dm_text_german,'')||?2 END WHERE id_report=?3`, text.en, text.de, report)
	if err != nil {
		return 0, err
	}
	if count, err := res.RowsAffected(); err != nil {
		return 0, err
	} else if count == 0 {
		return status, c.warn(proc, fmt.Sprintf("Could not find report #%d", report), 0)
	}
	return status, nil
}

// SETP_Param_Text. Labels 9859..9878 follow the parameter IDs.
func (c *simulationCycle) positionText(param, result int, n int64, problem reportText) (reportText, error) {
	id := 9858 + param
	label, err := c.getText(id)
	if err != nil {
		return reportText{}, err
	}
	change := strconv.Itoa(result - 1)
	var name reportText
	switch param {
	case 2, 3:
		err = c.DB.QueryRow(`SELECT ds_mailing_mode_name,ds_mailing_mode_name_german FROM tfix_mailing_mode WHERE id_mailing_mode=?`, n).Scan(&name.en, &name.de)
	case 4:
		err = c.DB.QueryRow(`SELECT ds_compression_format_name,ds_compression_format_name_german FROM tfix_compression_format WHERE id_compression_format=?`, n).Scan(&name.en, &name.de)
	case 7:
		value := strconv.FormatInt(n, 10)
		name = reportText{value, value}
	case 9:
		err = c.DB.QueryRow(`SELECT ds_map_name,ds_map_name_german FROM tkey_map WHERE id_map=?`, n).Scan(&name.en, &name.de)
	}
	if err != nil {
		return reportText{}, fmt.Errorf("unresolved SETP label for parameter %d value %d: %w", param, n, err)
	}
	switch param {
	case 4, 7, 9:
		main, err := c.getText(9880)
		if err != nil {
			return reportText{}, err
		}
		gender := "1"
		if param == 4 {
			gender = "3"
		}
		return fillNumbered(9880, main, false, reportText{gender, gender}, label, reportText{change, change}, name, problem)
	case 1:
		code, value := strconv.Itoa(result), ""
		if n > 0 {
			value = strconv.FormatInt(n, 10)
		}
		label, err = fillNumbered(id, label, false, reportText{code, code}, reportText{value, value})
	case 2, 3:
		label, err = fillNumbered(id, label, false, name)
	default:
		state := strconv.Itoa(result%2 + 1)
		label, err = fillNumbered(id, label, false, reportText{state, state})
	}
	if err != nil {
		return reportText{}, err
	}
	mainID := 9879
	if c.Rnd() >= 0.5 {
		mainID = 9881
	}
	main, err := c.getText(mainID)
	if err != nil {
		return reportText{}, err
	}
	return fillNumbered(mainID, main, true, reportText{change, change}, label, problem)
}

func concatSentences(a, b string) string {
	left, right := strings.TrimRight(a, " "), strings.TrimLeft(b, " ")
	if left == "" {
		return a + b
	}
	last := left[len(left)-1]
	const punctuation = `.;:,!?'"`
	if last == ')' && right != "" && strings.IndexByte(punctuation+")", right[0]) >= 0 {
		return left + right
	}
	if last == ')' || strings.IndexByte(punctuation, last) >= 0 {
		return left + " " + right
	}
	return a + b
}
