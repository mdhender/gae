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
	"unicode"
	"unicode/utf8"
)

type reportText struct{ en, de string }

// mstd_report.Format_Compilation_Report_Line: Int(90 * .75) = 67.
// The wrapped indent is InStr's one-based position of the first space.
func reportLine(n int, line, comment string) string {
	s := fmt.Sprintf("%03d: %s", n, line)
	width, note := utf8.RuneCountInString(s), utf8.RuneCountInString(comment)
	if width+note >= 90 || note > 22 || width >= 67 {
		return s + "\r\n" + strings.Repeat(" ", strings.IndexByte(s, ' ')+1) + comment
	}
	return s + strings.Repeat(" ", 67-width) + comment
}

// Add_to_Compilation_Report creates the report on first use, so a 2nd pass
// after a rejected opening still gets a header.
func (c *moveCompiler) appendReport(text reportText) error {
	if c.CompilationReportID == 0 {
		if _, err := c.openReport(); err != nil {
			return err
		}
	}
	_, err := c.DB.Exec(`UPDATE tdta_report SET dm_text=coalesce(dm_text,'')||?,
		dm_text_german=coalesce(dm_text_german,'')||? WHERE id_report=?`, text.en+"\r\n", text.de+"\r\n", c.CompilationReportID)
	return err
}

func (c *moveCompiler) reportOrder(line, note reportText) error {
	return c.appendReport(reportText{reportLine(c.number, line.en, note.en), reportLine(c.number, line.de, note.de)})
}

// Fill_Template_Text and the numbered insertions of Fill_Template_String.
func (c *moveCompiler) template(id int, values ...reportText) (reportText, error) {
	var en, de sql.NullString
	err := c.DB.QueryRow(`SELECT dm_text,dm_text_german FROM tkey_text WHERE id_text=? AND db_template_text<>0`, id).Scan(&en, &de)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return reportText{}, err
	}
	for _, field := range []sql.NullString{en, de} {
		if !field.Valid {
			msg := fmt.Sprintf("Could not find text id #%d as a template text or there exist no template texts. Could not could not create filled in text", id)
			if err := c.warn("mstd_string_and_text: Fill_Template_Text", msg, 0); err != nil {
				return reportText{}, err
			}
		}
	}
	return fillNumbered(id, reportText{en.String, de.String}, true, values...)
}

// Fill_Special_Templates and Parse_Selection_List: flat numeric classifiers
// use a one-based, comma-separated list with optional double quotes.
var numberedChoice = regexp.MustCompile(`^<#([0-9]+)([ "][^<>\r\n]*)>`)
var choiceItem = regexp.MustCompile(`^ *(?:"((?:[^"]|"")*)" *|([^,"]+))(?:,|$)`)

func fillNumbered(id int, text reportText, capitalize bool, values ...reportText) (reportText, error) {
	for i, v := range values {
		marker := fmt.Sprintf("<#%d>", i+1)
		text.en = strings.ReplaceAll(text.en, marker, v.en)
		text.de = strings.ReplaceAll(text.de, marker, v.de)
	}
	for _, s := range []*string{&text.en, &text.de} {
		for {
			start := strings.Index(*s, "<#")
			if start < 0 {
				break
			}
			m := numberedChoice.FindStringSubmatch((*s)[start:])
			unknown := fmt.Errorf("unresolved special template in text #%d", id)
			if m == nil {
				return reportText{}, unknown
			}
			i, err := strconv.Atoi(m[1])
			if err != nil || i < 1 || i > len(values) {
				return reportText{}, unknown
			}
			value := values[i-1].en
			if s == &text.de {
				value = values[i-1].de
			}
			if strings.Contains(value, "<#") {
				return reportText{}, unknown
			}
			if numberArg.MatchString(value) {
				index, ok := literalLong(value)
				if !ok {
					return reportText{}, unknown
				}
				// Quoted entries retain spaces and commas. An index past
				// the last entry keeps the last value (Value_In_Bounds).
				list := strings.Trim(m[2], " ")
				for list != "" {
					item := choiceItem.FindStringSubmatch(list)
					if item == nil {
						return reportText{}, unknown
					}
					value = strings.ReplaceAll(item[1], `""`, `"`) + strings.Trim(item[2], " ")
					if index <= 1 {
						break
					}
					index--
					list = list[len(item[0]):]
				}
			}
			*s = strings.ReplaceAll(*s, m[0], value)
		}
		if strings.Contains(*s, ".") {
			r := []rune(*s)
			if capitalize {
				r[0] = unicode.ToUpper(r[0])
			}
			for i := 1; i+2 < len(r); i++ {
				if r[i] == '.' && unicode.IsLower(r[i-1]) {
					r[i+2] = unicode.ToUpper(r[i+2])
				}
			}
			*s = string(r)
		}
	}
	return text, nil
}

