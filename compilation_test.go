// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"testing"
	"time"
)

// Source-derived, not observed: Get_Compiling_Player 761-857,
// mstd_date.Datestring_to_Number and Get_Year, morg_player_accounting's
// Check_Account_during_Compilation and Send_Account_Level_Warning_to_Player.
func TestCompilationDecision(t *testing.T) {
	const repeat = `UPDATE tkey_Mystic_Realms_position SET dl_number_of_moves_sent_in=1,dl_last_move_game_date=3;`
	const low = `UPDATE tkey_Spielteilnehmer SET dc_Aktueller_Kontostand=-300001 WHERE id_Spielteilnehmer=12;`
	const warned = `UPDATE tkey_Mystic_Realms_position SET db_low_account_warning_sent=1;`
	const zeroCycle = `UPDATE tkey_Mystic_Realms_game SET dl_simulation_cycle=0;`
	const ready = " and is ready for compilation."
	const early = " but will be compiled later."
	const warning = "Balance for player account #12 is at -30.00 € and is therefore below minimum account level of -30.00 €! Move compilation was postponed."
	for _, tc := range []struct {
		name, setup, arg   string
		date               int32
		confirmed, lowFlag int
		text               string
	}{
		{"first at start plus offset", "", ",2", 0, 0, 0, ready},
		{"first after start", "", ",3", 6, 1, 0, early},
		{"cycle only saves today", repeat, "", 5, 1, 0, early},
		{"cycle exact boundary", repeat + `UPDATE tkey_Mystic_Realms_game SET dl_move_cycle=2`, "", 0, 0, 0, ready},
		{"nonpositive offset", repeat, ",-3", 5, 1, 0, early},
		{"CLng after minimum", repeat, ",2.5", 20, 1, 0, early},
		{"scenario century and month lengths", "", `,"3:2/09"`, 81, 1, 0, early},
		{"slash syntax returns zero", repeat, `,"3/2/09"`, 0, 1, 0, early},
		{"early skips credit", repeat + low, "", 5, 1, 0, early},
		{"already confirmed skips division", repeat + zeroCycle + `UPDATE tkey_Mystic_Realms_position SET db_early_move_already_confirmed=1`, "", 5, 1, 0, early},
		{"owner below limit by one unit", low, "", 6, 0, 1, warning},
		{"warning logged even if previously sent", low + warned + `CREATE TRIGGER no_repeat BEFORE UPDATE OF db_low_account_warning_sent ON tkey_Mystic_Realms_position BEGIN SELECT RAISE(ABORT,'duplicate warning'); END;`, "", 6, 0, 1, warning},
		{"exact limit clears warning", warned + `UPDATE tkey_Spielteilnehmer SET dc_Aktueller_Kontostand=-300000 WHERE id_Spielteilnehmer=12`, "", 0, 0, 0, ready},
		{"confirmation fails after remark", repeat + zeroCycle, "", 5, 0, 0, "Division by zero"},
		{"cycle overflow after send-in", repeat + `UPDATE tkey_Mystic_Realms_position SET dl_last_move_game_date=2147483640`, "", 0, 0, 0, "Overflow"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := cycleStore(t, 5, 0)
			_, err := db.Exec(`UPDATE tfix_order SET ds_basic_routine='Get_Compiling_Player' WHERE id_order_code='BMYS';
 UPDATE tkey_Mystic_Realms_game SET dl_scenario_date_start=3;
 UPDATE tkey_Mystic_Realms_scenario SET dl_scenario_starting_day=3,dl_scenario_starting_year=2008;
 INSERT INTO tfix_month(id_month,di_number_of_days) VALUES(2,20);
 INSERT INTO tkey_Adressen(id_Adress_Nr,ds_Vorname,ds_Nachname) VALUES(1,'Ada','Lovelace'),(2,'Max','Muster');
 INSERT INTO tkey_Spielteilnehmer(id_Spielteilnehmer,fi_Adresse,ds_login_name,ds_Kodewort,db_immer_Urlaubsvertretung_zulassen)
 VALUES(12,1,'ada','secret',1),(13,2,'max','other',0);
 INSERT INTO tkey_Mystic_Realms_position(id_position,fi_Spielteilnehmer,fi_Urlaubsvertretung) VALUES(42,12,13);` + tc.setup)
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			writeMove(t, dir, "move.txt", "StartTurn(7,42,Max,13,other"+tc.arg+")", 200)
			e := Engine{DB: db}
			got, err := e.MasterProcess(7, 1, MasterOptions{BackupRoot: t.TempDir(), MoveDirectory: dir, Timer: func() float32 { return 1 }}, time.Unix(0, 0))
			if err != nil {
				t.Fatal(err)
			}
			later := tc.text != ready && tc.text != "Overflow"
			if !got.PlayerVerified || got.PlayerAccount != 13 || got.ReadyForCompilation != (tc.text == ready) || got.CompileLater != later || got.CompilationPostponementDate != tc.date {
				t.Fatalf("result %+v", got)
			}
			var stamp, confirmed, flag int
			err = db.QueryRow(`SELECT dt_last_move_sendin_date,db_early_move_already_confirmed,db_low_account_warning_sent FROM tkey_Mystic_Realms_position`).Scan(&stamp, &confirmed, &flag)
			if err != nil || stamp != 200 || confirmed != tc.confirmed || flag != tc.lowFlag {
				t.Fatalf("stamp %d confirmed %d warning %d: %v", stamp, confirmed, flag, err)
			}
			var proc, text string
			var failure bool
			var code, wantCode int
			err = db.QueryRow(`SELECT ds_procedure,ds_entry_text,db_error,dl_error_code FROM tdta_simulation_log ORDER BY id_simulation_log_entry DESC LIMIT 1`).Scan(&proc, &text, &failure, &code)
			wantProc, wantText := getPlayer, "Compiling Moves (cycle 1): Move for player position #42 being played by player account #13 has been verified"+tc.text
			switch tc.text {
			case early:
				wantProc = compileMoves
			case warning:
				wantProc, wantText = "morg_player_accounting: Check_Account_during_Compilation", warning
			case "Division by zero", "Overflow":
				wantProc, wantText, wantCode = "morg_order_compilation: Get_Compiling_Player", tc.text, 6
				if tc.text == "Division by zero" {
					wantCode = 11
				}
			}
			if err != nil || proc != wantProc || text != wantText || code != wantCode || failure != (tc.text == warning || wantCode != 0) {
				t.Fatalf("last log %q %q %t code %d: %v", proc, text, failure, code, err)
			}
		})
	}
}
