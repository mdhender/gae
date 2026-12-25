// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
)

// msim_set_parameter.Set_Account_Parameter (816-850). Neither the valid
// nor the all-invalid path reaches Set_Parameter_Finalize. Rendering the
// discarded text still consumes template uses and random draws.
func (c *simulationCycle) setAccount(o queuedOrder, args []string) (int, error) {
	const proc = "msim_set_parameter: Set_Account_Parameter"
	var address, country sql.NullInt64
	var allow sql.NullBool
	err := c.DB.QueryRow(`SELECT s.fi_Adresse,s.db_immer_Urlaubsvertretung_zulassen<>0,a.fi_Land
		FROM tkey_Mystic_Realms_position p LEFT JOIN tkey_Spielteilnehmer s ON s.id_Spielteilnehmer=p.fi_Spielteilnehmer
		LEFT JOIN tkey_Adressen a ON a.id_Adress_Nr=s.fi_Adresse WHERE p.id_position=?`, o.position).Scan(&address, &allow, &country)
	if err != nil {
		return 0, err
	}
	// SETA_Param_Init assigns both QDLookup results to Longs before use.
	if !address.Valid {
		return 0, c.warn(proc, "Invalid use of Null", 94)
	}
	for i := 0; i < len(args); i += 2 {
		param, ok := literalLong(strings.Trim(args[i], "' "))
		raw := args[i+1]
		if !ok || raw == "Null" {
			return 0, fmt.Errorf("unresolved SETA arguments for order #%d", o.id)
		}
		// SETA_Param_SQL takes CInt even though the compiler accepts Long.
		if param < -32768 || param > 32767 {
			return 0, c.warn(proc, "Overflow", 6)
		}
		if quotedArg.MatchString(raw) {
			raw = strings.ReplaceAll(raw[1:len(raw)-1], "''", "'")
		}
		switch param {
		case 1:
			if numberArg.MatchString(strings.Trim(raw, " ")) || strings.EqualFold(raw, "true") || strings.EqualFold(raw, "false") {
				break
			}
			template, err := c.getText(9857)
			if err != nil {
				return 0, err
			}
			if _, err := fillNumbered(9857, template, true, reportText{"3", "3"}, reportText{raw, raw}); err != nil {
				return 0, err
			}
			// SETA_Param_Text ignores txt_error for this Boolean.
			label, err := c.getText(9903)
			if err != nil {
				return 0, err
			}
			change, state := "0", "2"
			if allow.Bool {
				change, state = "1", "1"
			}
			if _, err := fillNumbered(9903, label, true, reportText{change, change}, reportText{state, state}); err != nil {
				return 0, err
			}
			continue
		case 2, 3:
			var format sql.NullString
			err := c.DB.QueryRow(`SELECT ds_date_format FROM tfix_Laender WHERE id_land=?`, country).Scan(&format)
			if err == sql.ErrNoRows {
				// SETA_Param_Date_Change reads ds_land_name at EOF while
				// constructing the warning, before it can log that warning.
				return 0, c.warn(proc, "No current record.", 3021)
			}
			if err != nil {
				return 0, err
			}
			// Capture 03/04/2008 with the account's format and a fixed
			// opposite bound to distinguish CDate's day/month interpretation.
			return 0, fmt.Errorf("unresolved SETA holiday date for order #%d (format %q)", o.id, format.String)
		case 8:
			_, valid, problem, err := c.parameterID("fi_Land", raw)
			if err != nil {
				return 0, err
			}
			if valid {
				break
			}
			if !country.Valid {
				return 0, fmt.Errorf("unresolved missing previous country for order #%d", o.id)
			}
			label, err := c.getText(9910)
			if err != nil {
				return 0, err
			}
			id := 9901
			if c.Rnd() >= 0.5 {
				id = 9902
			}
			main, err := c.getText(id)
			if err != nil {
				return 0, err
			}
			old := strconv.FormatInt(country.Int64, 10)
			if _, err := fillNumbered(id, main, true, reportText{"3", "3"}, label, reportText{"0", "0"}, reportText{old, old}, problem); err != nil {
				return 0, err
			}
			continue
		case 4, 5, 6, 7, 9, 10, 11, 12:
			// All supplied string values pass Set_Parameter_Data_Integrity.
		default:
			if err := c.warn("msim_set_parameter: SETA_Param_SQL", fmt.Sprintf("unknown i_type: %d", param), 0); err != nil {
				return 0, err
			}
			return 0, fmt.Errorf("unresolved malformed SETA field query for order #%d", o.id)
		}
		// SELECT ... AS param, but the backup remark reads rs_temp!parma.
		// DAO fails before either the remark or the edit, even if unchanged.
		return 0, c.warn(proc, "Item not found in this collection.", 3265)
	}
	// With no valid pair the timestamp assignment lacks rs_temp.Edit.
	return 0, c.warn(proc, "Update or CancelUpdate without AddNew or Edit.", 3020)
}
