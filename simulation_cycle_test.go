package gae

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func TestUpgradeTaskStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "game.db")
	db := testStore(t, path)
	_, err := db.Exec(`INSERT INTO tkey_Mystic_Realms_game (id_game) VALUES (7);
		INSERT INTO tdta_gamemaster_task (fi_game, db_task_completed) VALUES (7,0);
		DROP TABLE tfix_Kontobewegungstyp; DROP TABLE tdta_Kontobewegungsarchiv;
		ALTER TABLE tkey_Mystic_Realms_game DROP COLUMN db_test_mode;
		ALTER TABLE tkey_Mystic_Realms_game DROP COLUMN dl_free_beginning_moves;
		ALTER TABLE tkey_Mystic_Realms_game DROP COLUMN dc_move_line_cost;
		ALTER TABLE tkey_Mystic_Realms_game DROP COLUMN dc_minimum_move_cost;
		DROP TABLE tfix_order_synonym; DROP TABLE tkey_text; DROP TABLE tdta_report; DROP TABLE tdta_order_to_be_executed;
		ALTER TABLE tkey_Mystic_Realms_game DROP COLUMN dd_syntax_error_line_size;
		DROP VIEW qsel_Spielteilnehmer; DROP TABLE tkey_Adressen; DROP TABLE tkey_Spielteilnehmer;
		DROP TABLE tkey_Mystic_Realms_position; DROP TABLE tfix_watchdog_word;
		DROP TABLE ttmp_move_file; DROP TABLE ttmp_move_line; DROP TABLE tfix_order;
		DROP TABLE tfix_month; DROP TABLE tfix_database_parameters; DROP TABLE tkey_Mystic_Realms_scenario;
		ALTER TABLE tkey_Mystic_Realms_game DROP COLUMN dl_move_cycle;
		ALTER TABLE tkey_Mystic_Realms_game DROP COLUMN dl_simulation_cycle;
		ALTER TABLE tkey_Mystic_Realms_game DROP COLUMN dl_scenario_date_start;
		ALTER TABLE tkey_Mystic_Realms_game DROP COLUMN dl_random_seed_used;
		DROP TABLE tdta_simulation_log; PRAGMA user_version=1`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	e := Engine{DB: testWorld(t, path)}
	got, err := e.MasterProcess(7, 1, MasterOptions{SuppressGMTaskWarning: true}, time.Unix(0, 0))
	if err != nil || got.Remark == "" || got.BackupDay == nil {
		t.Fatalf("upgraded run %+v, error %v", got, err)
	}
}

