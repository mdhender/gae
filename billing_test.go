// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const substituteMove = "StartTurn(7,42,Max,13,other)\rBogus(foo)\rFinishTurn()"

func billingGame(t *testing.T, setup, move string) (*Engine, MasterOptions) {
	t.Helper()
	db := cycleStore(t, 5, 0)
	_, err := db.Exec(`UPDATE tfix_order SET ds_basic_routine='Get_Compiling_Player' WHERE id_order_code='BMYS';
 INSERT INTO tkey_Adressen(id_Adress_Nr,ds_Vorname,ds_Nachname) VALUES(1,'Ada','Lovelace'),(2,'Max','Muster');
 INSERT INTO tkey_Spielteilnehmer(id_Spielteilnehmer,fi_Adresse,ds_login_name,ds_Kodewort,db_immer_Urlaubsvertretung_zulassen,db_Testspieler,dc_Aktueller_Kontostand)
 VALUES(12,1,'ada','secret',1,0,50000),(13,2,'max','other',0,1,70000);
 INSERT INTO tkey_Mystic_Realms_position(id_position,fi_Spielteilnehmer,fi_Urlaubsvertretung,db_next_report_on_hold,db_early_move_already_confirmed,db_active)
 VALUES(42,12,13,1,1,0);
 INSERT INTO tfix_Kontobewegungstyp VALUES(2,-1);` + setup)
	if err != nil {
		t.Fatal(err)
	}
	opts := MasterOptions{GamesRoot: t.TempDir(), BackupRoot: t.TempDir(), Timer: func() float32 { return 1 }}
	dir := filepath.Join(opts.GamesRoot, "Game007", "Moves")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	writeMove(t, dir, "turn-12.one.TxT", move, 200)
	return &Engine{DB: db}, opts
}

// Source-derived: Compile_Moves 422-466, Is_Free_Move, Bill_Position,
// Change_Account and Myr_Mail.Pathname_Archive_Move_File. No Access run.
func TestRecordMove(t *testing.T) {
	for _, tc := range []struct {
		name, setup string
		payment     int
		size        float64
	}{
		{"minimum", "", -30000, 0.1},
		{"syntax cost rounds to even", `UPDATE tkey_Mystic_Realms_game SET dd_syntax_error_line_size=0.5,dc_move_line_cost=80001`, -40000, 0.5},
		{"first free", `UPDATE tkey_Mystic_Realms_game SET dl_free_beginning_moves=1`, 0, 0.1},
		{"test game", `UPDATE tkey_Mystic_Realms_game SET db_test_mode=-1`, 0, 0.1},
		{"test owner", `UPDATE tkey_Spielteilnehmer SET db_Testspieler=1`, 0, 0.1},
		{"free position", `UPDATE tkey_Mystic_Realms_position SET db_free_mode=1`, 0, 0.1},
		{"missing factor credits free player", `DELETE FROM tfix_Kontobewegungstyp; UPDATE tkey_Spielteilnehmer SET db_Testspieler=1`, 30000, 0.1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, opts := billingGame(t, tc.setup, substituteMove)
			got, err := e.MasterProcess(7, 1, opts, time.Unix(300, 0))
			game := filepath.Join(opts.GamesRoot, "Game007")
			if err != nil || !got.MoveRecorded || !got.CompilationComplete || got.ArchivedFile != filepath.Join(game, "Positions", "Pos0042", "Moves_Archive", "Mov001-a.TxT") {
				t.Fatalf("%+v: %v", got, err)
			}
			if data, err := os.ReadFile(got.ArchivedFile); err != nil || string(data) != substituteMove {
				t.Fatalf("archive %q: %v", data, err)
			}
			if _, err := os.Stat(filepath.Join(game, "Moves", got.ImportedFile)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("source: %v", err)
			}
			var owner, sub, count int
			err = e.DB.QueryRow(`SELECT dc_Aktueller_Kontostand,(SELECT dc_Aktueller_Kontostand FROM tkey_Spielteilnehmer WHERE id_Spielteilnehmer=13),
 (SELECT count(*) FROM tdta_Kontobewegungsarchiv) FROM tkey_Spielteilnehmer WHERE id_Spielteilnehmer=12`).Scan(&owner, &sub, &count)
			if err != nil || owner != 50000+tc.payment || sub != 70000 || count != int(got.AccountMovementID) || count > 1 || (count == 0) != (tc.payment == 0) {
				t.Fatalf("balances %d/%d movements %d: %v", owner, sub, count, err)
			}
			if count == 1 {
				var payment, balance int
				err = e.DB.QueryRow(`SELECT dc_Zahlung,dc_Neuer_Kontostand FROM tdta_Kontobewegungsarchiv WHERE fi_Bewegungstyp=2 AND fi_position=42 AND fi_Spielteilnehmer=12 AND dt_Datum=300 AND ds_Anmerkung IS NULL`).Scan(&payment, &balance)
				if err != nil || payment != tc.payment || balance != owner {
					t.Fatalf("movement %d/%d: %v", payment, balance, err)
				}
			}
			var size float64
			err = e.DB.QueryRow(`SELECT dd_last_move_size FROM tkey_Mystic_Realms_position WHERE db_next_report_on_hold=0 AND db_early_move_already_confirmed=0 AND db_active=1 AND dl_number_of_moves_sent_in=1 AND dl_last_move_game_date=5 AND dl_last_move_syntax_errors=1`).Scan(&size)
			if err != nil || size != tc.size {
				t.Fatalf("size %v: %v", size, err)
			}
			var remark string
			err = e.DB.QueryRow(`SELECT ds_entry_text FROM tdta_simulation_log WHERE ds_procedure=? ORDER BY id_simulation_log_entry DESC LIMIT 1`, compileMoves).Scan(&remark)
			if err != nil || !strings.HasSuffix(remark, "A new move has been compiled and recorded for position #42 through player #13 in game #7.") {
				t.Fatalf("remark %q: %v", remark, err)
			}
		})
	}
}

