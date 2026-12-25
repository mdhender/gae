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
		DROP TABLE trel_Mystic_Realms_module_in_scenario; DROP TABLE tkey_title;
		DROP TABLE tdta_simulation_process; DROP TABLE tfix_Laender; DROP TABLE tfix_mailing_mode; DROP TABLE tfix_compression_format;
		DROP TABLE tfix_report_type; DROP TABLE tfix_duty_type; DROP TABLE tdta_character_duty; DROP TABLE tdta_group_duty;
		DROP TABLE tkey_habitation; DROP TABLE tkey_estate; DROP TABLE tkey_building; DROP TABLE tkey_dungeon;
		DROP TABLE tfix_building_type; DROP TABLE trel_building_x_item;
		DROP TABLE ttmp_character_day_begin; DROP TABLE ttmp_soldier_unit_day_begin;
		DROP TABLE tkey_map; DROP TABLE tkey_plane; DROP TABLE tkey_area; DROP TABLE tkey_people; DROP TABLE tkey_race;
		DROP TABLE trel_race_x_terrain_type; DROP TABLE tkey_soldier_type; DROP TABLE tkey_rural_pop_group; DROP TABLE tkey_urban_pop_group;
		DROP TABLE tfix_character_trait; DROP TABLE trel_character_x_character_trait; DROP TABLE tfix_special_ability; DROP TABLE trel_character_x_special_ability;
		DROP TABLE trel_race_x_special_ability; DROP TABLE trel_character_x_mutation; DROP TABLE trel_mutation_x_special_ability;
		DROP TABLE tkey_mutation; DROP TABLE tkey_item; DROP TABLE trel_character_x_item; DROP TABLE trel_group_x_item;
		DROP TABLE tdta_organizational_threads; DROP TABLE trel_soldier_unit_x_ailment; DROP TABLE trel_character_x_ailment;
		DROP TABLE tfix_ailment; DROP TABLE tkey_soldier_unit; DROP TABLE tkey_group; DROP TABLE tkey_character;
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

// Source-derived: msim_day_begin.Beginning_of_Simulation_Day_Resets (75-95),
// Prepare_Parallel_Execution_Threads (281-359) and Apply_Health_And_Fatigue_Loss_By_Ailments.
func TestDayBeginPreparation(t *testing.T) {
	e, opts := billingGame(t, `INSERT INTO tdta_order_to_be_executed(fi_game,fi_position) VALUES(7,43),(8,44),(8,42),(7,NULL);
		INSERT INTO tdta_organizational_threads VALUES(7,4,6,10,20,1,1),(8,4,6,30,40,1,1);
		WITH RECURSIVE ids(i) AS (VALUES(0) UNION ALL SELECT i+2 FROM ids WHERE i<2004)
		INSERT INTO tkey_character(id_character,cf_ordering_game,cf_physical_game) SELECT i,7,8 FROM ids;
		INSERT INTO tkey_character(id_character,cf_ordering_game,cf_physical_game,dd_current_freshness,dd_current_health) VALUES(1,8,7,0.1,0.7);
		INSERT INTO tkey_group(id_group,cf_ordering_game,cf_physical_game) VALUES(10,7,8),(11,8,7);
		INSERT INTO tkey_soldier_unit(id_soldier_unit,fi_group,dn_freshness,dn_unwounded) VALUES(33,10,NULL,NULL),(99,10,1,1),(22,11,0.2,0.9),(100,12,1,1);
		INSERT INTO tfix_ailment(id_ailment,dn_fatigue_reduction,dn_health_loss) VALUES(1,0.5,0.2);
		INSERT INTO trel_character_x_ailment VALUES(1,1,9,2,0);
		INSERT INTO trel_soldier_unit_x_ailment VALUES(22,1,10,0),(33,1,11,0);`, substituteMove)
	r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err != nil || !r.MoveRecorded || r.ArchivedFile == "" {
		t.Fatalf("move %+v: %v", r, err)
	}
	var ranges, orders, remark string
	var status int
	err = e.DB.QueryRow(`SELECT fi_simulation_status,
		(SELECT group_concat(printf('%d/%d/%d:%d-%d:%d%d',fi_game,fi_Mystic_Realms_simulation_status,fi_gobject_type,dl_lower_bound,dl_upper_bound,db_being_executed,db_finished) ORDER BY rowid) FROM tdta_organizational_threads),
		(SELECT group_concat(coalesce(fi_position,'null') ORDER BY id_order_to_be_executed) FROM tdta_order_to_be_executed),
		(SELECT ds_entry_text FROM tdta_simulation_log WHERE ds_procedure='msim_day_begin: Beginning_of_Simulation_Day_Resets' ORDER BY id_simulation_log_entry DESC LIMIT 1)
		FROM tkey_Mystic_Realms_game WHERE id_game=7`).Scan(&status, &ranges, &orders, &remark)
	if err != nil || status != 1 || ranges != "8/4/6:30-40:11,7/3/6:2-2002:11,7/3/6:2004-2004:11,7/3/25:33-99:11" || orders != "42,null" || remark != "Beginning-of-day Resets (cycle 1): Deleted 2 order(s) because they belonged to positions that do not exist anymore." {
		t.Fatalf("status %d ranges %q orders %q remark %q: %v", status, ranges, orders, remark, err)
	}
	var unchanged bool
	err = e.DB.QueryRow(`SELECT dd_current_freshness=0.1 AND dd_current_health=0.7 AND c.dl_ailment_duration=9
		AND dn_freshness=0.2 AND dn_unwounded=0.9 AND s.dl_ailment_duration=10
		FROM tkey_character JOIN trel_character_x_ailment c ON id_character=fi_character,
		tkey_soldier_unit JOIN trel_soldier_unit_x_ailment s ON id_soldier_unit=fi_soldier_unit
		WHERE id_character=1 AND id_soldier_unit=22`).Scan(&unchanged)
	if err != nil || !unchanged {
		t.Fatalf("ailment values unchanged %v: %v", unchanged, err)
	}
}

