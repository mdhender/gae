// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"database/sql"
	"fmt"
	"math"
	"strings"
)

// Effects_Of_Supply_Read_Possession_Lists calls Owner_Of(building, False)
// before the race check. Personal ownership takes precedence over titles.
func (c *simulationCycle) supplyBuildingOwner(id int) (int, error) {
	const proc = "mstd_game_object: Owner_Of"
	var owner, title, world, town, estate int
	err := c.DB.QueryRow(`SELECT fi_personal_possession,fi_titular_possession,fi_map,fi_habitation,fi_estate FROM tkey_building WHERE id_building=?`, id).Scan(&owner, &title, &world, &town, &estate)
	if err == sql.ErrNoRows {
		return 0, c.warn(proc, fmt.Sprintf("Unknown building #%d given", id), 0)
	}
	if err != nil || owner > 0 {
		return owner, err
	}
	localRuler := title <= 0
	if localRuler {
		switch {
		case world > 0:
			return 0, nil
		case town > 0:
			var anarchy bool
			err = c.DB.QueryRow(`SELECT fi_current_ruler,fi_government_type=1 FROM tkey_habitation WHERE id_habitation=?`, town).Scan(&title, &anarchy)
			if err == sql.ErrNoRows {
				return 0, c.warn(proc, fmt.Sprintf("Unknown habitation #%d given", town), 0)
			}
			if err != nil {
				return 0, err
			}
			if title == 0 {
				return 0, c.warn(proc, fmt.Sprintf("Ownerless habitation #%d found", town), 0)
			}
			if anarchy {
				return 0, nil
			}
		case estate > 0:
			return 0, fmt.Errorf("unresolved siege ownership for estate #%d", estate)
		default:
			return 0, c.warn("mstd_game_object: Location_Of", fmt.Sprintf("Building #%d does not have a proper location!", id), 0)
		}
	}
	var prototype bool
	err = c.DB.QueryRow(`SELECT fi_title_holder,db_prototype<>0 FROM tkey_title WHERE id_title=?`, title).Scan(&owner, &prototype)
	if err == sql.ErrNoRows {
		return 0, c.warn(proc, fmt.Sprintf("Unknown title #%d given", title), 0)
	}
	if prototype {
		return 0, c.warn(proc, fmt.Sprintf("Prototype title #%d cannot belong to a specific character given", title), 0)
	}
	if err == nil && owner == 0 && localRuler {
		// Owner_Of(habitation) defaults to returning messages again.
		return 0, c.warn(proc, fmt.Sprintf("Ownerless title #%d found.", title), 0)
	}
	return owner, err
}

// msim_economy.Get_Money_From (1005 ff), character payer. Only the
// insufficient-funds path currently returns to the backpack search.
func (c *simulationCycle) chargeLodging(id int, charge float64) error {
	rows, err := c.DB.Query(`SELECT x.fi_item,x.dl_amount,x.dn_fraction,i.dn_money_value,i.db_divisible<>0
		FROM trel_character_x_item x JOIN tkey_item i ON i.id_item=x.fi_item
		WHERE x.fi_character=? AND i.db_money<>0 ORDER BY i.dn_money_value`, id)
	if err != nil {
		return err
	}
	type coin struct {
		item, amount    int
		fraction, value float32
		divisible       bool
	}
	var coins []coin
	var total float64
	for rows.Next() {
		var s coin
		if err := rows.Scan(&s.item, &s.amount, &s.fraction, &s.value, &s.divisible); err != nil {
			rows.Close()
			return err
		}
		// The initial sum includes fractions even for indivisible coins.
		total += float64(s.value * (float32(s.amount) + s.fraction))
		coins = append(coins, s)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if total < charge {
		// The caller discards txt_dummy, but Get_Text still counts the
		// lookup and can stop the simulation on a missing translation.
		text, err := c.getText(650)
		if err != nil {
			return err
		}
		// The name is the only standard insertion. Special templates can
		// draw random numbers even when the result is never displayed.
		for _, s := range []string{text.en, text.de} {
			if strings.Contains(strings.ReplaceAll(s, "<#1>", ""), "<#") {
				return fmt.Errorf("unresolved special template in text #650")
			}
		}
		return nil
	}
	// MovePrevious from EOF spends the largest denominations first.
	left := charge
	for i := len(coins) - 1; i >= 0 && left > 0; i-- {
		s := coins[i]
		if i > 0 && s.value == coins[i-1].value {
			// Capture two same-value coins with only one needed to pay.
			return fmt.Errorf("unresolved equal-value money order for character #%d", id)
		}
		quantity := float32(s.amount)
		if s.divisible {
			quantity += s.fraction
		}
		value := float64(quantity * s.value)
		switch {
		case left >= value:
			_, err = c.DB.Exec(`DELETE FROM trel_character_x_item WHERE fi_character=? AND fi_item=?`, id, s.item)
			left -= value
		case s.divisible:
			// mstd_math.Round sees a negative argument. Frac is signed,
			// so the >=0.5 branch never runs, even for -0.999.
			debit := math.Trunc(left/float64(s.value)*100) / 100
			err = c.debitItem("character", id, s.item, s.amount, s.fraction, debit)
			left = 0
		default:
			whole := math.Floor(left / float64(s.value))
			_, err = c.DB.Exec(`UPDATE trel_character_x_item SET dl_amount=dl_amount-? WHERE fi_character=? AND fi_item=?`, int(whole), id, s.item)
			left -= whole * float64(s.value)
		}
		if err != nil {
			return err
		}
	}
	if math.Round(left*100) > 0 {
		return fmt.Errorf("unresolved shilling change for character #%d", id)
	}
	// The debit precedes Eff_Skill_Level(Mathematics) and text #651.
	return fmt.Errorf("unresolved Character_Report_Exactness_Bonus after lodging payment for character #%d", id)
}