func reportHeader(title string) string {
	if utf8.RuneCountInString(strings.TrimLeft(title, " ")) < 90 {
		title = strings.Repeat(" ", max(0, (90-utf8.RuneCountInString(title))/2)) + strings.TrimLeft(title, " ")
	}
	return strings.Repeat("-", 90) + "\r\n" + title
}

func (c *moveCompiler) startReport(begin, german, call string) error {
	date, err := c.openReport()
	if err != nil {
		return err
	}
	return c.reportOrder(reportText{begin + call, german + call}, reportText{"OK default date=" + date.en, "OK Standarddatum=" + date.de})
}

// openReport finds or creates the compilation report and returns the date.
func (c *moveCompiler) openReport() (reportText, error) {
	var offset, year, days, prior int64
	var en, de sql.NullString
	err := c.DB.QueryRow(`SELECT dl_scenario_starting_day+?-2,dl_scenario_starting_year,
		(SELECT sum(di_number_of_days) FROM tfix_month WHERE id_month>0),
		(SELECT coalesce(sum(di_number_of_days),0) FROM tfix_month WHERE id_month>0 AND id_month<?),
		ds_month_name,ds_month_name_german FROM tkey_Mystic_Realms_scenario,tfix_month WHERE id_scenario=? AND id_month=?`,
		c.ModuleDate, c.ModuleMonth, c.Scenario.ID, c.ModuleMonth).Scan(&offset, &year, &days, &prior, &en, &de)
	if err != nil {
		return reportText{}, err
	}
	year += int64(math.Floor(float64(offset) / float64(days)))
	day := (offset + 1) % days
	if day == 0 {
		day = days
	}
	date := reportText{fmt.Sprintf("%02d-%s-%d", day-prior, en.String, year), fmt.Sprintf("%02d-%s-%d", day-prior, de.String, year)}
	// Add_to_Compilation_Report deliberately does not filter by game.
	err = c.DB.QueryRow(`SELECT id_report FROM tdta_report WHERE fi_player_position=? AND dl_module_day=? AND fi_report_type=2`, c.PositionPlayed, c.ModuleDate).Scan(&c.CompilationReportID)
	if errors.Is(err, sql.ErrNoRows) {
		err = c.DB.QueryRow(`INSERT INTO tdta_report(fi_game,fi_player_position,dl_module_day,fi_report_type,db_public,db_non_proportional_font)
			VALUES(?,?,?,2,0,1) RETURNING id_report`, c.CurrentGame, c.PositionPlayed, c.ModuleDate).Scan(&c.CompilationReportID)
		if err != nil {
			return reportText{}, err
		}
		title, err := c.template(509, date)
		if err != nil {
			return reportText{}, err
		}
		return date, c.appendReport(reportText{reportHeader(title.en), reportHeader(title.de)})
	}
	return date, err
}

func costText(cost float64) reportText {
	s := fmt.Sprintf("%.2f", cost)
	return reportText{s, strings.ReplaceAll(s, ".", ",")}
}

func (c *moveCompiler) finishReport(end, german string) error {
	if err := c.secondPass(); err != nil || c.UnresolvedLine != 0 {
		return err
	}
	return c.reportOrder(reportText{end + "()", german + "()"}, reportText{"OK", "OK"})
}

func (c *moveCompiler) reportTotals() error {
	rule := strings.Repeat("-", 45)
	if err := c.appendReport(reportText{rule, rule}); err != nil {
		return err
	}
	var rate float64
	if err := c.DB.QueryRow(`SELECT dd_syntax_error_line_size FROM tkey_Mystic_Realms_game WHERE id_game=?`, c.CurrentGame).Scan(&rate); err != nil {
		return err
	}
	c.SyntaxErrorCost = float64(c.SyntaxErrors) * rate
	n := strconv.Itoa(c.SyntaxErrors)
	foot, err := c.template(511, reportText{n, n}, costText(c.SyntaxErrorCost), costText(c.OrderCount), costText(c.SyntaxErrorCost+c.OrderCount))
	if err != nil {
		return err
	}
	if err := c.appendReport(foot); err != nil {
		return err
	}
	c.CompilationComplete = true
	return nil
}