// Apply_Health_And_Fatigue_Loss_By_Ailments has no local handler. Error 94
// exits Beginning_of_Simulation_Day_Resets before orphan removal or thread setup.
func TestDayBeginNull(t *testing.T) {
	for name, setup := range map[string]string{
		"health loss outside game": `INSERT INTO tkey_character(id_character,cf_ordering_game,cf_physical_game,dd_current_freshness) VALUES(4,7,8,NULL); INSERT INTO trel_character_x_ailment VALUES(4,1,0,2,0);`,
		"soldier in physical game": `INSERT INTO tkey_group(id_group,cf_ordering_game,cf_physical_game) VALUES(5,8,7); INSERT INTO tkey_soldier_unit(id_soldier_unit,fi_group,dn_unwounded) VALUES(6,5,NULL); INSERT INTO trel_soldier_unit_x_ailment VALUES(6,1,0,0);`,
	} {
		t.Run(name, func(t *testing.T) {
			e, opts := billingGame(t, `INSERT INTO tfix_ailment(id_ailment,dn_health_loss) VALUES(1,0.3);
				INSERT INTO tdta_order_to_be_executed(fi_position) VALUES(99);
				INSERT INTO tkey_character(id_character,cf_ordering_game,cf_physical_game,dd_current_freshness) VALUES(2,7,7,1),(3,7,7,NULL);
				INSERT INTO trel_character_x_ailment VALUES(2,1,5,1,0),(3,1,6,1,1);
				CREATE TABLE edits(id INTEGER);
				CREATE TRIGGER edit AFTER UPDATE ON trel_character_x_ailment BEGIN INSERT INTO edits VALUES(NEW.fi_character); END;
				CREATE TRIGGER soldier AFTER UPDATE ON trel_soldier_unit_x_ailment BEGIN INSERT INTO edits VALUES(NEW.fi_soldier_unit); END;`+setup, "StartTurn(7,42,Max,13,other)\rFinishTurn()")
			r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
			if err != nil || r.Warning != "Invalid use of Null" || !r.MoveRecorded {
				t.Fatalf("%+v: %v", r, err)
			}
			var status, orders, code int
			err = e.DB.QueryRow(`SELECT fi_simulation_status,(SELECT count(*) FROM tdta_order_to_be_executed WHERE fi_position=99),
				(SELECT dl_error_code FROM tdta_simulation_log WHERE db_error<>0 AND ds_procedure='msim_day_begin: Beginning_of_Simulation_Day_Resets')
				FROM tkey_Mystic_Realms_game WHERE id_game=7`).Scan(&status, &orders, &code)
			if err != nil || status != 1 || orders != 1 || code != 94 {
				t.Fatalf("status %d orders %d code %d: %v", status, orders, code, err)
			}
			var edits string
			if err := e.DB.QueryRow(`SELECT group_concat(id) FROM edits`).Scan(&edits); err != nil || edits != "2" {
				t.Fatalf("duration edits %q: %v", edits, err)
			}
		})
	}
}