// Source-derived: mstd_error.Simulation_Remark (245-262) emits two
// overflow entries, then discards further remarks across all games.
func TestSimulationLogOverflow(t *testing.T) {
	db := cycleStore(t, 0, 0)
	_, err := db.Exec(`WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i<100000)
		INSERT INTO tdta_simulation_log (fi_game) SELECT 8 FROM n;
		INSERT INTO tdta_gamemaster_task (fi_game, db_task_completed) VALUES (7,0)`)
	if err != nil {
		t.Fatal(err)
	}
	e := Engine{DB: db}
	if _, err := e.MasterProcess(7, 1, MasterOptions{SuppressGMTaskWarning: true}, time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	checkTrace(t, db, "status=1,mstd_error: Simulation_Remark@1,mstd_error: Simulation_Remark@1,date=1/0")
	var count int
	err = db.QueryRow(`SELECT COUNT(*) FROM tdta_simulation_log WHERE fi_game=7 AND db_error=1
		AND ds_entry_text='Simulation Log overflow. Maximum number of entries reached.'`).Scan(&count)
	if err != nil || count != 2 {
		t.Fatalf("overflow rows %d, error %v", count, err)
	}
}

// Capture writes, including updates that leave the same value in the row.
func cycleStore(t *testing.T, day, updated int) *sql.DB {
	t.Helper()
	db := testWorld(t, ":memory:")
	_, err := db.Exec(`INSERT INTO tkey_Mystic_Realms_game
		(id_game, dl_current_module_date, db_current_module_date_updated, ds_gamemaster_email)
		VALUES (7, ?, ?, 'gm@example.invalid');
		CREATE TABLE trace (event TEXT);
		CREATE TRIGGER status_write AFTER UPDATE OF fi_simulation_status ON tkey_Mystic_Realms_game
		BEGIN INSERT INTO trace VALUES ('status=' || NEW.fi_simulation_status); END;
		CREATE TRIGGER date_write AFTER UPDATE OF dl_current_module_date ON tkey_Mystic_Realms_game
		BEGIN INSERT INTO trace VALUES ('date=' || NEW.dl_current_module_date || '/' || NEW.db_current_module_date_updated); END;
		CREATE TRIGGER log_write AFTER INSERT ON tdta_simulation_log
		BEGIN INSERT INTO trace VALUES (NEW.ds_procedure || '@' || NEW.dl_module_day); END;`, day, updated)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func checkTrace(t *testing.T, db *sql.DB, want string) {
	t.Helper()
	var got string
	if err := db.QueryRow(`SELECT group_concat(event, ',' ORDER BY rowid) FROM trace`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("writes = %q, want %q", got, want)
	}
}

// February 2008 source: msim_main.GM_Task_Warning, Master_Process (112-186),
// mstd_error.Simulation_Warning (93-167), mstd_current_game_status.Current_Date.
func TestMasterProcessGMDecision(t *testing.T) {
	for _, answer := range []string{"yes", "no", "pending", "suppressed", "no on day one"} {
		t.Run(answer, func(t *testing.T) {
			day := 9
			if answer == "no on day one" {
				day = 1
			}
			db := cycleStore(t, day, 0)
			if _, err := db.Exec(`INSERT INTO tdta_gamemaster_task (fi_game, db_task_completed) VALUES (8,0)`); err != nil {
				t.Fatal(err)
			}
			e := Engine{DB: db}
			opts := MasterOptions{StopOnErrors: true, SuppressGMTaskWarning: answer == "suppressed"}
			calls := 0
			if answer != "pending" {
				opts.ConfirmGMTasks = func(entry MasterEntry) bool {
					calls++
					checkTrace(t, db, "status=1")
					if entry.EmailTo != "gm@example.invalid" || entry.Prompt != "There is 1 uncompleted gamemaster task.\r\nContinue anyway?" {
						t.Fatalf("prompt: %+v", entry)
					}
					return answer == "yes"
				}
			}
			got, err := e.MasterProcess(7, 3, opts, time.Unix(0, 0))
			if err != nil {
				t.Fatal(err)
			}
			wantCalls := 1
			if answer == "pending" || answer == "suppressed" {
				wantCalls = 0
			}
			if calls != wantCalls {
				t.Fatalf("prompted %d times, want %d", calls, wantCalls)
			}
			switch answer {
			case "pending":
				checkTrace(t, db, "status=1")
				if got.BackupDay != nil || !got.Started || got.Prompt == "" {
					t.Fatalf("pending: %+v", got)
				}
			case "yes", "suppressed":
				checkTrace(t, db, "status=1,msim_main: GM_Task_Warning@9,msim_main: Simulation_Cycle_Main@9")
				if !got.Started || !e.StopOnErrors || got.BackupDay == nil || *got.BackupDay != 8 || got.Remark != "There is 1 uncompleted gamemaster task which are being skipped." {
					t.Fatalf("continue: %+v", got)
				}
			default:
				if got.Started || got.BackupDay != nil || e.StopOnErrors || got.TaskFilter != "fi_game=7 AND db_task_completed=False" {
					t.Fatalf("decline: %+v", got)
				}
				const failure = "Master process failed because simulation cycle 1 was unsuccessful"
				if day == 1 {
					checkTrace(t, db, "status=1,status=0")
					if e.ModuleDate != 2 || got.Warning != "Program error has occured in <mstd_error: Simulation_Warning>.\r\n\r\nThere is no module date or game id yet!\r\nCould not record the following simulation warning:\r\n"+failure+"\r\nin msim_main: Master_Process" {
						t.Fatalf("fallback warning %q, date %d", got.Warning, e.ModuleDate)
					}
				} else {
					checkTrace(t, db, "status=1,msim_main: Master_Process@8,status=0")
					var logged string
					err := db.QueryRow(`SELECT ds_entry_text FROM tdta_simulation_log WHERE fi_game=7 AND db_error=1`).Scan(&logged)
					if err != nil || logged != failure || got.Warning != failure || e.ModuleDate != 9 {
						t.Fatalf("failure %q, date %d, error %v", logged, e.ModuleDate, err)
					}
				}
			}
		})
	}
}

// Source-derived: msim_main.Simulation_Cycle_Main (240-254),
// Simulation_Cycle_Preparation (328-351) and mstd_error.Simulation_Remark.
func TestMasterProcessBeforeBackup(t *testing.T) {
	for _, tc := range []struct {
		name         string
		day, updated int
		backup       int32
		writes       string
	}{
		{"first", 0, 0, 0, "1,msim_main: Simulation_Cycle_Preparation@1,date=1/0"},
		{"repeat first", 1, 0, 0, "1,msim_main: Simulation_Cycle_Preparation@1,date=1/0"},
		{"zero marked complete", 0, -1, 1, "2,msim_main: Simulation_Cycle_Preparation@2,date=1/0"},
		{"advance first", 1, 1, 1, "2,date=2/0"},
		{"advance later", 12, -1, 12, "13,date=13/0"},
		{"retry without write", 12, 0, 11, "12"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := cycleStore(t, tc.day, tc.updated)
			e := Engine{DB: db}
			got, err := e.MasterProcess(7, 2, MasterOptions{}, time.Unix(0, 0))
			if err != nil || !got.Started || got.BackupDay == nil || *got.BackupDay != tc.backup || e.ModuleDate != tc.backup+1 {
				t.Fatalf("result %+v date %d error %v", got, e.ModuleDate, err)
			}
			checkTrace(t, db, "status=1,msim_main: Simulation_Cycle_Main@"+tc.writes)
			if tc.backup == 0 {
				var text string
				err := db.QueryRow(`SELECT ds_entry_text FROM tdta_simulation_log WHERE id_simulation_log_entry=2 AND db_error=0`).Scan(&text)
				if err != nil || text != "Starting simulation cycle 1 which will simulate module date #1: This is the very first day of game #7" {
					t.Fatalf("first day remark %q, error %v", text, err)
				}
			}
		})
	}
}
