// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
)

// Do_Character_Checks and Do_Soldier_Checks use physical game inside the
// ranges constructed from ordering game. An ID between the endpoints can
// therefore be processed even when it did not contribute to the range.
func (d *simulationCycle) checkRange(kind, lo, hi int) error {
	query := `SELECT s.id_soldier_unit FROM tkey_soldier_unit s JOIN tkey_group g ON g.id_group=s.fi_group
		WHERE s.id_soldier_unit BETWEEN ? AND ? AND g.cf_physical_game=?`
	if kind == 6 {
		// The entire Self_Heal_Ailments pass precedes any AddNew. Don't
		// consume Personal_Luck draws in an assumed snapshot order.
		var heal bool
		err := d.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM tkey_character c JOIN tkey_race r ON r.id_race=c.fi_race
			JOIN trel_character_x_ailment x ON x.fi_character=c.id_character JOIN tfix_ailment a ON a.id_ailment=x.fi_ailment
			WHERE c.id_character BETWEEN ? AND ? AND c.cf_physical_game=? AND c.dd_current_health>0 AND a.dn_self_heal_probability>0)`, lo, hi, d.CurrentGame).Scan(&heal)
		if err != nil {
			return err
		}
		if heal {
			return fmt.Errorf("unresolved Self_Heal_Ailments in character range %d to %d", lo, hi)
		}
		query = `SELECT c.id_character FROM tkey_character c JOIN tkey_race r ON r.id_race=c.fi_race
			WHERE c.id_character BETWEEN ? AND ? AND c.cf_physical_game=? AND c.dd_current_health>0`
	}
	rows, err := d.DB.Query(query, lo, hi, d.CurrentGame)
	if err != nil {
		return err
	}
	var ids []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err := d.recoverObject(kind, id); err != nil {
			return err
		}
	}
	return nil
}

// Direct area locations only. Get_Area_Data_Cache_Index fills entries from
// index 1 but never assigns its function result. Regain_Health thus reads
// the zero-initialized temperature, terrain and flux at index 0 (414-450).
func (d *simulationCycle) recoverObject(kind, id int) error {
	var health, freshness, soul float64
	gain := 1.0
	var timeLeft, constitution float32
	var race, people, current, travel, group, low, high int
	var magical, hospitalized, prisoner, poor bool
	amount := 1
	if kind == 6 {
		var supported bool
		err := d.DB.QueryRow(`SELECT c.dd_current_health,c.dd_current_freshness,c.dn_time_left,c.dn_constitution,
			c.fi_race,c.fi_people,c.fi_current_equipment,c.fi_travel_equipment,r.fi_minimum_temperature,r.fi_maximum_temperature,
			r.db_magical<>0,c.db_hospitalized<>0,c.db_enslaved<>0 OR c.db_imprisoned<>0,c.db_currently_moving<>0 OR c.fi_social_class<=1,
			c.dd_current_soul_health,coalesce(c.db_separated_soul=0 AND c.fi_body_map>0 AND p.db_material<>0 AND a.dn_magic_flux IS NOT NULL,0)
			FROM tkey_character c JOIN tkey_race r ON r.id_race=c.fi_race
			LEFT JOIN tkey_map m ON m.id_map=c.fi_body_map LEFT JOIN tkey_plane p ON p.id_plane=m.fi_plane
			LEFT JOIN tkey_area a ON a.fi_map=c.fi_body_map AND a.id_x_coord=c.fi_body_x_coord AND a.id_y_coord=c.fi_body_y_coord
			WHERE c.id_character=?`, id).Scan(&health, &freshness, &timeLeft, &constitution, &race, &people, &current, &travel, &low, &high, &magical, &hospitalized, &prisoner, &poor, &soul, &supported)
		if err != nil {
			return fmt.Errorf("character #%d day check: %w", id, err)
		}
		if !supported {
			return fmt.Errorf("unresolved character #%d location or spirit space", id)
		}
		ambition, err := d.characterTrait(id, 13)
		if err != nil {
			return err
		}
		gain = attributeEffect(ambition)
	} else {
		// The second SQL assignment in Do_Soldier_Checks replaces the first.
		// Game_Of checks the map even when the group passed the physical filter.
		var game sql.NullInt64
		var alive, area bool
		err := d.DB.QueryRow(`SELECT g.id_group,m.fi_game,coalesce(s.dl_amount>0 AND s.dn_unwounded>0,0),a.dn_magic_flux IS NOT NULL
			FROM tkey_soldier_unit s JOIN tkey_group g ON g.id_group=s.fi_group
			LEFT JOIN tkey_map m ON m.id_map=g.fi_map AND g.fi_map>0 AND g.fi_parent_group<=0
			LEFT JOIN tkey_area a ON a.fi_map=m.id_map AND a.id_x_coord=g.fi_x_coord AND a.id_y_coord=g.fi_y_coord
			WHERE s.id_soldier_unit=?`, id).Scan(&group, &game, &alive, &area)
		if err != nil {
			return err
		}
		if !game.Valid {
			return fmt.Errorf("unresolved Game_Of for soldier unit #%d", id)
		}
		if game.Int64 != int64(d.CurrentGame) || !alive {
			return nil
		}
		if !area {
			return fmt.Errorf("unresolved area for soldier unit #%d", id)
		}
		var fresh, unwounded float32
		var mutation int
		var origin bool
		err = d.DB.QueryRow(`SELECT s.dn_unwounded,s.dn_freshness,coalesce(s.dn_time_left,0),s.dl_amount,s.db_prisoners<>0,
			r.id_race,r.dn_constitution,r.fi_minimum_temperature,r.fi_maximum_temperature,s.db_illusion<>0 OR r.db_magical<>0,
			t.fi_mutation,u.id_urban_pop_group IS NOT NULL AND v.fi_estate IS NOT NULL,
			CASE WHEN v.fi_estate>0 AND v.fi_people>0 THEN v.fi_people WHEN u.id_urban_pop_group>0 AND u.fi_people>0 THEN u.fi_people ELSE coalesce(s.fi_origin_people,0) END
			FROM tkey_soldier_unit s JOIN tkey_soldier_type t ON t.id_soldier_type=s.fi_soldier_type JOIN tkey_race r ON r.id_race=t.fi_race
			LEFT JOIN tkey_rural_pop_group v ON v.fi_estate=s.fi_origin_rural_pop_group LEFT JOIN tkey_urban_pop_group u ON u.id_urban_pop_group=s.fi_origin_urban_pop_group
			WHERE s.id_soldier_unit=?`, id).Scan(&unwounded, &fresh, &timeLeft, &amount, &prisoner, &race, &constitution, &low, &high, &magical, &mutation, &origin, &people)
		if err != nil {
			return fmt.Errorf("soldier unit #%d day check: %w", id, err)
		}
		if mutation != 0 {
			return fmt.Errorf("unresolved mutation for soldier unit #%d", id)
		}
		health, freshness = float64(unwounded), float64(fresh)
		var count int
		var factor float32
		err = d.DB.QueryRow(`SELECT count(*),coalesce(max(a.dn_constitution_factor),1) FROM trel_soldier_unit_x_ailment x
			JOIN tfix_ailment a ON a.id_ailment=x.fi_ailment WHERE x.fi_soldier_unit=? AND x.db_momentarily_ineffective=0`, id).Scan(&count, &factor)
		if err != nil {
			return err
		}
		if count > 1 {
			return fmt.Errorf("unresolved ailment factor order for soldier unit #%d", id)
		}
		constitution *= factor
		if !origin {
			people = 0
			if err := d.warn("mstd_soldier: Soldier_Unit_Belongs_To_People", fmt.Sprintf("No data for soldier unit #%d", id), 0); err != nil {
				return err
			}
		}
	}

	// Regain_Freshness and Attribute_Effect_Factor. A health carryover by
	// itself does not set b_modified_data. Soldier fields round on assignment.
	factor := attributeEffect(constitution)
	t := float64(timeLeft)
	weight := 0.5
	if t < 0 {
		weight = 2
	}
	value := freshness + weight*t + 0.5*factor
	if value < 0 {
		health = max(-1, min(1, health+value*0.1))
		if kind == 25 {
			if health < 0 {
				return fmt.Errorf("unresolved Jet validation for negative soldier health #%d", id)
			}
			health = float64(float32(health))
		}
	}
	value = max(0, min(1, value))
	modified := value != freshness
	freshness = value
	if kind == 25 {
		freshness = float64(float32(freshness))
	}
	if health > 0 {
		full, err := d.regenerates(kind, id, race, 9)
		if err != nil {
			return err
		}
		rate := 1.0
		if !full {
			rate = 0.025 * factor * max(t, 0.25) * max(freshness, 0.1)
			if !hospitalized {
				rate *= 0.5
			}
			if prisoner {
				rate *= 0.5
			}
			if !poor {
				var food float64
				if kind == 6 {
					err = d.DB.QueryRow(`SELECT coalesce(sum(dl_amount*dn_item_condition),0) FROM trel_character_x_item JOIN tkey_item ON fi_item=id_item WHERE fi_character=? AND db_edible<>0`, id).Scan(&food)
				} else {
					// The soldier snapshot reads only the first edible row, without ORDER BY.
					var n int
					err = d.DB.QueryRow(`SELECT count(*),coalesce(max((dl_amount+dn_fraction)*dn_item_condition),0) FROM trel_group_x_item JOIN tkey_item ON fi_item=id_item WHERE fi_group=? AND db_edible<>0`, group).Scan(&n, &food)
					if err == nil && n > 1 {
						return fmt.Errorf("unresolved edible item order for group #%d", group)
					}
				}
				if err != nil {
					return err
				}
				poor = food <= float64(amount)
			}
			if poor {
				rate *= 0.5
			}
			fast, err := d.regenerates(kind, id, race, 8)
			if err != nil {
				return err
			}
			if fast {
				rate *= 5
			}
		}
		if magical {
			rate = 0
		}
		var cold, hot int
		var hostility float32
		err = d.DB.QueryRow(`SELECT fi_minimum_temperature,fi_maximum_temperature,coalesce((SELECT dn_hostility FROM trel_race_x_terrain_type WHERE fi_race=? AND fi_terrain_type=0),0) FROM tkey_people WHERE id_people=?`, race, people).Scan(&cold, &hot, &hostility)
		if err != nil {
			return fmt.Errorf("unresolved Regain_Health people #%d: %w", people, err)
		}
		// Both temperature tests use Or, not And.
		if !(0 >= cold || 0 <= hot) {
			if 0 >= low || 0 <= high {
				rate *= 0.5
			} else {
				rate *= 0.25
			}
		}
		value = min(1, health+rate*math.Exp2(float64(hostility)))
		modified = modified || value != health
		health = value
	}
	if kind == 6 && soul < 1 {
		var err error
		soul, err = d.regenerateAura(soul)
		if err != nil {
			return err
		}
		modified = true
	} else {
		soul = 1 // AddNew default, even when the original value exceeds 1.
	}
	// Increase_Daily_Time caps the new balance at one day's gain.
	newTime := min(t+gain, gain)
	if !modified && newTime == t && travel == current {
		return nil
	}
	var err error
	if kind == 6 {
		_, err = d.DB.Exec(`INSERT INTO ttmp_character_day_begin(id_character,dd_current_health,dd_current_freshness,dd_current_soul_health,dn_time_left,fi_current_equipment) VALUES(?,?,?,?,?,?)`, id, health, freshness, soul, float32(newTime), travel)
	} else {
		_, err = d.DB.Exec(`INSERT INTO ttmp_soldier_unit_day_begin(id_soldier_unit,dn_unwounded,dn_freshness,dn_time_left) VALUES(?,?,?,?)`, id, float32(health), freshness, float32(newTime))
	}
	return err
}

// Character_Trait_Value (1861-1896) adds the stored variation even
// when the match was the opposite trait. No active match gives 3.
func (d *simulationCycle) characterTrait(id, trait int) (float32, error) {
	var matches int
	var variation float32
	err := d.DB.QueryRow(`SELECT count(*),coalesce(max(CASE WHEN x.db_extreme<>0 THEN t.dn_extreme_variation ELSE t.dn_basic_variation END),0)
		FROM trel_character_x_character_trait x JOIN tfix_character_trait t ON t.id_character_trait=x.fi_character_trait
		WHERE x.fi_character=? AND x.db_momentarily_forgotten=0 AND (x.fi_character_trait=? OR t.fi_opposite_trait=?)`, id, trait, trait).Scan(&matches, &variation)
	if matches > 1 {
		return 0, fmt.Errorf("unresolved trait #%d order for character #%d", trait, id)
	}
	return 3 + variation, err
}

// mstd_character.Attribute_Effect_Factor, medium=3, maximum=10000.
func attributeEffect(value float32) float64 {
	return min(10000, max(0.0001, float64(value)/3))
}

// msim_magic_generator_energy.Aura_Regeneration (1076-1143) caches by
// scenario. The convergence test uses the old factor, but returns the new one.
func (e *Engine) regenerateAura(soul float64) (float64, error) {
	if e.auraScenario != e.Scenario.ID {
		var lunar float32
		if err := e.DB.QueryRow(`SELECT dn_days_per_lunar_cycle FROM tkey_Mystic_Realms_scenario WHERE id_scenario=?`, e.Scenario.ID).Scan(&lunar); err != nil {
			return 0, err
		}
		days := float64(lunar)
		if days < 1 || days >= 32767 {
			return 0, fmt.Errorf("unresolved aura iteration for %g lunar days", days)
		}
		prev, factor := 1.0, 1.5
		for {
			aura := 0.0
			for i := 1; float64(i) <= days; i++ {
				aura = aura*factor + (1.0/3)/days
			}
			step := math.Abs(factor-prev) / 2
			prev = factor
			if aura < 1 {
				factor += step
			} else {
				factor -= step
			}
			if math.IsInf(aura, 0) || factor == prev {
				return 0, fmt.Errorf("unresolved aura convergence for %g lunar days", days)
			}
			if math.Abs(aura-1) < 0.00001 {
				break
			}
		}
		e.auraScenario, e.auraFactor, e.auraAddend = e.Scenario.ID, factor, 1/days*(1.0/3)
	}
	if soul < 0 {
		return min(1, soul/e.auraFactor+e.auraAddend), nil
	}
	return min(1, soul*e.auraFactor+e.auraAddend), nil
}

// Has_Special_Ability receives explicit zero local flux, so only nonmagical
// sources apply. Soldier mutations are stopped at the attribute lookup above.
func (d *simulationCycle) regenerates(kind, id, race, ability int) (bool, error) {
	var has bool
	err := d.DB.QueryRow(`SELECT (db_magical_if_by_race=0 AND ?1>0 AND EXISTS(SELECT 1 FROM trel_race_x_special_ability WHERE fi_race=?1 AND fi_special_ability=?2))
		OR (?3=6 AND db_magical_if_by_character=0 AND EXISTS(SELECT 1 FROM trel_character_x_special_ability WHERE fi_character=?4 AND fi_special_ability=?2 AND db_momentarily_ineffective=0))
		OR (?3=6 AND db_magical_if_by_mutation=0 AND EXISTS(SELECT 1 FROM trel_character_x_mutation JOIN trel_mutation_x_special_ability USING(fi_mutation) WHERE fi_character=?4 AND fi_special_ability=?2))
		FROM tfix_special_ability WHERE id_special_ability=?2`, race, ability, kind, id).Scan(&has)
	if errors.Is(err, sql.ErrNoRows) {
		return false, d.warn("mstd_game_object: Has_Special_Ability", fmt.Sprintf("Unknown special ability #%d given", ability), 0)
	}
	return has, err
}