// Source-derived: Execute_Orders_Main, Get_Acting_Positions, Shuffle_Positions
// and Execute_Single_Set_Of_Orders. Seed 100 gives .219 and .739 for the
// split, then ranks 5974 and 7083. Check the draw after the first dispatch.
func TestFirstOrder(t *testing.T) {
	const setup = `UPDATE tkey_Mystic_Realms_game SET dl_random_seed_used=100;
		INSERT INTO tkey_Mystic_Realms_position(id_position) VALUES(43);
		INSERT INTO tfix_order(id_order_code,db_executor_parameter,db_parallel_execution,di_execution_priority)
		VALUES('LOW',0,1,0),('HIGH',1,0,10),('EXID',1,1,1),('OTHER',1,1,0);
		INSERT INTO tdta_order_to_be_executed(fi_game,fi_position,fi_order,dl_module_day,fi_order_execution_status,dl_retries_left,dl_repeats_left)
		VALUES(7,42,'LOW',6,0,0,0),(8,42,'LOW',1,4,0,0),(7,42,'LOW',1,2,0,1),
		(7,42,'LOW',1,7,1,0),(7,42,'OTHER',1,3,0,0),(7,42,'UNKNOWN',1,0,0,0),`
	for _, tc := range []struct {
		name, orders, want string
		next               int
	}{
		// The last position's single high-priority order puts BOTH in half one.
		{"last position supplies high count", `(7,43,'HIGH',1,4,0,0),(7,42,'LOW',5,2,1,0),(7,42,'EXID',2,3,0,0)`, "unresolved Execute_Single_Order for order #8", 8440389},
		// Seed 3 reverses the two positions on the first shuffle.
		{"second position first", `(7,42,'HIGH',4,0,0,0),(7,43,'HIGH',4,4,0,0); UPDATE tkey_Mystic_Realms_game SET dl_random_seed_used=3`, "unresolved Execute_Single_Order for order #8", 16362821},
		{"revoked dungeon exit", `(7,42,'exid',3,3,0,0)`, "unresolved Get_Executing_GOB for order #7", 3680817},
		{"parallel before second half", `(7,42,'LOW',5,0,0,0),(7,42,'exid',3,3,0,0),(7,42,'EXID',2,6,0,1)`, "unresolved Get_Executing_GOB for order #9", 10023475},
		{"second shuffle", `(7,42,'LOW',5,5,0,1)`, "unresolved Execute_Single_Order for order #7", 11883562},
		{"condition before execution", `(7,42,'HIGH',5,0,0,0); UPDATE tdta_order_to_be_executed SET ds_condition_line='check()'`, "unresolved Is_Orders_Conditional_OK for order #7", 10023475},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, opts := billingGame(t, setup+tc.orders+`; UPDATE tdta_order_to_be_executed SET fi_simulation_process=17;`, "StartTurn(7,42,Max,13,other)\rFinishTurn()")
			r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
			if err == nil || err.Error() != tc.want || r.Warning != "" {
				t.Fatalf("%+v: %v", r, err)
			}
			if next := int(e.Rnd() * (1 << 24)); next != tc.next {
				t.Fatalf("next draw %d, want %d", next, tc.next)
			}
			var remaining int
			if err := e.DB.QueryRow(`SELECT count(*) FROM tdta_order_to_be_executed WHERE fi_simulation_process<>0`).Scan(&remaining); err != nil || remaining != 0 {
				t.Fatalf("%d still assigned: %v", remaining, err)
			}
		})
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
