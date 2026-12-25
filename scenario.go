// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Scenario holds the selection cached by Current_Scenario and the values
// reloaded at the start of each Master_Process, before the first GM check.
type Scenario struct {
	ID                  int16
	GameFilesDirectory  string
	MagicFactor         float32
	FluctuationSeed     int16
	FluctuationVariable float32
	LunarPhaseBase      float64
}

func (e *Engine) reloadScenario() (string, error) {
	const prompt = "No matching scenario has been found!\r\nDo you want to select the scenario?"
	id := e.Scenario.ID
	if id <= 0 {
		var database, current, original sql.NullString
		var found sql.NullInt16
		err := e.DB.QueryRow(`SELECT p.fi_scenario, p.ds_database_name, s.id_scenario,
			s.ds_database_name, s.ds_original_database_name FROM tfix_database_parameters p
			LEFT JOIN tkey_Mystic_Realms_scenario s ON s.id_scenario=p.fi_scenario LIMIT 1`).
			Scan(&id, &database, &found, &current, &original)
		if err != nil {
			return "", fmt.Errorf("read scenario parameters: %w", err)
		}
		if !found.Valid {
			// Get_Scenario compares s_message instead of assigning it in the EOF branch.
			return prompt, nil
		}
		matches := func(name sql.NullString) bool {
			return database.Valid && name.Valid && strings.EqualFold(database.String, name.String)
		}
		if !matches(current) && !matches(original) {
			return fmt.Sprintf("File names (DB parameters: %s; Seajay.mdb: %s) do not match.\r\n%s",
				strings.ToUpper(database.String), strings.ToUpper(current.String), prompt), nil
		}
	}
	s := Scenario{ID: id}
	err := e.DB.QueryRow(`SELECT coalesce(ds_game_files_directory,''), dn_magic_factor,
		di_magic_fluctuation_seed, dn_magic_fluctuation_variable
		FROM tkey_Mystic_Realms_scenario WHERE id_scenario=?`, id).Scan(&s.GameFilesDirectory,
		&s.MagicFactor, &s.FluctuationSeed, &s.FluctuationVariable)
	if err != nil {
		return "", fmt.Errorf("reload scenario %d: %w", id, err)
	}
	// The source field is a Jet Single, even when assigned to a Double.
	s.LunarPhaseBase = float64(s.FluctuationVariable)
	e.Scenario = s
	return "", nil
}

// Numeric branch of mstd_date.Get_Month. Month IDs need not be consecutive.
func (e *Engine) currentMonth() (int16, error) {
	var start int32
	if err := e.DB.QueryRow(`SELECT dl_scenario_starting_day FROM tkey_Mystic_Realms_scenario WHERE id_scenario=?`, e.Scenario.ID).Scan(&start); err != nil {
		return 0, fmt.Errorf("read scenario starting day: %w", err)
	}
	rows, err := e.DB.Query(`SELECT id_month, di_number_of_days, sum(di_number_of_days) OVER ()
		FROM tfix_month WHERE id_month > 0 ORDER BY id_month`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var remaining int64
	for rows.Next() {
		var id, days int16
		var year int64
		if err := rows.Scan(&id, &days, &year); err != nil {
			return 0, err
		}
		if year <= 0 {
			return 0, errors.New("Get_Month: nonpositive year length")
		}
		if remaining == 0 {
			remaining = (int64(e.ModuleDate) + int64(start) - 1) % year
			if remaining == 0 {
				remaining = year
			}
		}
		if remaining <= int64(days) {
			return id, nil
		}
		remaining -= int64(days)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return 0, errors.New("Get_Month: no matching month in tfix_month")
}
