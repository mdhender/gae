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
func (c *serialOrders) executionReport(o queuedOrder, id, kind int) (int, error) {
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
		c.rows, err = c.executableOrders(false)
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

// Set_Position_Parameter, Set_Parameter_RS_Update and SETP_Param_Text.
// Only default retries (7) is implemented. Each pair writes immediately;
// Set_Parameter_Finalize appends the accumulated text once at the end.
func (c *simulationCycle) setPosition(o queuedOrder, report int, args []string) (int, error) {
	status := 7
	var text reportText
	if len(args)%2 != 0 {
		status = 2
		text = reportText{"Wrong number or arguments given.", "Falsche Anzahl von Parametern gegeben."}
		args = nil
	}
	for i := 0; i < len(args); i += 2 {
		param, ok := literalLong(strings.Trim(args[i], "' "))
		if !ok || param != 7 {
			return 0, fmt.Errorf("unresolved SETP parameter %s for order #%d", args[i], o.id)
		}
		n, ok := literalLong(strings.Trim(args[i+1], "' "))
		if !ok {
			return 0, fmt.Errorf("unresolved SETP retry value for order #%d", o.id)
		}
		// SeaJay validates >=0. Capture SETP(7,-1) to distinguish an
		// assignment failure from an Update failure and record Jet's warning.
		if n < 0 {
			return 0, fmt.Errorf("unresolved negative retry validation for order #%d", o.id)
		}
		var unchanged bool
		if err := c.DB.QueryRow(`SELECT coalesce(dl_default_retries=?,0) FROM tkey_Mystic_Realms_position WHERE id_position=?`, n, o.position).Scan(&unchanged); err != nil {
			return 0, err
		}
		if _, err := c.DB.Exec(`UPDATE tkey_Mystic_Realms_position SET dl_default_retries=? WHERE id_position=?`, n, o.position); err != nil {
			return 0, err
		}
		label, err := c.getText(9865)
		if err != nil {
			return 0, err
		}
		main, err := c.getText(9880)
		if err != nil {
			return 0, err
		}
		change := "2" // ci_RESULT_SWITCHED_ON - 1
		if unchanged {
			change = "0"
		}
		value := strconv.FormatInt(n, 10)
		part, err := fillNumbered(9880, main, false, reportText{"1", "1"}, label, reportText{change, change}, reportText{value, value}, reportText{})
		if err != nil {
			return 0, err
		}
		text.en = concatSentences(text.en, part.en)
		text.de = concatSentences(text.de, part.de)
	}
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
