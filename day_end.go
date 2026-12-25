// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import "fmt"

// Simulation_Cycle_Main step 5, through the daily supply checks.
func (c *simulationCycle) startDayEnd() error {
	const proc = "msim_day_end: End_of_Simulation_Day_Checks"
	c.statusText = "End-of-day checks (cycle 1)"
	if err := c.simulationLog(c.ModuleDate, false, "msim_main: Simulation_Cycle_Main", c.statusText); err != nil {
		return err
	}
	if err := c.appendRemark(proc, "Calculating Game Positions Belonging"); err != nil {
		return err
	}
	// Store_Game_Position_Belonging_To clears all games, but omits habitations.
	if _, err := c.DB.Exec(`UPDATE tkey_character SET cf_ordering_game_position=0;
		UPDATE tkey_building SET cf_ordering_game_position=0;
		UPDATE tkey_group SET cf_ordering_game_position=0;
		UPDATE tkey_title SET cf_ordering_game_position=0;
		UPDATE tkey_estate SET cf_ordering_game_position=0;`); err != nil {
		return err
	}
	const mains = ` FROM tkey_Mystic_Realms_position p JOIN tkey_character c ON c.id_character=p.fi_main_character
		WHERE c.id_character>0 AND p.fi_game IN (SELECT fi_game FROM trel_Mystic_Realms_module_in_scenario WHERE fi_scenario=?)`
	// Capture two positions sharing a main character before choosing which
	// position wins the update when Jet has multiple matching source rows.
	var ambiguous bool
	if err := c.DB.QueryRow(`SELECT EXISTS(SELECT 1`+mains+` GROUP BY c.id_character HAVING count(*)>1)`, c.Scenario.ID).Scan(&ambiguous); err != nil {
		return err
	}
	if ambiguous {
		return fmt.Errorf("unresolved duplicate main character in scenario #%d", c.Scenario.ID)
	}
	if _, err := c.DB.Exec(`UPDATE tkey_character AS target SET cf_ordering_game_position=src.id_position
		FROM (SELECT c.id_character,p.id_position`+mains+`) src WHERE target.id_character=src.id_character`, c.Scenario.ID); err != nil {
		return err
	}
	// Two passes (gci_MAX_CHARACTER_CONTROL_TREE_DEPTH), then titles and
	// their possessions. Titular ownership can overwrite personal ownership.
	for _, link := range []struct{ target, field, owner string }{
		{"character", "fi_controlling_character", "character"},
		{"character", "fi_controlling_character", "character"},
		{"title", "fi_title_holder", "character"},
		{"estate", "fi_current_ruler", "title"},
		{"habitation", "fi_current_ruler", "title"},
		{"group", "fi_leading_character", "character"},
		{"building", "fi_personal_possession", "character"},
		{"building", "fi_titular_possession", "title"},
	} {
		query := fmt.Sprintf(`UPDATE tkey_%[1]s AS t SET cf_ordering_game_position=o.cf_ordering_game_position
			FROM tkey_%[3]s o WHERE t.id_%[1]s>0 AND t.%[2]s=o.id_%[3]s AND o.id_%[3]s>0 AND o.cf_ordering_game_position>0`, link.target, link.field, link.owner)
		if _, err := c.DB.Exec(query); err != nil {
			return err
		}
	}
	// Store_Physical_Game_Belonging uses successive writes, not Location_Of.
	// Characters always use soul fields, even when the soul is not separated.
	if _, err := c.DB.Exec(`UPDATE tkey_character SET cf_physical_game=0;
		UPDATE tkey_building SET cf_physical_game=0;
		UPDATE tkey_dungeon SET cf_physical_game=0;
		UPDATE tkey_group SET cf_physical_game=0;`); err != nil {
		return err
	}
	for _, link := range []struct{ target, field, source string }{
		{"building", "fi_map", "map"}, {"building", "fi_estate", "estate"}, {"building", "fi_habitation", "habitation"},
		{"dungeon", "fi_map", "map"}, {"dungeon", "fi_building", "building"}, {"dungeon", "fi_habitation", "habitation"},
		{"group", "fi_map", "map"}, {"group", "fi_dungeon", "dungeon"}, {"group", "fi_habitation", "habitation"},
		{"group", "fi_building", "building"}, {"group", "fi_parent_group", "group"},
		{"character", "fi_soul_map", "map"}, {"character", "fi_soul_in_building", "building"},
		{"character", "fi_soul_in_habitation", "habitation"}, {"character", "fi_soul_in_dungeon", "dungeon"},
		{"character", "fi_soul_in_group", "group"},
	} {
		game, join := "s.cf_physical_game", ""
		switch link.source {
		case "map":
			game = "s.fi_game"
		case "estate", "habitation":
			game, join = "m.fi_game", " JOIN tkey_map m ON m.id_map=s.fi_map"
		}
		query := fmt.Sprintf(`UPDATE tkey_%s AS t SET cf_physical_game=%s FROM tkey_%s s%s
			WHERE t.%[5]s>0 AND t.%[5]s=s.id_%[3]s`, link.target, game, link.source, join, link.field)
		if _, err := c.DB.Exec(query); err != nil {
			return err
		}
	}
	// Store_Game_Belonging clears all five tables before repopulating them.
	tables := []string{"tkey_habitation", "tkey_estate", "tkey_group", "tkey_building", "tkey_character"}
	for _, table := range tables {
		if _, err := c.DB.Exec(`UPDATE ` + table + ` SET cf_ordering_game=0`); err != nil {
			return err
		}
	}
	for _, table := range tables {
		if _, err := c.DB.Exec(`UPDATE ` + table + ` AS t SET cf_ordering_game=p.fi_game FROM tkey_Mystic_Realms_position p
			WHERE t.cf_ordering_game_position>0 AND t.cf_ordering_game_position=p.id_position`); err != nil {
			return err
		}
	}
	if err := c.appendRemark(proc, "End of Simulation Day Checks"); err != nil {
		return err
	}
	return c.effectsOfSupply()
}
