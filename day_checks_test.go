// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"math"
	"strings"
	"testing"
	"time"
)

// Synthetic direct-area world. Expectations below come from the February
// VBA, not a captured Access run. Soldier IDs precede the character range.
const dayWorld = `INSERT INTO tkey_plane(id_plane) VALUES(1);
	INSERT INTO tkey_map VALUES(2,7,1),(3,8,1);
	INSERT INTO tkey_area VALUES(2,0,0,4);
	INSERT INTO tkey_people(id_people) VALUES(11);
	INSERT INTO tkey_race(id_race,db_magical) VALUES(1,0),(2,1);
	INSERT INTO tfix_special_ability(id_special_ability) VALUES(8),(9);
	INSERT INTO tkey_group(id_group,cf_ordering_game,cf_physical_game,fi_map) VALUES(12,7,7,2),(13,7,7,3);
	INSERT INTO tkey_soldier_type(id_soldier_type) VALUES(1);
	INSERT INTO tkey_rural_pop_group VALUES(10,11);
	INSERT INTO tkey_urban_pop_group VALUES(20,22);
	INSERT INTO tkey_soldier_unit(id_soldier_unit,fi_group,fi_soldier_type,dl_amount,dn_freshness,dn_unwounded,dn_time_left,fi_origin_rural_pop_group,fi_origin_urban_pop_group)
	VALUES(5,12,1,4,0.25,0.5,NULL,10,20),(6,13,1,4,0.1,0.2,0,10,20);
	INSERT INTO tfix_ailment(id_ailment,dn_constitution_factor) VALUES(1,0.5);
	INSERT INTO trel_soldier_unit_x_ailment(fi_soldier_unit,fi_ailment) VALUES(5,1);
	INSERT INTO tkey_item VALUES(1,1);
	INSERT INTO trel_group_x_item VALUES(12,1,4,0.5,1);
	INSERT INTO tkey_character(id_character,cf_ordering_game,cf_physical_game,fi_body_map,fi_people,fi_race,dd_current_health,dd_current_freshness,dn_time_left,fi_travel_equipment)
	VALUES(7,7,7,2,11,1,0.5,0.25,-0.5,9),(8,8,7,2,11,2,0.4,0.25,0.25,3),(9,7,7,2,11,1,0,0.25,0,4);
	INSERT INTO ttmp_soldier_unit_day_begin(id_soldier_unit) VALUES(6);
	INSERT INTO ttmp_character_day_begin(id_character) VALUES(9);`

// Execute_Parallel_Day_Begin_Threads, Regain_Freshness, Regain_Health,
// Increase_Daily_Time and Flush_Local_Tables_To_Main_Tables.
func TestDayBeginRecovery(t *testing.T) {
	e, opts := billingGame(t, dayWorld+`
		CREATE TABLE writes(event TEXT);
		CREATE TRIGGER claim AFTER UPDATE ON tdta_organizational_threads BEGIN
		INSERT INTO writes VALUES(NEW.fi_gobject_type||':'||NEW.db_being_executed||NEW.db_finished); END;
		CREATE TRIGGER character_flush AFTER UPDATE ON tkey_character BEGIN INSERT INTO writes VALUES('character'); END;
		CREATE TRIGGER soldier_flush AFTER UPDATE ON tkey_soldier_unit BEGIN INSERT INTO writes VALUES('soldier'); END;`, "StartTurn(7,42,Max,13,other)\rFinishTurn()")
	r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err != nil || r.Warning != "" {
		t.Fatalf("%+v: %v", r, err)
	}
	var trace, logs string
	var staged int
	err = e.DB.QueryRow(`SELECT (SELECT group_concat(event ORDER BY rowid) FROM writes),
		(SELECT count(*) FROM ttmp_character_day_begin)+(SELECT count(*) FROM ttmp_soldier_unit_day_begin),
		group_concat(ds_entry_text,'|' ORDER BY id_simulation_log_entry) FROM tdta_simulation_log
		WHERE ds_procedure='msim_day_begin: Execute_Single_Parallel_Thread'`).Scan(&trace, &staged, &logs)
	if err != nil || trace != "25:10,25:11,6:10,6:11,character,character,soldier" || staged != 0 || logs != "Beginning-of-day Resets (cycle 1): Do soldier check for range 5 to 6|Beginning-of-day Resets (cycle 1): Do character check for range 7 to 9" {
		t.Fatalf("trace %q staged %d logs %q: %v", trace, staged, logs, err)
	}
	var health, fresh, left float64
	var equipment int
	for _, tc := range []struct {
		id                  int
		health, fresh, left float64
		equipment           int
	}{
		{7, 0.47515625, 0, 0.5, 9}, // Overwork costs .025 health before minimum recovery.
		{8, 0.4, 0.875, 1, 3},      // Cache slot zero suppresses magical healing despite flux 4.
		{9, 0, 0.25, 0, 0},         // Dead, including no reset of equipment.
	} {
		err = e.DB.QueryRow(`SELECT dd_current_health,dd_current_freshness,dn_time_left,fi_current_equipment FROM tkey_character WHERE id_character=?`, tc.id).Scan(&health, &fresh, &left, &equipment)
		if err != nil || math.Abs(health-tc.health) > 1e-14 || fresh != tc.fresh || left != tc.left || equipment != tc.equipment {
			t.Fatalf("character %d: %g %g %g %d: %v", tc.id, health, fresh, left, equipment, err)
		}
	}
	err = e.DB.QueryRow(`SELECT dn_unwounded,dn_freshness,dn_time_left FROM tkey_soldier_unit WHERE id_soldier_unit=5`).Scan(&health, &fresh, &left)
	if err != nil || health != float64(float32(0.50078125)) || fresh != 0.5 || left != 1 {
		t.Fatalf("soldier: %g %g %g: %v", health, fresh, left, err)
	}
}

