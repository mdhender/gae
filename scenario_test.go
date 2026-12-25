// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"testing"
	"time"
)

// February 2008 source: msim_main.Master_Process (100-114),
// mstd_current_game_status.Current_Scenario/Get_Scenario and
// msim_magic_generator_energy.Magic_Factor_By_Scenario (1180-1204).
func TestScenarioReload(t *testing.T) {
	db := cycleStore(t, 8, 0)
	_, err := db.Exec(`UPDATE tkey_Mystic_Realms_scenario SET ds_database_name='renamed',
		ds_original_database_name='WORLD', ds_game_files_directory='old', dn_magic_factor=1.25,
		di_magic_fluctuation_seed=-3, dn_magic_fluctuation_variable=0.1;
		INSERT INTO tdta_gamemaster_task(fi_game,db_task_completed) VALUES(7,0)`)
	if err != nil {
		t.Fatal(err)
	}
	e := Engine{DB: db}
	want := Scenario{ID: 3, GameFilesDirectory: "old", MagicFactor: 1.25, FluctuationSeed: -3, FluctuationVariable: 0.1, LunarPhaseBase: float64(float32(0.1))}
	opts := MasterOptions{ConfirmGMTasks: func(MasterEntry) bool {
		if e.Scenario != want {
			t.Fatalf("scenario at GM check = %+v, want %+v", e.Scenario, want)
		}
		return false
	}}
	for run := range 2 {
		if run == 1 {
			// Current_Scenario reuses its ID, but Master_Process forces a fresh load.
			_, err = db.Exec(`UPDATE tfix_database_parameters SET fi_scenario=99;
				UPDATE tkey_Mystic_Realms_scenario SET ds_game_files_directory='new',dn_magic_factor=2.5`)
			if err != nil {
				t.Fatal(err)
			}
			want.GameFilesDirectory = "new"
			want.MagicFactor = 2.5
		}
		got, err := e.MasterProcess(7, 1, opts, time.Unix(0, 0))
		if err != nil || got.TaskFilter == "" || got.Started {
			t.Fatalf("run %d: %+v, %v", run, got, err)
		}
	}
}

// Get_Scenario's EOF branch compares s_message to a string, so the
// missing-row prompt lacks the prefix that the name mismatch branch sets.
func TestScenarioSelectionBeforeGMTasks(t *testing.T) {
	const prompt = "No matching scenario has been found!\r\nDo you want to select the scenario?"
	for _, tc := range []struct{ name, change, want string }{
		{"missing", "UPDATE tfix_database_parameters SET fi_scenario=99", prompt},
		{"mismatch", "UPDATE tfix_database_parameters SET ds_database_name='other'", "File names (DB parameters: OTHER; Seajay.mdb: WORLD) do not match.\r\n" + prompt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := cycleStore(t, 8, 1)
			if _, err := db.Exec(tc.change + `; INSERT INTO tdta_gamemaster_task(fi_game,db_task_completed) VALUES(7,0)`); err != nil {
				t.Fatal(err)
			}
			e := Engine{DB: db, ModuleDate: 15}
			opts := MasterOptions{ConfirmGMTasks: func(MasterEntry) bool { t.Fatal("unexpected GM prompt"); return false }}
			got, err := e.MasterProcess(7, 1, opts, time.Unix(0, 0))
			if err != nil || got.Prompt != tc.want || !got.Started || got.BackupDay != nil || e.ModuleDate != 15 {
				t.Fatalf("selection %+v, day %d, %v", got, e.ModuleDate, err)
			}
			checkTrace(t, db, "status=1")
		})
	}
}

