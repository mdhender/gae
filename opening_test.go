// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"testing"
	"time"
)

// Source-derived, not captured: Compile_Moves 279-325, Watchdog_Check
// 875-906, Get_Compiling_Player 657-796 and morg_player_accounting's
// Account_Can_Play_Position and Holiday_Substitute_Player (2008-02-06).
func TestMoveOpening(t *testing.T) {
	const owner = `StartTurn(7,42,Ada,12,secret)`
	const substitute = `Anfang(7,42,Max,13,other)`
	const expired = `UPDATE tkey_Spielteilnehmer SET dt_Urlaubsende='2008-02-05' WHERE id_Spielteilnehmer=12;`
	for _, tc := range []struct {
		name, setup, input string
		player             int32
		stamp              int64
		proc, warning      string
	}{
		{"empty Mid stops scan", "", "StartTurn(7\r" + owner, 0, 100, "", ""},
		{"English first", "", "preamble\rAnfang(bad) sTaRtTuRn(7,42,\"Lovelace, Ada\",12,\" SECRET \") blocked", 12, 200, "", ""},
		{"holiday last day", "", substitute, 13, 200, "", ""},
		{"permanent substitute", expired + `UPDATE tkey_Spielteilnehmer SET db_immer_Urlaubsvertretung_zulassen=-1 WHERE id_Spielteilnehmer=12`, substitute, 13, 200, "", ""},
		{"expired", expired, substitute, 0, 100, canPlay, "Player account #13 is not allowed to play position #42 anymore!"},
		{"watchdog before account", "", `StartTurn(7,42,Blocked,99,secret)` + "\r" + owner, 0, 100, compileMoves, "Player failed watchdog check at begin_Mys(...)"},
		{"nonblocking rewrite", `INSERT INTO tfix_watchdog_word VALUES ('SeC',0)`, `StartTurn(7,42,Ada,12,"secret")`, 0, 100, getPlayer, "Password not correct for account number#12."},
		{"account join before game", `DELETE FROM tkey_Adressen WHERE id_Adress_Nr=2`, `StartTurn(0,42,Max,13,other)`, 0, 100, getPlayer, "Account number#13 does not exist."},
		{"game before position", "", `StartTurn(0,33,Ada,12,secret)`, 0, 100, getPlayer, "Impossible game number#0. Please recheck."},
		{"position before current game", "", `StartTurn(8,33,Ada,12,secret)`, 0, 100, getPlayer, "Position #33 does not exist in game number#8. Please recheck."},
		{"wrong game", "", `StartTurn(8,42,Ada,12,secret)`, 0, 100, getPlayer, "Position #42 from game #8 is trying to compile move in game #7."},
		{"name before password", "", `StartTurn(7,42,Mary,12,bad)`, 0, 100, getPlayer, "Could not match Mary with Ada Lovelace or countess from account number #12."},
		{"empty password", "", `StartTurn(7,42,countess,12,"")`, 0, 100, getPlayer, "Empty passwords are not acceptable.Please note: account number#12 needs a correct password."},
		{"percent in password", `UPDATE tkey_Spielteilnehmer SET ds_Kodewort='a/100'`, `StartTurn(7,42,Ada,12,"a%")`, 12, 200, "", ""},
		{"first move", `UPDATE tkey_Mystic_Realms_position SET dt_last_move_sendin_date=NULL`, owner, 12, 200, "", ""},
		{"older move", `UPDATE tkey_Mystic_Realms_position SET dt_last_move_sendin_date=201`, owner, 12, 201, "", ""},
		{"same timestamp", `UPDATE tkey_Mystic_Realms_position SET dt_last_move_sendin_date=200; CREATE TRIGGER no_write BEFORE UPDATE ON tkey_Mystic_Realms_position BEGIN SELECT RAISE(ABORT,'unexpected update'); END;`, owner, 12, 200, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := cycleStore(t, 5, 0)
			_, err := db.Exec(`UPDATE tfix_order SET ds_basic_routine='Get_Compiling_Player' WHERE id_order_code='BMYS';
 INSERT INTO tfix_watchdog_word VALUES ('blocked',1);
 INSERT INTO tkey_Mystic_Realms_game(id_game) VALUES(8);
 INSERT INTO tkey_Adressen(id_Adress_Nr,ds_Vorname,ds_Nachname) VALUES (1,'Ada','Lovelace'),(2,'Max','Muster');
 INSERT INTO tkey_Spielteilnehmer(id_Spielteilnehmer,fi_Adresse,ds_login_name,ds_Kodewort,dt_Urlaubsbeginn,dt_Urlaubsende)
 VALUES (12,1,'countess','secret','2008-02-01','2008-02-06'),(13,2,'max','other',NULL,NULL);
 INSERT INTO tkey_Mystic_Realms_position(id_position,fi_Spielteilnehmer,fi_Urlaubsvertretung,dt_last_move_sendin_date)
 VALUES(42,12,13,100);` + tc.setup)
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			writeMove(t, dir, "move.txt", tc.input, 200)
			e := Engine{DB: db}
			got, err := e.MasterProcess(7, 1, MasterOptions{BackupRoot: t.TempDir(), MoveDirectory: dir, Timer: func() float32 { return 1 }}, time.Date(2008, 2, 6, 23, 59, 0, 0, time.FixedZone("west", -6*3600)))
			if err != nil || got.OpeningUnresolved || got.PlayerVerified != (tc.player != 0) || got.PlayerAccount != tc.player || got.NewerMoveFileExists != (tc.stamp > 200) || got.Warning != tc.warning || got.PlayerVerified && got.PositionPlayed != 42 {
				t.Fatalf("opening %+v, %v", got, err)
			}
			var stamp int64
			if err := db.QueryRow(`SELECT dt_last_move_sendin_date FROM tkey_Mystic_Realms_position WHERE id_position=42`).Scan(&stamp); err != nil || stamp != tc.stamp {
				t.Fatalf("stamp %d, %v", stamp, err)
			}
			var entry string
			if err := db.QueryRow(`SELECT coalesce(group_concat(ds_procedure||ds_entry_text),'') FROM tdta_simulation_log WHERE db_error<>0`).Scan(&entry); err != nil || entry != tc.proc+tc.warning {
				t.Fatalf("warnings %q, %v", entry, err)
			}
		})
	}
}