// Compile_Moves 416-479 and mod_file.New_Filename, source-derived.
func TestMoveArchive(t *testing.T) {
	for _, tc := range []struct{ name, move, dir, first, second, want string }{
		{"compiled", substituteMove, "Positions/Pos0042/Moves_Archive", "MOV001-A.TXT", "Mov001-0.txt", "Mov001-1.TxT"},
		{"bad password", "StartTurn(7,42,Max,13,wrong)", "Moves_Error_Archive", "turn-12.one.err", "turn-0.one.err", "turn-1.one.err"},
		{"postponed", "StartTurn(7,42,Max,13,other,100)", "", "", "", ""},
		{"unresolved", "StartTurn(7,42,Max,13,other,1+2)", "", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, opts := billingGame(t, "", tc.move)
			game := filepath.Join(opts.GamesRoot, "Game007")
			dir := filepath.Join(game, tc.dir)
			if tc.want != "" {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				writeMove(t, dir, tc.first, "first", 1)
				writeMove(t, dir, tc.second, "second", 2)
			}
			got, err := e.MasterProcess(7, 1, opts, time.Unix(300, 0))
			if err != nil || got.MoveRecorded != (tc.move == substituteMove) || (!got.MoveRecorded && got.AccountMovementID != 0) {
				t.Fatalf("%+v: %v", got, err)
			}
			path := filepath.Join(game, "Moves", got.ImportedFile)
			if tc.want != "" {
				path = filepath.Join(dir, tc.want)
				if got.ArchivedFile != path {
					t.Fatalf("%+v", got)
				}
				for file, want := range map[string]string{tc.first: "first", tc.second: "second"} {
					if b, err := os.ReadFile(filepath.Join(dir, file)); err != nil || string(b) != want {
						t.Fatalf("%s: %q %v", file, b, err)
					}
				}
			} else if got.ArchivedFile != "" {
				t.Fatalf("%+v", got)
			}
			if b, err := os.ReadFile(path); err != nil || string(b) != tc.move {
				t.Fatalf("%s: %q %v", path, b, err)
			}
		})
	}
}

// Source-derived: Change_Account_Err returns to Bill_Position, whereas
// Compile_Moves_Err exits before Name. Neither undoes earlier writes.
func TestMoveBillingFailures(t *testing.T) {
	for _, tc := range []struct {
		name, setup, procedure string
		code, sent, movements  int
		balance                int64
	}{
		{"null line rate", `UPDATE tkey_Mystic_Realms_game SET dc_move_line_cost=NULL`, "morg_order_compilation: Compile_Moves", 94, 0, 0, 50000},
		{"move count overflows after debit", `UPDATE tkey_Mystic_Realms_position SET dl_number_of_moves_sent_in=2147483647,dl_last_move_game_date=-100`, "morg_order_compilation: Compile_Moves", 6, 2147483647, 1, 20000},
		{"balance overflows but position updates", `UPDATE tkey_Spielteilnehmer SET dc_Aktueller_Kontostand=9223372036854775807 WHERE id_Spielteilnehmer=12; DELETE FROM tfix_Kontobewegungstyp`, "morg_player_accounting: Change_Account", 6, 1, 0, 9223372036854775807},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, opts := billingGame(t, tc.setup, substituteMove)
			got, err := e.MasterProcess(7, 1, opts, time.Unix(300, 0))
			if err != nil || !got.CompilationComplete || got.MoveRecorded != (tc.sent == 1) || (got.ArchivedFile != "") != got.MoveRecorded {
				t.Fatalf("%+v: %v", got, err)
			}
			var sent, movements, code int
			var balance int64
			err = e.DB.QueryRow(`SELECT dl_number_of_moves_sent_in,dc_Aktueller_Kontostand,(SELECT count(*) FROM tdta_Kontobewegungsarchiv),
			(SELECT dl_error_code FROM tdta_simulation_log WHERE db_error<>0 AND ds_procedure=?)
			FROM tkey_Mystic_Realms_position JOIN tkey_Spielteilnehmer ON fi_Spielteilnehmer=id_Spielteilnehmer`, tc.procedure).Scan(&sent, &balance, &movements, &code)
			if err != nil || sent != tc.sent || balance != tc.balance || movements != tc.movements || code != tc.code {
				t.Fatalf("sent %d balance %d movements %d code %d: %v", sent, balance, movements, code, err)
			}
			if !got.MoveRecorded {
				if b, err := os.ReadFile(filepath.Join(opts.GamesRoot, "Game007", "Moves", got.ImportedFile)); err != nil || string(b) != substituteMove {
					t.Fatalf("source %q: %v", b, err)
				}
			}
		})
	}
}