// Source-derived: msim_main.Simulation_Cycle_Preparation (368-381),
// mstd_date.Get_Month (184-203), morg_player_order_compilation.Compile_Moves
// (180-188). Synthetic year: month 2 has 3 days, month 7 has 5, start day 2.
func TestCalendarAndCompileEntry(t *testing.T) {
	for _, tc := range []struct {
		name         string
		day, updated int
		month        int16
		mailDay      int32
	}{
		{"last day of first month", 2, 0, 2, 1},
		{"advance into next month", 2, 1, 7, 2},
		{"last day of year", 7, 0, 7, 6},
		{"year wraps", 8, 0, 2, 7},
		{"reloaded day after reset", 0, -1, 2, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := cycleStore(t, tc.day, tc.updated)
			_, err := db.Exec(`UPDATE tkey_Mystic_Realms_scenario SET dl_scenario_starting_day=2;
				DELETE FROM tfix_month; INSERT INTO tfix_month(id_month,di_number_of_days) VALUES (7,5),(0,100),(2,3);
				UPDATE tkey_Mystic_Realms_game SET dl_random_seed_used=42`)
			if err != nil {
				t.Fatal(err)
			}
			e := Engine{DB: db}
			got, err := e.MasterProcess(7, 1, MasterOptions{BackupRoot: t.TempDir(), MoveDirectory: t.TempDir()}, time.Unix(0, 0))
			if err != nil || got.IncomingMailDay == nil || *got.IncomingMailDay != tc.mailDay || e.ModuleMonth != tc.month || got.Warning != "" {
				t.Fatalf("compile entry %+v, month %d, %v", got, e.ModuleMonth, err)
			}
			if e.Rnd() != 15230513.0/16777216 {
				t.Fatal("calendar or compilation consumed a draw")
			}
		})
	}
}

// msim_main.Simulation_Cycle_Preparation resets the seed before Get_Month.
// This checks only that prefix. With no positive month IDs, capture the
// Get_Month_Err warning and whether Access enters compilation with month zero.
func TestMissingCalendarAfterReset(t *testing.T) {
	db := cycleStore(t, 7, 1)
	if _, err := db.Exec(`DELETE FROM tfix_month`); err != nil {
		t.Fatal(err)
	}
	e := Engine{DB: db}
	got, err := e.MasterProcess(7, 1, MasterOptions{BackupRoot: t.TempDir(), Timer: func() float32 { return 2 }}, time.Unix(0, 0))
	if err == nil || got.Seed == nil || *got.Seed != 200 || e.ModuleDate != 8 || got.IncomingMailDay != nil {
		t.Fatalf("missing calendar: %+v, day %d, %v", got, e.ModuleDate, err)
	}
	var seed int
	if err := db.QueryRow(`SELECT dl_random_seed_used FROM tkey_Mystic_Realms_game WHERE id_game=7`).Scan(&seed); err != nil || seed != 200 {
		t.Fatalf("stored seed = %d, error %v", seed, err)
	}
}

// msim_main.Simulation_Cycle_Main (254-261) announces compilation before
// Compile_Moves checks for a blank resolved path and returns early.
func TestMissingMovePath(t *testing.T) {
	db := cycleStore(t, 8, 0)
	e := Engine{DB: db}
	got, err := e.MasterProcess(7, 1, MasterOptions{BackupRoot: t.TempDir(), Timer: func() float32 { return 1 }}, time.Unix(0, 0))
	const warning = "Could not find move files path. Move compilation cancelled."
	if err != nil || got.Warning != warning || got.IncomingMailDay != nil || !got.Started || e.ModuleMonth != 1 {
		t.Fatalf("missing path %+v, %v", got, err)
	}
	var logged string
	err = db.QueryRow(`SELECT group_concat(ds_entry_text, '|' ORDER BY id_simulation_log_entry) FROM
		(SELECT * FROM tdta_simulation_log WHERE id_simulation_log_entry >=
		(SELECT min(id_simulation_log_entry) FROM tdta_simulation_log WHERE ds_entry_text='Compiling Moves (cycle 1)')
		ORDER BY id_simulation_log_entry LIMIT 5)`).Scan(&logged)
	if err != nil || logged != "Compiling Moves (cycle 1)|"+warning+"|Beginning-of-day Resets (cycle 1)|Beginning-of-day Resets (cycle 1): Beginning_of_Simulation_Day_Resets|Order Execution (cycle 1)" {
		t.Fatalf("log %q, %v", logged, err)
	}
}