// Character_Trait_Value, Increase_Daily_Time and Aura_Regeneration. With
// 29.53 lunar days the 29-term geometric sum first meets tolerance at step
// 20; the returned factor is the next midpoint, 1.0708184242248535.
func TestDayBeginAuraAndAmbition(t *testing.T) {
	e, opts := billingGame(t, dayWorld+`UPDATE tkey_character SET dd_current_soul_health=CASE id_character WHEN 7 THEN 0.25 ELSE -0.5 END;
		INSERT INTO tfix_character_trait VALUES(13,14,1,2),(14,13,-1,-1.5);
		INSERT INTO trel_character_x_character_trait VALUES(7,14,1,0),(8,13,0,0);`, "StartTurn(7,42,Max,13,other)\rFinishTurn()")
	if _, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id         int
		soul, left float64
	}{{7, 0.27899256154495394, 0}, {8, -0.4556446156069997, float64(float32(4.0 / 3))}} {
		var soul, left float64
		err := e.DB.QueryRow(`SELECT dd_current_soul_health,dn_time_left FROM tkey_character WHERE id_character=?`, tc.id).Scan(&soul, &left)
		if err != nil || math.Abs(soul-tc.soul) > 1e-14 || left != tc.left {
			t.Fatalf("character %d: aura %g time %g: %v", tc.id, soul, left, err)
		}
	}
}

// Execute_Parallel_Day_Begin_Threads orders by lower bound alone. A run
// with both kinds starting at 5 would distinguish the two possible orders.
func TestTiedDayRanges(t *testing.T) {
	e, opts := billingGame(t, dayWorld+`UPDATE tkey_character SET id_character=5 WHERE id_character=7;`, "StartTurn(7,42,Max,13,other)\rFinishTurn()")
	_, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err == nil || !strings.Contains(err.Error(), "unresolved day-begin range order") {
		t.Fatalf("expected unresolved tie: %v", err)
	}
	var waiting int
	err = e.DB.QueryRow(`SELECT count(*) FROM tdta_organizational_threads WHERE dl_lower_bound=5 AND db_being_executed=0 AND db_finished=0`).Scan(&waiting)
	if err != nil || waiting != 2 {
		t.Fatalf("unclaimed ranges %d: %v", waiting, err)
	}
}

// A Stop in Has_Special_Ability or a still unresolved Self_Heal_Ailments
// must not finish the character range or flush the previous soldier edits.
func TestInterruptedDayBegin(t *testing.T) {
	for _, tc := range []struct{ name, setup, problem string }{
		{"warning", `INSERT INTO trel_race_x_special_ability VALUES(1,9); DELETE FROM tfix_special_ability WHERE id_special_ability=8; UPDATE tkey_character SET fi_race=2 WHERE id_character=7;`, ""},
		{"self heal", `INSERT INTO trel_character_x_ailment(fi_character,fi_ailment) VALUES(7,1); UPDATE tfix_ailment SET dn_self_heal_probability=0.4;`, "Self_Heal_Ailments"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, opts := billingGame(t, dayWorld+tc.setup, "StartTurn(7,42,Max,13,other)\rFinishTurn()")
			opts.StopOnErrors = true
			r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
			if tc.problem == "" {
				if err != nil || r.Warning != "Unknown special ability #8 given" {
					t.Fatalf("%+v: %v", r, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.problem) || r.Warning != "" {
				t.Fatalf("%+v: %v", r, err)
			}
			var flags string
			var status int
			var fresh, staged float64
			err = e.DB.QueryRow(`SELECT fi_simulation_status,(SELECT group_concat(db_being_executed||db_finished ORDER BY dl_lower_bound) FROM tdta_organizational_threads),
				(SELECT dn_freshness FROM tkey_soldier_unit WHERE id_soldier_unit=5),(SELECT dn_freshness FROM ttmp_soldier_unit_day_begin WHERE id_soldier_unit=5)
				FROM tkey_Mystic_Realms_game WHERE id_game=7`).Scan(&status, &flags, &fresh, &staged)
			if err != nil || status != 3 || flags != "11,10" || fresh != 0.25 || staged != 0.5 {
				t.Fatalf("status %d flags %q fresh %g staged %g: %v", status, flags, fresh, staged, err)
			}
		})
	}
}
