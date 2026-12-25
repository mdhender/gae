// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"testing"
	"time"
)

// Source-derived: msim_day_end.Recalculate_Positional_Fields and the three
// Store_* routines (3005-3220). Competing links distinguish the write order
// from Location_Of. Only main characters are filtered by scenario.
func TestDayEndPositions(t *testing.T) {
	e, opts := billingGame(t, `
		INSERT INTO trel_Mystic_Realms_module_in_scenario(fi_scenario,fi_game) VALUES(3,7),(3,8),(4,9);
		UPDATE tkey_Mystic_Realms_position SET fi_game=7,fi_main_character=1;
		INSERT INTO tkey_Mystic_Realms_position(id_position,fi_game,fi_main_character) VALUES(43,8,5),(44,9,6);
		INSERT INTO tkey_map(id_map,fi_game) VALUES(10,7),(11,8),(12,9);
		INSERT INTO tkey_character(id_character,fi_controlling_character,fi_body_map,fi_soul_map,fi_soul_in_group,cf_ordering_game_position) VALUES
		(1,0,10,11,0,0),(2,1,11,0,0,0),(3,2,10,10,31,0),(4,3,0,0,0,99),(5,0,0,0,0,0),(6,0,0,0,0,44);
		INSERT INTO tkey_title(id_title,fi_title_holder) VALUES(20,3);
		INSERT INTO tkey_estate(id_estate,fi_current_ruler,fi_map) VALUES(21,20,11);
		INSERT INTO tkey_habitation(id_habitation,fi_map,cf_ordering_game_position) VALUES(22,12,43);
		INSERT INTO tkey_building(id_building,fi_map,fi_estate,fi_habitation,fi_personal_possession,fi_titular_possession) VALUES(23,10,21,22,5,20);
		INSERT INTO tkey_dungeon(id_dungeon,fi_map,fi_building) VALUES(24,10,23);
		INSERT INTO tkey_group(id_group,fi_leading_character,fi_dungeon,fi_parent_group,fi_map) VALUES(30,5,24,0,0),(31,0,0,30,11);`, "StartTurn(7,42,Max,13,other)\rFinishTurn()")
	r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err != nil || r.Warning != "" {
		t.Fatalf("%+v: %v", r, err)
	}
	var characters string
	var ok bool
	err = e.DB.QueryRow(`SELECT group_concat(cf_ordering_game_position||':'||cf_ordering_game||':'||cf_physical_game ORDER BY id_character),
		(SELECT cf_ordering_game_position=42 AND cf_ordering_game=7 FROM tkey_estate) AND
		(SELECT cf_ordering_game_position=43 AND cf_ordering_game=8 FROM tkey_habitation) AND
		(SELECT cf_ordering_game_position=42 AND cf_ordering_game=7 AND cf_physical_game=9 FROM tkey_building) AND
		(SELECT cf_ordering_game_position=43 AND cf_ordering_game=8 AND cf_physical_game=9 FROM tkey_group WHERE id_group=30)
		FROM tkey_character`).Scan(&characters, &ok)
	if err != nil || !ok || characters != "42:7:8,42:7:0,42:7:9,0:0:0,43:8:0,0:0:0" {
		t.Fatalf("characters %q ownership %t: %v", characters, ok, err)
	}
}
