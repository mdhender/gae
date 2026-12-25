// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"database/sql"
	"fmt"
)

type supplyRecipient struct {
	id, race, group, people, building, buildingOwner int
}

// msim_day_end.Effects_Of_Supply (2883-2984), all NPC flags false.
// Each RecordClone is taken after the preceding pass. For grouped people
// the ordering game comes from the group or its immediate parent.
func (c *simulationCycle) effectsOfSupply() error {
	const characters = `SELECT c.id_character,c.fi_race,c.fi_soul_in_group,1 FROM tkey_character c `
	const living = ` WHERE c.id_character>0 AND c.dd_current_health>0 AND `
	const grouped = characters + `JOIN tkey_group g ON g.id_group=c.fi_soul_in_group AND g.id_group>0 `
	const soldiers = `SELECT s.id_soldier_unit,t.fi_race,s.fi_group,coalesce(s.dl_amount,0) FROM tkey_soldier_unit s
		JOIN tkey_soldier_type t ON t.id_soldier_type=s.fi_soldier_type JOIN tkey_group g ON g.id_group=s.fi_group `
	const parent = `JOIN tkey_group p ON p.id_group=g.fi_parent_group `
	const topGame = `g.fi_parent_group=0 AND g.cf_ordering_game=? ORDER BY 1`
	const parentGame = `g.fi_parent_group>0 AND p.cf_ordering_game=? ORDER BY 1`
	for pass, query := range []string{
		characters + living + `c.fi_soul_in_group=0 AND c.cf_ordering_game=? ORDER BY 1`,
		grouped + living + topGame,
		grouped + parent + living + parentGame,
		soldiers + `WHERE s.id_soldier_unit>0 AND ` + topGame,
		soldiers + parent + `WHERE s.id_soldier_unit>0 AND ` + parentGame,
	} {
		rows, err := c.DB.Query(query, c.CurrentGame)
		if err != nil {
			return err
		}
		var recipients []supplyRecipient
		for rows.Next() {
			var r supplyRecipient
			if err := rows.Scan(&r.id, &r.race, &r.group, &r.people); err != nil {
				rows.Close()
				return err
			}
			recipients = append(recipients, r)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, r := range recipients {
			if err := c.supplyPerson(r, pass < 3); err != nil {
				return err
			}
		}
	}
	// Effects_Of_Population_Supply_Kernel: the category effects are inside
	// Case gci_HABITATION. Estates only read fields on a successful roll.
	var estates, habitations int
	if err := c.DB.QueryRow(`SELECT (SELECT count(*) FROM tkey_estate WHERE cf_ordering_game=?),
		(SELECT count(*) FROM tkey_habitation WHERE cf_ordering_game=?)`, c.CurrentGame, c.CurrentGame).Scan(&estates, &habitations); err != nil {
		return err
	}
	for range estates {
		c.Rnd()
	}
	for range habitations {
		if float64(c.Rnd()) < 0.2 {
			// Capture two habitations with different markets and one successful
			// draw to establish which one Jet visits first (no ORDER BY).
			return fmt.Errorf("unresolved habitation population supply for game #%d", c.CurrentGame)
		}
	}
	return nil
}

// Effects_Of_Supply_Do_Auto_Odd_Job precedes even the no-food mutation.
func (c *simulationCycle) needsOddJob(id int) (bool, error) {
	var timeLeft float64
	if err := c.DB.QueryRow(`SELECT dn_time_left FROM tkey_character WHERE id_character=?`, id).Scan(&timeLeft); err != nil {
		return false, err
	}
	lazy, err := c.characterTrait(id, 14)
	if err != nil {
		return false, err
	}
	anti := 10000.0
	if lazy > 0 {
		anti = attributeEffect(9 / lazy)
	}
	if timeLeft-1.0/24 < 0.85*anti*(0.9+0.2*float64(c.Rnd())) {
		return false, nil
	}
	var money, price float64
	err = c.DB.QueryRow(`SELECT coalesce(sum(i.dn_money_value*(x.dl_amount+x.dn_fraction)),0),
		coalesce((SELECT dn_price FROM tkey_item WHERE id_item=2),1)
		FROM trel_character_x_item x JOIN tkey_item i ON i.id_item=x.fi_item WHERE x.fi_character=? AND i.db_money<>0`, id).Scan(&money, &price)
	if err != nil {
		return false, err
	}
	// The VBA passes the ambitious trait ID itself, not the trait value.
	return money <= attributeEffect(13)*(price*30)*(0.75+0.5*float64(c.Rnd())), nil
}

func (c *simulationCycle) supplyPerson(r supplyRecipient, character bool) error {
	kind := 25
	var oddJob bool
	var err error
	if character {
		kind = 6
		oddJob, err = c.needsOddJob(r.id)
		if err != nil {
			return err
		}
	}
	loc, err := c.locationUntil(kind, r.id, true)
	if err != nil {
		return err
	}
	if loc.kind == 5 {
		r.building = int(loc.id)
		// Location_Of_Until(..., HABITATION) continues past the building.
		if oddJob {
			err = c.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM tkey_building WHERE id_building=? AND fi_map<=0 AND fi_habitation>0)`, r.building).Scan(&oddJob)
			if err != nil {
				return err
			}
		}
	}
	if oddJob && (loc.kind == 13 || loc.kind == 5) {
		return fmt.Errorf("unresolved automatic odd job for character #%d", r.id)
	}
	if r.building > 0 {
		r.buildingOwner, err = c.supplyBuildingOwner(r.building)
		if err != nil {
			return err
		}
	}
	var noFood bool
	var specials, item, counter int
	mutations := `SELECT m.db_need_no_food,m.fi_special_supply,1 AS dy_counter FROM tkey_mutation m
		JOIN tkey_soldier_type t ON t.fi_mutation=m.id_mutation JOIN tkey_soldier_unit s ON s.fi_soldier_type=t.id_soldier_type
		WHERE m.id_mutation>0 AND s.id_soldier_unit=?`
	if character {
		mutations = `SELECT m.db_need_no_food,m.fi_special_supply,x.dy_counter FROM tkey_mutation m
			JOIN trel_character_x_mutation x ON x.fi_mutation=m.id_mutation
			WHERE m.id_mutation>0 AND x.db_momentarily_ineffective=0 AND x.fi_character=?`
	}
	err = c.DB.QueryRow(`SELECT count(*) FILTER(WHERE db_need_no_food<>0)>0,count(*) FILTER(WHERE fi_special_supply>0),
		coalesce(max(fi_special_supply),0),coalesce(max(dy_counter) FILTER(WHERE fi_special_supply>0),0) FROM (`+mutations+`)`, r.id).Scan(&noFood, &specials, &item, &counter)
	if err != nil {
		return err
	}
	var factor float32 = 1
	if r.race <= 0 {
		if err := c.warn("msim_economy: Race_Food_Consumption_Factor", fmt.Sprintf("Improper race #%d given.", r.race), 0); err != nil {
			return err
		}
	} else if err := c.DB.QueryRow(`SELECT coalesce((SELECT dn_food_consumption_factor FROM tkey_race WHERE id_race=?),1)`, r.race).Scan(&factor); err != nil {
		return err
	}
	if character && loc.kind == 0 {
		var soul, placed bool
		err = c.DB.QueryRow(`SELECT db_separated_soul<>0, CASE WHEN db_separated_soul THEN fi_soul_in_group>0 OR fi_soul_in_dungeon>0
			ELSE fi_group>0 OR fi_dungeon>0 END FROM tkey_character WHERE id_character=?`, r.id).Scan(&soul, &placed)
		if err != nil {
			return err
		}
		if !placed {
			name := "Character"
			if soul {
				name = "Soul of character"
			}
			if err := c.warn("mstd_game_object: Location_Of", fmt.Sprintf("%s #%d does not have a proper location!", name, r.id), 0); err != nil {
				return err
			}
		}
	}
	if noFood && specials == 0 {
		return nil
	}
	if !noFood {
		need := factor * float32(r.people)
		left := need
		if character && r.building > 0 && need > 0 {
			// Lodging uses the immediate Location_Of, unlike the fourth
			// inventory. A group or dungeon in this building doesn't qualify.
			var fee float32
			err = c.DB.QueryRow(`SELECT coalesce(b.dn_entry_fee,0) FROM tkey_character c
				JOIN tkey_building b ON b.id_building=CASE WHEN c.db_separated_soul THEN c.fi_soul_in_building ELSE c.fi_building END
				JOIN tfix_building_type t ON t.id_building_type=b.fi_building_type
				WHERE c.id_character=? AND b.id_building=? AND (t.db_lodging<>0 OR t.db_serve_food<>0)`, r.id, r.building).Scan(&fee)
			if err == nil {
				if charge := need * fee; charge > 0 {
					if err := c.chargeLodging(r.id, float64(charge)); err != nil {
						return err
					}
				} else {
					left = 0
				}
			} else if err != sql.ErrNoRows {
				return err
			}
		}
		left, err = c.consumeFood(r, character, left, 0)
		if err != nil {
			return err
		}
		// VBA And evaluates Random_Variation for soldiers and full stacks too.
		skip := float64(need) * 0.333 * (0.9 + 0.2*float64(c.Rnd()))
		if left > 0 && (!character || float64(left) > skip) {
			return fmt.Errorf("unresolved food shortage for object %d:%d", kind, r.id)
		}
	}
	if specials > 1 {
		return fmt.Errorf("unresolved special supply order for character #%d", r.id)
	}
	if specials == 1 {
		left, err := c.consumeFood(r, character, factor*float32(counter), item)
		if err != nil {
			return err
		}
		if left > 0 {
			return fmt.Errorf("unresolved special supply shortage for object %d:%d", kind, r.id)
		}
	}
	return nil
}

// Effects_Of_Supply_Check_For_Food visits the backpack, group, then an
// eligible parent group and building. A special supply replaces the edible predicate.
func (c *simulationCycle) consumeFood(r supplyRecipient, character bool, left float32, special int) (float32, error) {
	if character && left > 0 {
		if err := c.eatFrom("character", r.id, special, &left); err != nil {
			return left, err
		}
	}
	if r.group > 0 && left > 0 {
		if err := c.eatFrom("group", r.group, special, &left); err != nil || left <= 0 {
			return left, err
		}
		var parent int
		var same bool
		err := c.DB.QueryRow(`SELECT g.fi_parent_group,coalesce(g.cf_ordering_game_position>0 AND g.cf_ordering_game_position=p.cf_ordering_game_position,0)
		FROM tkey_group g LEFT JOIN tkey_group p ON p.id_group=g.fi_parent_group WHERE g.id_group=?`, r.group).Scan(&parent, &same)
		if err != nil {
			return left, err
		}
		if parent > 0 {
			if !same {
				return left, fmt.Errorf("unresolved supply alliance for groups #%d and #%d", r.group, parent)
			}
			if err := c.eatFrom("group", parent, special, &left); err != nil {
				return left, err
			}
		}
	}
	if r.buildingOwner > 0 && left > 0 {
		// Game_Position_Of compares the soldier unit's owner, but the
		// possession list requires the group to have a leader as well.
		payer := r.id
		if !character {
			var leader int
			err := c.DB.QueryRow(`SELECT s.fi_owning_character,g.fi_leading_character FROM tkey_soldier_unit s
				JOIN tkey_group g ON g.id_group=s.fi_group WHERE s.id_soldier_unit=?`, r.id).Scan(&payer, &leader)
			if err != nil || leader <= 0 {
				return left, err
			}
		}
		var same bool
		err := c.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM tkey_character o JOIN tkey_character p ON p.cf_ordering_game_position=o.cf_ordering_game_position
			WHERE o.id_character=? AND p.id_character=? AND o.cf_ordering_game_position>0)`, r.buildingOwner, payer).Scan(&same)
		if err != nil {
			return left, err
		}
		if !same {
			return left, fmt.Errorf("unresolved supply alliance for building #%d", r.building)
		}
		if err := c.eatFrom("building", r.building, special, &left); err != nil {
			return left, err
		}
	}
	return left, nil
}

