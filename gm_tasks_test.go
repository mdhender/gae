package gae

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// Source-derived from February 2008 msim_main.Master_Process (100-115),
// mstd_math.Maximum and msim_main.GM_Task_Warning (447-477). The scenario
// reload uses a matching fixture; stop at the prompt before answering it.
func TestMasterProcessGMTasks(t *testing.T) {
	const email = "gm@example.invalid"
	for _, tc := range []struct {
		name                           string
		date, updated, wantDate        int32
		email                          any
		otherDone, localDone, suppress bool
		want                           MasterEntry
	}{
		{"completed only", 12, 0, 12, email, true, true, false, MasterEntry{Started: true}},
		{"another game's task", 0, -1, 2, nil, false, true, false, MasterEntry{
			Started: true, Prompt: "There is 1 uncompleted gamemaster task.\r\nContinue anyway?"}},
		{"email before prompt", 12, 1, 13, email, false, false, false, MasterEntry{
			Started: true, Prompt: "There are 2 uncompleted gamemaster tasks.\r\nContinue anyway?",
			EmailTo: email, EmailSubject: "Mysticora simulation halted",
			EmailBody: "There are 2 uncompleted gamemaster tasks\r\nSimulation was halted."}},
		{"suppressed", 0, 0, 1, email, true, false, true, MasterEntry{
			Started: true, Remark: "There is 1 uncompleted gamemaster task which are being skipped."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := testWorld(t, ":memory:")
			_, err := db.Exec(`INSERT INTO tkey_Mystic_Realms_game
				(id_game, dl_current_module_date, db_current_module_date_updated, ds_gamemaster_email)
				VALUES (7, ?, ?, ?), (8, 4, 0, 'other@example.invalid')`, tc.date, tc.updated, tc.email)
			if err != nil {
				t.Fatal(err)
			}
			// Make the tasks visible only when the running status is written.
			_, err = db.Exec(`CREATE TABLE pending (game INTEGER, done INTEGER);
				CREATE TRIGGER on_start AFTER UPDATE OF fi_simulation_status ON tkey_Mystic_Realms_game
				WHEN NEW.fi_simulation_status = 1 BEGIN
				INSERT INTO tdta_gamemaster_task (fi_game, db_task_completed) SELECT game, done FROM pending;
				END;
				INSERT INTO pending VALUES (8, ?), (7, ?)`, tc.otherDone, tc.localDone)
			if err != nil {
				t.Fatal(err)
			}
			e := Engine{DB: db}
			got, err := e.BeginMasterProcess(7, 1, MasterOptions{SuppressGMTaskWarning: tc.suppress}, time.Unix(0, 0))
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want || e.ModuleDate != tc.wantDate {
				t.Errorf("entry %+v, date %d; want %+v, date %d", got, e.ModuleDate, tc.want, tc.wantDate)
			}
			var status, date, updated int32
			err = db.QueryRow(`SELECT fi_simulation_status, dl_current_module_date, db_current_module_date_updated
				FROM tkey_Mystic_Realms_game WHERE id_game = 7`).Scan(&status, &date, &updated)
			if err != nil || status != 1 || date != tc.date || updated != tc.updated {
				t.Errorf("stored status/date/updated = %d/%d/%d, error %v", status, date, updated, err)
			}
		})
	}
}

// Master_Process writes status before assigning gl_Module_Date (101-105).
// This tests the source-derived prefix only. Trace Resume Next in Access
// with a prior date of 17 to check whether GM_Task_Warning sees that date.
func TestModuleDateAssignmentFailure(t *testing.T) {
	for name, date := range map[string]any{"null": nil, "overflow": 2147483647} {
		t.Run(name, func(t *testing.T) {
			db := testWorld(t, ":memory:")
			_, err := db.Exec(`INSERT INTO tkey_Mystic_Realms_game
				(id_game, dl_current_module_date, db_current_module_date_updated) VALUES (7, ?, 1)`, date)
			if err != nil {
				t.Fatal(err)
			}
			e := Engine{DB: db, ModuleDate: 17}
			entry, err := e.BeginMasterProcess(7, 1, MasterOptions{}, time.Unix(0, 0))
			if err == nil || !entry.Started || e.ModuleDate != 17 {
				t.Fatalf("entry %+v, date %d, error %v", entry, e.ModuleDate, err)
			}
			var status int
			err = db.QueryRow(`SELECT fi_simulation_status FROM tkey_Mystic_Realms_game WHERE id_game = 7`).Scan(&status)
			if err != nil || status != 1 {
				t.Fatalf("status = %d, error %v", status, err)
			}
		})
	}
}

func TestUpgradeGameStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "game.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec(`CREATE TABLE tkey_Mystic_Realms_game (id_game INTEGER PRIMARY KEY, fi_simulation_status INTEGER DEFAULT 0) STRICT;
		INSERT INTO tkey_Mystic_Realms_game VALUES (7,4)`)
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	db := testStore(t, path)
	var status, date int
	err = db.QueryRow(`SELECT fi_simulation_status, dl_current_module_date FROM tkey_Mystic_Realms_game WHERE id_game = 7`).Scan(&status, &date)
	if err != nil || status != 4 || date != 0 {
		t.Fatalf("upgraded status/date = %d/%d, error %v", status, date, err)
	}
}
