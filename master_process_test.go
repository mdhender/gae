package gae

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func testStore(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// A synthetic, matching scenario for tests that exercise other routines.
func testWorld(t *testing.T, path string) *sql.DB {
	t.Helper()
	db := testStore(t, path)
	_, err := db.Exec(`INSERT INTO tfix_database_parameters VALUES (1,3,'world');
		INSERT INTO tkey_Mystic_Realms_scenario (id_scenario,ds_database_name) VALUES (3,'world');
		INSERT INTO tfix_order (id_order_code,ds_order_name,ds_order_name_german,ds_basic_routine)
		VALUES ('BMYS','StartTurn','Anfang','VerifyTurn'), ('EMYS','FinishTurn','Ende',NULL);
		INSERT INTO tkey_text(id_text,db_template_text,dm_text,dm_text_german) VALUES (509,1,'Compilation <#1>','Kompilierung <#1>'),
		(508,1,'Unknown <#1>','Unbekannt <#1>'),(511,1,'Errors <#1>: <#2> + <#3> = <#4>','Fehler <#1>: <#2> + <#3> = <#4>');
		INSERT INTO tfix_month (id_month,di_number_of_days) VALUES (1,30)`)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

// Source-derived, February 2008: msim_main.Master_Process (62-101),
// mstd_error.Warning (45-53) and mstd_current_game_status.Current_Game (127-142).
// These are not observations from a live Access run.
func TestMasterProcessEntryStops(t *testing.T) {
	const prefix = "Program error has occured in <msim_main: Master_Process>.\r\n\r\n"
	const badDays = prefix + "Number of days to simulate must be at least 1. Could not continue Master Process"
	previous := time.Date(2008, 2, 5, 16, 0, 0, 0, time.UTC)
	now := previous.Add(24 * time.Hour)
	initial := Engine{CurrentGame: 7, DebugOutput: true, SimulationStart: previous}
	missing := Engine{CurrentGame: -3, StopOnErrors: true, SimulationStart: previous}
	busy := Engine{CurrentGame: 9, StopOnErrors: true, SimulationStart: previous}
	selectGame := Engine{CurrentGame: 0, StopOnErrors: true, SimulationStart: now}
	for _, tc := range []struct {
		name     string
		id, days int16
		result   MasterEntry
		state    Engine
	}{
		{"zero days before lookup", -3, 0, MasterEntry{Warning: badDays}, initial},
		{"negative days before status", 9, -1, MasterEntry{Warning: badDays}, initial},
		{"missing game", -3, 1, MasterEntry{Warning: prefix + "Could not find game #-3. Could not continue Master Process"}, missing},
		{"parallel day end", 9, 2, MasterEntry{Warning: prefix + "Game #9 already being simulated. Could not continue Master Process"}, busy},
		{"selection before write", 0, 1, MasterEntry{Prompt: "There is no game currently selected.\r\nDo you want to select a game?"}, selectGame},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := initial
			e.DB = testStore(t, ":memory:")
			_, err := e.DB.Exec(`INSERT INTO tkey_Mystic_Realms_game (id_game, fi_simulation_status) VALUES (0,0),(9,4);
				CREATE TRIGGER reject_write BEFORE UPDATE ON tkey_Mystic_Realms_game
				BEGIN SELECT RAISE(ABORT, 'unexpected status write'); END`)
			if err != nil {
				t.Fatal(err)
			}
			got, err := e.BeginMasterProcess(tc.id, tc.days, MasterOptions{StopOnErrors: true}, now)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.result {
				t.Errorf("entry = %+v, want %+v", got, tc.result)
			}
			want := tc.state
			want.DB = e.DB
			if e != want {
				t.Errorf("engine = %+v, want %+v", e, want)
			}
		})
	}
}

// Source-derived: msim_main.Master_Process (94-101), mstd_global_constants
// (468-472), morg_player_order_execution.Set_Game_Simulation_Status (112-125)
// and mod_database_functionality.DSave (150-189), assuming a successful UPDATE.
func TestMasterProcessStartsOnce(t *testing.T) {
	now := time.Date(2008, 2, 6, 12, 34, 56, 0, time.UTC)
	for name, status := range map[string]any{"idle": 0, "null": nil} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "game.db")
			e := Engine{DB: testWorld(t, path), StopOnErrors: true}
			_, err := e.DB.Exec(`INSERT INTO tkey_Mystic_Realms_game (id_game, fi_simulation_status) VALUES (7, ?), (8, 0)`, status)
			if err != nil {
				t.Fatal(err)
			}
			got, err := e.BeginMasterProcess(7, 2, MasterOptions{DebugOutput: true}, now)
			if err != nil {
				t.Fatal(err)
			}
			want := Engine{
				DB:          e.DB,
				Scenario:    Scenario{ID: 3, MagicFactor: 1, FluctuationVariable: 2, LunarPhaseBase: 2},
				ModuleDate:  1,
				CurrentGame: 7, DebugOutput: true, SimulationStart: now,
			}
			if got != (MasterEntry{Started: true}) || e != want {
				t.Fatalf("entry = %+v, engine = %+v, want started with %+v", got, e, want)
			}

			if err := e.DB.Close(); err != nil {
				t.Fatal(err)
			}
			e.DB = testStore(t, path)
			var started, other int
			err = e.DB.QueryRow(`SELECT a.fi_simulation_status, b.fi_simulation_status
				FROM tkey_Mystic_Realms_game a, tkey_Mystic_Realms_game b
				WHERE a.id_game = 7 AND b.id_game = 8`).Scan(&started, &other)
			if err != nil || started != 1 || other != 0 {
				t.Fatalf("stored statuses = (%d, %d), want (1, 0); error: %v", started, other, err)
			}
			got, err = e.BeginMasterProcess(7, 1, MasterOptions{}, now.Add(time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			want.DB = e.DB
			want.DebugOutput = false
			const warning = "Program error has occured in <msim_main: Master_Process>.\r\n\r\nGame #7 already being simulated. Could not continue Master Process"
			if got != (MasterEntry{Warning: warning}) || e != want {
				t.Errorf("retry = %+v, engine = %+v, want busy with %+v", got, e, want)
			}
		})
	}
}
