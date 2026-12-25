// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"strings"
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
		INSERT INTO tkey_item(id_item,db_edible,db_divisible,dn_food_supply_value) VALUES(2,1,1,1);
		INSERT INTO trel_character_x_item(fi_character,fi_item,dl_amount) VALUES(1,2,2),(2,2,1),(3,2,1);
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
		(SELECT group_concat(fi_character||':'||dl_amount ORDER BY fi_character)='1:1,3:1' FROM trel_character_x_item) AND
		(SELECT cf_ordering_game_position=43 AND cf_ordering_game=8 FROM tkey_habitation) AND
		(SELECT cf_ordering_game_position=42 AND cf_ordering_game=7 AND cf_physical_game=9 FROM tkey_building) AND
		(SELECT cf_ordering_game_position=43 AND cf_ordering_game=8 AND cf_physical_game=9 FROM tkey_group WHERE id_group=30)
		FROM tkey_character`).Scan(&characters, &ok)
	if err != nil || !ok || characters != "42:7:8,42:7:0,42:7:9,0:0:0,43:8:0,0:0:0" {
		t.Fatalf("characters %q ownership %t: %v", characters, ok, err)
	}
}

// Source-derived: msim_day_end.Effects_Of_Supply, Read_Possession_Lists,
// Check_For_Food and Effects_Of_Population_Supply_Kernel. The subgroup
// takes its game from the parent. Soldier health never filters these passes.
func TestSupplyPasses(t *testing.T) {
	db := testStore(t, ":memory:")
	_, err := db.Exec(`INSERT INTO tkey_group(id_group,fi_map,fi_parent_group,cf_ordering_game,cf_ordering_game_position)
		VALUES(10,1,0,7,42),(11,0,10,7,42),(12,1,0,8,43);
		INSERT INTO tkey_character(id_character,cf_ordering_game,fi_soul_in_group,fi_group,fi_body_map,dd_current_health,dn_time_left)
		VALUES(9,7,0,0,1,1,0),(8,8,10,10,0,1,0),(7,8,11,11,0,1,0),(6,7,12,12,0,1,0),(5,7,0,0,1,0,0);
		INSERT INTO tkey_soldier_type(id_soldier_type) VALUES(1);
		INSERT INTO tkey_soldier_unit(id_soldier_unit,fi_group,fi_soldier_type,dl_amount,dn_unwounded)
		VALUES(4,10,1,2,0),(3,11,1,3,1),(2,10,99,100,1);
		INSERT INTO tkey_mutation VALUES(1,1,3);
		INSERT INTO trel_character_x_mutation VALUES(7,1,0,2),(8,1,1,2);
		INSERT INTO tkey_item(id_item,db_edible,db_divisible,dn_food_supply_value,dn_price,dn_spoil_chance)
		VALUES(1,1,1,1,1,0),(2,1,1,0.5,2,1),(3,0,1,1,0,0);
		INSERT INTO trel_character_x_item(fi_character,fi_item,dl_amount,dn_item_condition)
		VALUES(9,1,3,1),(9,2,3,1),(8,2,1,0.5);
		INSERT INTO trel_group_x_item VALUES(10,1,10,0,1),(11,3,3,0,1);
		INSERT INTO tkey_estate(id_estate,cf_ordering_game) VALUES(1,7);
		INSERT INTO tkey_habitation(id_habitation,cf_ordering_game) VALUES(1,7);`)
	if err != nil {
		t.Fatal(err)
	}
	c := simulationCycle{&Engine{DB: db, CurrentGame: 7, random: randomReset(42)}, &MasterResult{}}
	if err := c.effectsOfSupply(); err != nil || c.Warning != "" {
		t.Fatalf("%v: %s", err, c.Warning)
	}
	// #9 spends one unit of faster-spoiling #2. #8 gets only 0.25 nutrition
	// from the backpack. #7 needs two non-edible #3 and no ordinary food.
	var ok bool
	err = db.QueryRow(`SELECT (SELECT count(*)=2 AND sum(dl_amount)=5 AND min(fi_character)=9 FROM trel_character_x_item)
		AND (SELECT dl_amount=2 FROM trel_character_x_item WHERE fi_character=9 AND fi_item=2)
		AND (SELECT dl_amount=4 AND dn_fraction=0.25 FROM trel_group_x_item WHERE fi_group=10)
		AND (SELECT dl_amount=1 FROM trel_group_x_item WHERE fi_group=11)`).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("inventories: %t, %v", ok, err)
	}
	// Three odd-job checks, four skip rolls, estate hit, habitation miss.
	if next := int(c.Rnd() * (1 << 24)); next != 1244408 {
		t.Fatalf("next draw %d", next)
	}
}

// Source-derived: Effects_Of_Supply_Kernel and Change_Item_Amount. The
// unsupported paths below stop after the debit, before creating a report.
func TestSupplyStops(t *testing.T) {
	for _, tc := range []struct {
		name, setup, stop string
		amount            float64
		next              int
	}{
		{"small deficit", `UPDATE trel_character_x_item SET dl_amount=0,dn_fraction=0.75`, "", 0, 2821683},
		{"shortage", `UPDATE trel_character_x_item SET dl_amount=0,dn_fraction=0.5`, "food shortage", 0, 2821683},
		{"indivisible", `UPDATE tkey_item SET db_divisible=0`, "division of food", 1, 10252336},
		{"tie", `INSERT INTO tkey_item(id_item,db_edible,db_divisible,dn_food_supply_value) VALUES(4,1,1,1);
			INSERT INTO trel_character_x_item(fi_character,fi_item,dl_amount) VALUES(1,4,1)`, "food stack order", 3, 10252336},
		{"race warning", `UPDATE tkey_character SET fi_race=0`, "Improper race #0 given.", 3, 10252336},
		{"odd job", `UPDATE tkey_character SET dn_time_left=1,fi_body_map=0,fi_habitation=3`, "automatic odd job", 3, 2821683},
		{"fraction", `INSERT INTO tkey_race(id_race,dn_food_consumption_factor) VALUES(1,1.25)`, "", 1.75, 2821683},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := testStore(t, ":memory:")
			_, err := db.Exec(`INSERT INTO tkey_character(id_character,cf_ordering_game,fi_body_map,dn_time_left) VALUES(1,7,1,0);
			INSERT INTO tkey_item(id_item,db_edible,db_divisible,dn_food_supply_value) VALUES(2,1,1,1);
			INSERT INTO trel_character_x_item(fi_character,fi_item,dl_amount) VALUES(1,2,3);` + tc.setup)
			if err != nil {
				t.Fatal(err)
			}
			c := simulationCycle{&Engine{DB: db, CurrentGame: 7, StopOnErrors: true, random: randomReset(42)}, &MasterResult{}}
			err = c.effectsOfSupply()
			if err == errSimulationStopped {
				if c.Warning != tc.stop || c.Warning == "" {
					t.Fatalf("warning %q", c.Warning)
				}
			} else if (err == nil) != (tc.stop == "") || err != nil && !strings.Contains(err.Error(), tc.stop) {
				t.Fatalf("got %v, want %q", err, tc.stop)
			}
			var amount float64
			err = db.QueryRow(`SELECT coalesce(sum(dl_amount+dn_fraction),0) FROM trel_character_x_item WHERE fi_item=2`).Scan(&amount)
			if err != nil || amount != tc.amount {
				t.Fatalf("amount %g: %v", amount, err)
			}
			if next := int(c.Rnd() * (1 << 24)); next != tc.next {
				t.Fatalf("next draw %d", next)
			}
		})
	}
}
