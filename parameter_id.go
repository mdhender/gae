// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
)

// SETP_Param_Data_Integrity_Special and Set_Parameter_ID_Check. The
// substitute uses the same map lookup as the default map, even though the
// result goes into fi_Urlaubsvertretung. Neither lookup filters by game.
func (c *simulationCycle) parameterID(field, raw string) (int64, bool, reportText, error) {
	query := `SELECT id_map,ds_map_name,ds_map_name_german,NULL FROM tkey_map`
	gender, noun := "1", "Karte"
	switch field {
	case "fi_Land":
		query = `SELECT id_land,ds_land_name,ds_land_name_german,NULL FROM tfix_Laender`
		gender, noun = "3", "Land"
	case "fi_send_report_mode", "fi_receive_move_mode":
		query = `SELECT id_mailing_mode,ds_mailing_mode_name,ds_mailing_mode_name_german,NULL FROM tfix_mailing_mode`
		gender, noun = "2", "Versandmodus"
	case "fi_compression_format":
		query = `SELECT id_compression_format,ds_compression_format_name,ds_compression_format_name_german,ds_compression_extension FROM tfix_compression_format`
		gender, noun = "3", "Kompressionsverfahren"
	}
	number := strings.Trim(raw, " ")
	numeric := numberArg.MatchString(number)
	var id int64
	if numeric {
		var err error
		id, err = strconv.ParseInt(number, 10, 16)
		if err != nil {
			return 0, false, reportText{}, fmt.Errorf("unresolved %s CInt lookup %q", field, raw)
		}
	} else if strings.ContainsAny(raw, "*?#['") {
		return 0, false, reportText{}, fmt.Errorf("unresolved Access LIKE pattern %q", raw)
	}
	rows, err := c.DB.Query(query)
	if err != nil {
		return 0, false, reportText{}, err
	}
	defer rows.Close()
	prefix := strings.ToLower(raw)
	var matches, extensions int
	var extensionID int64
	for rows.Next() {
		var key int64
		var en, de, ext sql.NullString
		if err := rows.Scan(&key, &en, &de, &ext); err != nil {
			return 0, false, reportText{}, err
		}
		if numeric {
			if key == id {
				matches++
			}
			continue
		}
		if en.Valid && strings.HasPrefix(strings.ToLower(en.String), prefix) || de.Valid && strings.HasPrefix(strings.ToLower(de.String), prefix) {
			matches++
			id = key
		}
		if ext.Valid && strings.HasPrefix(strings.ToLower(ext.String), prefix) {
			extensions++
			extensionID = key
		}
	}
	if err := rows.Err(); err != nil {
		return 0, false, reportText{}, err
	}
	// Capture two matching names with opposite insertion and ID order
	// to establish which row the unordered Jet snapshot returns first.
	if matches > 1 || matches == 0 && extensions > 1 {
		return 0, false, reportText{}, fmt.Errorf("unresolved ambiguous %s prefix %q", field, raw)
	}
	if matches == 1 {
		if field == "fi_default_map" && (id < 0 || id > 255) {
			return 0, false, reportText{}, fmt.Errorf("unresolved SETP map byte overflow %d", id)
		}
		return id, true, reportText{}, nil
	}
	problem := "1"
	value := strconv.FormatInt(id, 10)
	// SETA_Param_Data_Integrity_Special sets NO_EQUAL_NAME even for IDs.
	if !numeric || field == "fi_Land" {
		problem = "2"
		// A second search by extension replaces v_value but never resets
		// the False integrity flag from the failed name search.
		if extensions == 1 {
			raw = strconv.FormatInt(extensionID, 10)
		}
		value = "'" + raw + "'"
	}
	template, err := c.getText(9856)
	if err != nil {
		return 0, false, reportText{}, err
	}
	text, err := fillNumbered(9856, template, true, reportText{gender, gender}, reportText{field[3:], noun}, reportText{problem, problem}, reportText{value, value}, reportText{"1", "1"}, reportText{"3", "3"})
	return 0, false, text, err
}