func (c *simulationCycle) eatFrom(owner string, id, special int, left *float32) error {
	table := "trel_" + owner + "_x_item"
	// Access True is -1, so DESC puts False first for both Boolean keys.
	// Stop only if an actual tie is reached, before choosing a stack.
	const priority = `fi_activated_effect>0,db_divisible<>0,(dn_price/dn_food_supply_value)/(1+5*dn_spoil_chance)`
	rows, err := c.DB.Query(`SELECT fi_item,dl_amount,dn_fraction,dn_item_condition,dn_food_supply_value,db_divisible<>0,
		count(*) OVER (PARTITION BY `+priority+`)
		FROM `+table+` JOIN tkey_item ON id_item=fi_item WHERE fi_`+owner+`=? AND dn_food_supply_value>0
		AND ((?2=0 AND db_edible<>0) OR (?2>0 AND fi_item=?2)) ORDER BY `+priority, id, special)
	if err != nil {
		return err
	}
	type stack struct {
		item, amount, ties         int
		fraction, condition, value float32
		divisible                  bool
	}
	var stacks []stack
	for rows.Next() {
		var s stack
		if err := rows.Scan(&s.item, &s.amount, &s.fraction, &s.condition, &s.value, &s.divisible, &s.ties); err != nil {
			rows.Close()
			return err
		}
		stacks = append(stacks, s)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, s := range stacks {
		if *left <= 0 {
			break
		}
		if s.ties > 1 {
			return fmt.Errorf("unresolved food stack order for %s #%d", owner, id)
		}
		// Change_Item_Amount subtracts need, NOT need divided by food
		// value. Only the subsequent countdown uses the original nutrition.
		available := (float32(s.amount) + s.fraction) * s.condition * s.value
		debit := *left
		if !s.divisible {
			debit = float32(int(*left + 1)) // Int(need + 1), even for integral need
		}
		if err := c.debitItem(owner, id, s.item, s.amount, s.fraction, float64(debit)); err != nil {
			return err
		}
		if !s.divisible {
			// Capture a one-item stack: does reading dn_item_condition after
			// Delete raise a DAO error or proceed to Give_Item_To?
			return fmt.Errorf("unresolved division of food item #%d for %s #%d", s.item, owner, id)
		}
		*left = max(0, *left-available)
	}
	return nil
}

// mstd_item_and_possession_list.Change_Item_Amount: Fix and Frac are
// applied separately, with the fraction stored in a Single before borrowing.
func (c *simulationCycle) debitItem(owner string, id, item, amount int, fraction float32, debit float64) error {
	whole := int(debit)
	amount -= whole
	fraction = float32(float64(fraction) - (debit - float64(whole)))
	if fraction < 0 {
		amount--
		fraction++
	}
	table := "trel_" + owner + "_x_item"
	where := ` WHERE fi_` + owner + `=? AND fi_item=?`
	if amount < 0 || amount == 0 && fraction <= 0 {
		_, err := c.DB.Exec(`DELETE FROM `+table+where, id, item)
		return err
	}
	_, err := c.DB.Exec(`UPDATE `+table+` SET dl_amount=?,dn_fraction=?`+where, amount, fraction, id, item)
	return err
}
