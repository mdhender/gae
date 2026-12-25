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
	kind := 6
	if soldier {
		kind = 25
	}
	location, err := d.orderLocation(kind, id)
	if err != nil {
		return 0, err
	}
	var game sql.NullInt16
	// Game_Of uses the returned ID even if a self-parent stopped the search.
	err = d.DB.QueryRow(`SELECT fi_game FROM tkey_map WHERE id_map=?`, location.id).Scan(&game)
	if err == sql.ErrNoRows || err == nil && !game.Valid {
		return 0, d.warn("mstd_game_object: Game_Of", "Invalid use of Null", 94)
	}
	return game.Int16, err
}

type location struct{ kind, id, x, y int64 }

// Location_Of_Until calls Location_Of with warnings disabled. A missing
// record returns the empty object. Map and plane are terminal, not areas.
func (d *simulationCycle) orderLocation(kind, id int) (location, error) {
	return d.locationUntil(kind, id, false)
}

func (d *simulationCycle) locationUntil(kind, id int, supply bool) (location, error) {
	var world, x, y, group, habitation, building, dungeon, estate sql.NullInt64
	var err error
	switch kind {
	case 4, 15, 18: // Cached GOBs have no second or third ID.
		return location{kind: int64(kind), id: int64(id)}, nil
	case 5:
		building.Int64 = int64(id)
	case 8:
		dungeon.Int64 = int64(id)
	case 10, 24: // A rural population group shares its estate's ID.
		estate.Int64 = int64(id)
	case 12:
		group.Int64 = int64(id)
	case 13:
		habitation.Int64 = int64(id)
	case 29:
		err = d.DB.QueryRow(`SELECT fi_habitation FROM tkey_urban_pop_group WHERE id_urban_pop_group=?`, id).Scan(&habitation)
	case 25:
		err = d.DB.QueryRow(`SELECT fi_group FROM tkey_soldier_unit WHERE id_soldier_unit=?`, id).Scan(&group)
	case 6:
		err = d.DB.QueryRow(`SELECT CASE WHEN db_separated_soul THEN fi_soul_map ELSE fi_body_map END,
		CASE WHEN db_separated_soul THEN fi_soul_x_coord ELSE fi_body_x_coord END,
		CASE WHEN db_separated_soul THEN fi_soul_y_coord ELSE fi_body_y_coord END,
		CASE WHEN db_separated_soul THEN fi_soul_in_habitation ELSE fi_habitation END,
		CASE WHEN db_separated_soul THEN fi_soul_in_building ELSE fi_building END,
		CASE WHEN db_separated_soul THEN fi_soul_in_dungeon ELSE fi_dungeon END,
		CASE WHEN db_separated_soul THEN fi_soul_in_group ELSE fi_group END FROM tkey_character WHERE id_character=?`, id).
			Scan(&world, &x, &y, &habitation, &building, &dungeon, &group)
	}
	seen := make(map[int64]bool)
	for err == nil && world.Int64 <= 0 && habitation.Int64 <= 0 && building.Int64 <= 0 && dungeon.Int64 <= 0 && group.Int64 > 0 {
		if seen[group.Int64] {
			return location{}, fmt.Errorf("unresolved location cycle at group #%d", group.Int64)
		}
		seen[group.Int64] = true
		current := group.Int64
		err = d.DB.QueryRow(`SELECT fi_parent_group,fi_map,fi_x_coord,fi_y_coord,fi_habitation,fi_building,fi_dungeon FROM tkey_group WHERE id_group=?`, current).
			Scan(&group, &world, &x, &y, &habitation, &building, &dungeon)
		if err == nil && group.Int64 == current {
			// Is_Same_GObject stops the search on the group itself.
			return location{kind: 12, id: current}, nil
		}
		if group.Int64 > 0 {
			world, habitation, building, dungeon = sql.NullInt64{}, sql.NullInt64{}, sql.NullInt64{}, sql.NullInt64{}
		}
	}
	if err == nil && world.Int64 <= 0 && habitation.Int64 <= 0 && building.Int64 <= 0 && dungeon.Int64 > 0 {
		err = d.DB.QueryRow(`SELECT fi_map,fi_x_coord,fi_y_coord,fi_habitation,fi_building FROM tkey_dungeon WHERE id_dungeon=?`, dungeon.Int64).Scan(&world, &x, &y, &habitation, &building)
	}
	if supply && err == nil && world.Int64 <= 0 {
		if habitation.Int64 > 0 {
			return location{kind: 13, id: habitation.Int64}, nil
		}
		if building.Int64 > 0 {
			return location{kind: 5, id: building.Int64}, nil
		}
	}
	if err == nil && world.Int64 <= 0 && habitation.Int64 <= 0 && building.Int64 > 0 {
		err = d.DB.QueryRow(`SELECT fi_map,fi_x_coord,fi_y_coord,fi_habitation,fi_estate FROM tkey_building WHERE id_building=?`, building.Int64).Scan(&world, &x, &y, &habitation, &estate)
	}
	if err == nil && world.Int64 <= 0 {
		if habitation.Int64 > 0 {
			err = d.DB.QueryRow(`SELECT fi_map,fi_x_coord,fi_y_coord FROM tkey_habitation WHERE id_habitation=?`, habitation.Int64).Scan(&world, &x, &y)
		} else if estate.Int64 > 0 {
			err = d.DB.QueryRow(`SELECT fi_map,fi_x_coord,fi_y_coord FROM tkey_estate WHERE id_estate=?`, estate.Int64).Scan(&world, &x, &y)
		}
	}
	if err == sql.ErrNoRows || err == nil && world.Int64 <= 0 {
		return location{}, nil
	}
	if err == nil && (!x.Valid || !y.Valid) {
		return location{}, fmt.Errorf("unresolved Null coordinates for object %d:%d", kind, id)
	}
	return location{4, world.Int64, x.Int64, y.Int64}, err
}
