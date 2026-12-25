// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"database/sql"
	"fmt"
)

// Subtract_Time_For_Duties opens a fresh dynaset for each pass. In
// particular, a charge at zero can prevent a later charge on the same day.
func (d *simulationCycle) subtractDutyTime() error {
	const character = `SELECT c.id_character,c.dn_time_left,t.dn_daily_time_cost FROM tkey_character c `
	const characterFilter = ` JOIN tfix_duty_type t ON t.id_duty_type=x.fi_duty_type WHERE c.cf_physical_game=? AND c.id_character>0`
	for pass, query := range []string{
		character + `JOIN tdta_character_duty x ON x.fi_character=c.id_character` + characterFilter,
		character + `JOIN tdta_group_duty x ON x.fi_group=c.fi_soul_in_group AND x.fi_group>0` + characterFilter,
		`SELECT s.id_soldier_unit,s.dn_time_left,t.dn_daily_time_cost FROM tkey_soldier_unit s
		JOIN tkey_group g ON g.id_group=s.fi_group JOIN tdta_group_duty x ON x.fi_group=g.id_group
		JOIN tfix_duty_type t ON t.id_duty_type=x.fi_duty_type WHERE g.cf_physical_game=? AND s.id_soldier_unit>0 AND x.fi_group>0`,
		character + `JOIN tkey_group g ON g.id_group=c.fi_soul_in_group AND g.id_group>0
		JOIN tdta_group_duty x ON x.fi_group=g.fi_parent_group AND x.fi_group>0` + characterFilter,
	} {
		rows, err := d.DB.Query(query+` AND t.id_duty_type>0 AND t.dn_daily_time_cost>0`, d.CurrentGame)
		if err != nil {
			return err
		}
		type charge struct {
			id   int
			left sql.NullFloat64
			cost float32
		}
		var charges []charge
		for rows.Next() {
			var c charge
			if err := rows.Scan(&c.id, &c.left, &c.cost); err != nil {
				rows.Close()
				return err
			}
			charges = append(charges, c)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, c := range charges {
			game, err := d.dutyGame(c.id, pass == 2)
			if err != nil {
				return err
			}
			if game != d.CurrentGame || !c.left.Valid || c.left.Float64 < 0 {
				continue
			}
			update := `UPDATE tkey_character SET dn_time_left=? WHERE id_character=?`
			if pass == 2 {
				update = `UPDATE tkey_soldier_unit SET dn_time_left=? WHERE id_soldier_unit=?`
			}
			if _, err := d.DB.Exec(update, float32(c.left.Float64)-c.cost, c.id); err != nil {
				return err
			}
		}
	}
	return nil
}

// Game_Of follows Location_Of_Until(..., gci_MAP) with location warnings
// disabled. The soul group used for billing need not be the actual location.
func (d *simulationCycle) dutyGame(id int, soldier bool) (int16, error) {
	var world, group, habitation, building, dungeon, estate sql.NullInt64
	var err error
	if soldier {
		err = d.DB.QueryRow(`SELECT fi_group FROM tkey_soldier_unit WHERE id_soldier_unit=?`, id).Scan(&group)
	} else {
		err = d.DB.QueryRow(`SELECT CASE WHEN db_separated_soul THEN fi_soul_map ELSE fi_body_map END,
		CASE WHEN db_separated_soul THEN fi_soul_in_habitation ELSE fi_habitation END,
		CASE WHEN db_separated_soul THEN fi_soul_in_building ELSE fi_building END,
		CASE WHEN db_separated_soul THEN fi_soul_in_dungeon ELSE fi_dungeon END,
		CASE WHEN db_separated_soul THEN fi_soul_in_group ELSE fi_group END FROM tkey_character WHERE id_character=?`, id).
			Scan(&world, &habitation, &building, &dungeon, &group)
	}
	seen := make(map[int64]bool)
	for err == nil && world.Int64 <= 0 && habitation.Int64 <= 0 && building.Int64 <= 0 && dungeon.Int64 <= 0 && group.Int64 > 0 {
		if seen[group.Int64] {
			return 0, fmt.Errorf("unresolved location cycle at group #%d", group.Int64)
		}
		seen[group.Int64] = true
		err = d.DB.QueryRow(`SELECT fi_parent_group,fi_map,fi_habitation,fi_building,fi_dungeon FROM tkey_group WHERE id_group=?`, group.Int64).
			Scan(&group, &world, &habitation, &building, &dungeon)
		if group.Int64 > 0 {
			world, habitation, building, dungeon = sql.NullInt64{}, sql.NullInt64{}, sql.NullInt64{}, sql.NullInt64{}
		}
	}
	if err == nil && world.Int64 <= 0 && habitation.Int64 <= 0 && building.Int64 <= 0 && dungeon.Int64 > 0 {
		err = d.DB.QueryRow(`SELECT fi_map,fi_habitation,fi_building FROM tkey_dungeon WHERE id_dungeon=?`, dungeon.Int64).Scan(&world, &habitation, &building)
	}
	if err == nil && world.Int64 <= 0 && habitation.Int64 <= 0 && building.Int64 > 0 {
		err = d.DB.QueryRow(`SELECT fi_map,fi_habitation,fi_estate FROM tkey_building WHERE id_building=?`, building.Int64).Scan(&world, &habitation, &estate)
	}
	if err == nil && world.Int64 <= 0 {
		if habitation.Int64 > 0 {
			err = d.DB.QueryRow(`SELECT fi_map FROM tkey_habitation WHERE id_habitation=?`, habitation.Int64).Scan(&world)
		} else if estate.Int64 > 0 {
			err = d.DB.QueryRow(`SELECT fi_map FROM tkey_estate WHERE id_estate=?`, estate.Int64).Scan(&world)
		}
	}
	if err != nil && err != sql.ErrNoRows {
		return 0, err
	}
	var game sql.NullInt16
	err = d.DB.QueryRow(`SELECT fi_game FROM tkey_map WHERE id_map=?`, max(0, world.Int64)).Scan(&game)
	if err == sql.ErrNoRows || err == nil && !game.Valid {
		return 0, d.warn("mstd_game_object: Game_Of", "Invalid use of Null", 94)
	}
	return game.Int16, err
}
