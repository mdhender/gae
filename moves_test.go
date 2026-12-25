// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeMove(t *testing.T, dir, name, data string, stamp int64) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	date := time.Unix(stamp, 0)
	if err := os.Chtimes(path, date, date); err != nil {
		t.Fatal(err)
	}
}

// The mail stubs replace msim_main.GM_Task_Warning and Master_Process's
// mail calls, then Compile_Moves (187-191). Their diagnostics are GAE-only.
func TestMailStubs(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	db := cycleStore(t, 12, 1)
	if _, err := db.Exec(`INSERT INTO tdta_gamemaster_task(fi_game,db_task_completed) VALUES (7,0);
		INSERT INTO ttmp_move_file(ds_move_file_name) VALUES ('stale');
		INSERT INTO ttmp_move_line(dm_line) VALUES ('previous')`); err != nil {
		t.Fatal(err)
	}
	e := Engine{DB: db}
	opts := MasterOptions{ReceiveEmailAtStart: true, ConfirmGMTasks: func(MasterEntry) bool { return true }, BackupRoot: t.TempDir(), MoveDirectory: t.TempDir(), Timer: func() float32 { return 1 }}
	got, err := e.MasterProcess(7, 1, opts, time.Unix(0, 0))
	if err != nil || got.MoveFileCount != 0 || got.ImportedFile != "" {
		t.Fatalf("empty folder %+v, %v", got, err)
	}
	want := []string{"Send_Email game=7 day=13", "Receive_All_Mail game=7 day=13", "Set_Incoming_Mails_to_Processed game=7 day=12", "Get_All_EMails game=7 day=13"}
	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	if len(lines) != len(want) || strings.Contains(logs.String(), "gm@example.invalid") {
		t.Fatalf("mail diagnostics %q", logs.String())
	}
	for i, call := range want {
		if !strings.Contains(lines[i], "needs investigation") || !strings.Contains(lines[i], "routine="+call) {
			t.Errorf("diagnostic %d: %q", i, lines[i])
		}
	}
	var files, diagnostics int
	var text, last string
	err = db.QueryRow(`SELECT (SELECT count(*) FROM ttmp_move_file), (SELECT dm_line FROM ttmp_move_line),
		(SELECT count(*) FROM tdta_simulation_log WHERE ds_entry_text LIKE '%investigation%'),ds_entry_text
		FROM tdta_simulation_log ORDER BY id_simulation_log_entry DESC LIMIT 1`).Scan(&files, &text, &diagnostics, &last)
	if err != nil || files != 0 || text != "previous" || diagnostics != 0 || last != "Compiling Moves (cycle 1): No move files found." {
		t.Fatalf("files %d, text %q, diagnostic count %d, last %q, %v", files, text, diagnostics, last, err)
	}
}

// Source-derived: February 2008 morg_player_order_compilation.Compile_Moves
// (194-255), Transfer_Text_to_Input_Table, Remove_Unwanted_ASCII_Characters,
// Fill_Move_File_Table (506-610), and Myr_Mail.mdb morg_mail_const:18.
func TestLocalMoveImport(t *testing.T) {
	db := cycleStore(t, 5, 0)
	if _, err := db.Exec(`INSERT INTO ttmp_move_line(dm_line) VALUES ('old')`); err != nil {
		t.Fatal(err)
	}
	dir, root := t.TempDir(), t.TempDir()
	writeMove(t, dir, "a.txt", "older", 100)
	writeMove(t, dir, "skip.dat", "not a move", 400)
	writeMove(t, dir, "z.TxT", " ; header\r\n\tStartTurn(7) ; comment\r  M\xfcller\t\x00X\nY\r\n\x01 \rFinishTurn", 200)
	const empty = "; comments only\r\n\t"
	writeMove(t, dir, "empty.TXT", empty, 300)
	if err := os.Mkdir(filepath.Join(dir, "sub.txt"), 0700); err != nil {
		t.Fatal(err)
	}
	e := Engine{DB: db}
	got, err := e.MasterProcess(7, 1, MasterOptions{BackupRoot: root, MoveDirectory: dir, Timer: func() float32 { return 1 }}, time.Unix(0, 0))
	if err != nil || got.MoveFileCount != 3 || got.ImportedFile != "z.TxT" || got.ImportedLines != 3 {
		t.Fatalf("import %+v, %v", got, err)
	}
	var lines string
	err = db.QueryRow(`SELECT group_concat(dm_line,'|' ORDER BY id_line) FROM ttmp_move_line`).Scan(&lines)
	if err != nil || lines != "StartTurn(7)|Müller  X Y|FinishTurn" {
		t.Fatalf("lines %q, %v", lines, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "empty.TXT")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty move: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(root, "Game7", "Day4", "Moves", "empty.TXT")); err != nil || string(b) != empty {
		t.Fatalf("backup %q, %v", b, err)
	}
	for _, name := range []string{"a.txt", "z.TxT", "skip.dat"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
}

// Compile_Moves resolves both order definitions and opens its ordered join
// before clearing ttmp_move_line. Stop at unresolved inputs without guessing.
func TestMoveImportBoundary(t *testing.T) {
	for _, reason := range []string{"missing EMYS", "changed after backup"} {
		t.Run(reason, func(t *testing.T) {
			db := cycleStore(t, 5, 0)
			dir := t.TempDir()
			writeMove(t, dir, "a.txt", "original", 100)
			if _, err := db.Exec(`INSERT INTO ttmp_move_line(dm_line) VALUES ('previous')`); err != nil {
				t.Fatal(err)
			}
			opts := MasterOptions{BackupRoot: t.TempDir(), MoveDirectory: dir, Timer: func() float32 { return 1 }}
			switch reason {
			case "missing EMYS":
				if _, err := db.Exec(`DELETE FROM tfix_order WHERE id_order_code='EMYS'`); err != nil {
					t.Fatal(err)
				}
			case "changed after backup":
				opts.Timer = func() float32 { writeMove(t, dir, "a.txt", "; updated", 200); return 1 }
			}
			e := Engine{DB: db}
			got, err := e.MasterProcess(7, 1, opts, time.Unix(0, 0))
			if err == nil || got.ImportedFile != "" || got.Seed == nil {
				t.Fatalf("result %+v, %v", got, err)
			}
			if reason == "changed after backup" {
				if b, err := os.ReadFile(filepath.Join(dir, "a.txt")); err != nil || string(b) != "; updated" {
					t.Fatalf("changed move %q, %v", b, err)
				}
			} else {
				var text string
				if err := db.QueryRow(`SELECT dm_line FROM ttmp_move_line`).Scan(&text); err != nil || text != "previous" {
					t.Fatalf("previous line %q, %v", text, err)
				}
			}
		})
	}
}

// Source-derived: Compile_Moves 207-497 walks files newest first, clearing
// ttmp_move_line per file. An older move for a position that just compiled
// is obsolete (Get_Compiling_Player 783-787) and is deleted, not billed.
func TestMoveFileSequence(t *testing.T) {
	e, opts := billingGame(t, "", substituteMove)
	game := filepath.Join(opts.GamesRoot, "Game007")
	moves := filepath.Join(game, "Moves")
	writeMove(t, moves, "newer.txt", "StartTurn(7,42,Ada,12,secret)\rFinishTurn()", 300)
	writeMove(t, moves, "empty.txt", "; nothing", 250)
	writeMove(t, moves, "stranger.txt", "StartTurn(7,42,Max,13,wrong)", 100)
	got, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err != nil || got.MoveFileCount != 4 || len(got.Moves) != 3 || got.MoveResult != got.Moves[2] {
		t.Fatalf("%+v: %v", got, err)
	}
	first, older, stranger := got.Moves[0], got.Moves[1], got.Moves[2]
	if first.ImportedFile != "newer.txt" || !first.MoveRecorded || first.PlayerAccount != 12 || filepath.Dir(first.ArchivedFile) != filepath.Join(game, "Positions", "Pos0042", "Moves_Archive") {
		t.Fatalf("newer %+v", first)
	}
	if older.ImportedFile != "turn-12.one.TxT" || !older.ObsoleteDeleted || !older.NewerMoveFileExists || older.PlayerAccount != 13 || older.MoveRecorded || older.ArchivedFile != "" || older.CompilationReportID != 0 {
		t.Fatalf("older %+v", older)
	}
	if stranger.ImportedFile != "stranger.txt" || stranger.PlayerVerified || stranger.ArchivedFile != filepath.Join(game, "Moves_Error_Archive", "stranger.err") || got.Warning != "Password not correct for account number#13." {
		t.Fatalf("stranger %+v %q", stranger, got.Warning)
	}
	if entries, err := os.ReadDir(moves); err != nil || len(entries) != 0 {
		t.Fatalf("left in Moves: %v %v", entries, err)
	}
	var stamp, sent, movements int
	var lines string
	err = e.DB.QueryRow(`SELECT dt_last_move_sendin_date,dl_number_of_moves_sent_in,(SELECT count(*) FROM tdta_Kontobewegungsarchiv),
		(SELECT group_concat(dm_line,'|') FROM ttmp_move_line) FROM tkey_Mystic_Realms_position WHERE id_position=42`).Scan(&stamp, &sent, &movements, &lines)
	if err != nil || stamp != 300 || sent != 1 || movements != 1 || lines != "StartTurn(7,42,Max,13,wrong)" {
		t.Fatalf("stamp %d sent %d movements %d lines %q: %v", stamp, sent, movements, lines, err)
	}
	rows, err := e.DB.Query(`SELECT ds_entry_text FROM tdta_simulation_log ORDER BY id_simulation_log_entry`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var steps []string
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			t.Fatal(err)
		}
		for _, step := range []string{"Imported player command file: ", "A new move has been compiled", "Player input file is empty. File deleted: ", "Deleted obsolete move file: ", "Could not compile "} {
			if _, rest, ok := strings.Cut(text, step); ok {
				if !strings.HasSuffix(step, " ") {
					rest = ""
				}
				steps = append(steps, step+filepath.Base(strings.Fields(rest + " .")[0]))
			}
		}
	}
	want := []string{"Imported player command file: newer.txt", "A new move has been compiled.", "Player input file is empty. File deleted: empty.txt",
		"Imported player command file: turn-12.one.TxT", "Deleted obsolete move file: turn-12.one.TxT",
		"Imported player command file: stranger.txt", "Could not compile stranger.txt."}
	if strings.Join(steps, "\n") != strings.Join(want, "\n") {
		t.Fatalf("log steps\n%s", strings.Join(steps, "\n"))
	}
}

// Source-derived: mstd_error.Simulation_Warning stops before returning to
// Get_Compiling_Player, Fill_Template_Text, Compile_Line or Compile_Line_2nd_Pass.
func TestStopAtCompilationWarning(t *testing.T) {
	const account = `INSERT INTO tfix_order(id_order_code,ds_order_name,ds_order_name_german,ds_basic_routine,id_order_code_german,dd_line_cost,
		db_date_parameter,db_retry_parameter,db_repeat_parameter,db_executor_parameter) VALUES('SETA','Account','Konto','myr_SET_Account_parameter','SK',1,0,0,0,0);`
	for _, tc := range []struct {
		name, setup, body, warning string
		pending                    int
	}{
		{"login", `UPDATE tkey_Spielteilnehmer SET ds_login_name=NULL`, "", "Player account #13 has no login name.", 0},
		{"template", `DELETE FROM tkey_text WHERE id_text=511`, "", "Could not find text id #511 as a template text or there exist no template texts. Could not could not create filled in text", 0},
		{"syntax", "", "Bogus(foo)", `Line 001 by position #42 contains a syntax error: Bogus("foo")`, 0},
		{"missing tag", account + conditionalSetup, "Provided ORSU(absent) Do Account(42)", "Line 001 by position #42 contains a syntax error (discovered in 2nd compilation pass).", 1},
		{"unnecessary pass", account + `INSERT INTO tdta_order_to_be_executed(fi_position,db_compile_on_2nd_pass,dl_compilation_report_line_number,ds_order_line,ds_condition_line) VALUES(42,1,91,'myr_SET_Account_parameter(0)','')`, "", "Unnecessary 2nd compilation pass made", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, opts := billingGame(t, tc.setup, "StartTurn(7,42,Max,13,other)\r"+tc.body+"\rFinishTurn()")
			opts.StopOnErrors = true
			got, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
			if err != nil || got.Warning != tc.warning || got.CompilationComplete || got.MoveRecorded || got.ArchivedFile != "" || got.PlayerVerified != (tc.name != "login") {
				t.Fatalf("%+v: %v", got, err)
			}
			var last, report string
			var pending, warnings, charges int
			err = e.DB.QueryRow(`SELECT ds_entry_text,(SELECT count(*) FROM tdta_simulation_log WHERE db_error<>0),
				(SELECT count(*) FROM tdta_order_to_be_executed WHERE db_compile_on_2nd_pass<>0),
				(SELECT count(*) FROM tdta_Kontobewegungsarchiv),coalesce((SELECT dm_text FROM tdta_report),'')
				FROM tdta_simulation_log ORDER BY id_simulation_log_entry DESC LIMIT 1`).Scan(&last, &warnings, &pending, &charges, &report)
			if err != nil || last != tc.warning || warnings != 1 || pending != tc.pending || charges != 0 || strings.Contains(report, "2nd compilation pass done") || strings.Contains(report, "Bogus") {
				t.Fatalf("last %q warnings %d pending %d charges %d report %q: %v", last, warnings, pending, charges, report, err)
			}
		})
	}
}

// Source-derived: Compile_Moves 371-413. An obsolete move still runs the 2nd
// pass for its position, gets no BMYS or EMYS report lines, and warns
// instead of mailing when the owner's account is missing. Simulation_Warning
// stops there under StopOnErrors, before the file is deleted.
func TestObsoleteMove(t *testing.T) {
	const missingOwner = `DELETE FROM tkey_Adressen WHERE id_Adress_Nr=1;`
	const warning = "Could not find account #12, could not inform player of deletion of old files."
	for _, tc := range []struct {
		name, setup string
		stop        bool
		warning     string
	}{
		{"pending 2nd pass", `INSERT INTO tfix_order(id_order_code,ds_order_name,ds_order_name_german,ds_basic_routine,id_order_code_german,dd_line_cost,
		db_date_parameter,db_retry_parameter,db_repeat_parameter,db_executor_parameter) VALUES('SETA','Account','Konto','myr_SET_Account_parameter','SK',1,0,0,0,0);
 INSERT INTO tkey_Mystic_Realms_position(id_position) VALUES(43);
 INSERT INTO tdta_order_to_be_executed(fi_game,fi_position,db_compile_on_2nd_pass,dl_compilation_report_line_number,ds_order_line,ds_condition_line)
 VALUES(7,42,1,91,'myr_SET_Account_parameter(42)',''),(7,43,1,92,'unsupported()','');`, false, ""},
		{"owner account missing", missingOwner, false, warning},
		{"stop on errors", missingOwner, true, warning},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, opts := billingGame(t, `UPDATE tkey_Mystic_Realms_position SET dt_last_move_sendin_date=250;`+tc.setup, substituteMove)
			opts.StopOnErrors = tc.stop
			moves := filepath.Join(opts.GamesRoot, "Game007", "Moves")
			writeMove(t, moves, "oldest.txt", "StartTurn(7,42,Max,13,wrong)", 100)
			got, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
			// Without Stop, the oldest file's rejection is the last warning.
			last := "Password not correct for account number#13."
			if tc.stop {
				last = warning
			}
			if err != nil || got.Warning != last || len(got.Moves) != 2-btoi(tc.stop) || got.Moves[0].ObsoleteDeleted == tc.stop || got.Moves[0].PositionPlayed != 42 {
				t.Fatalf("%+v: %v", got, err)
			}
			_, err = os.Stat(filepath.Join(moves, "turn-12.one.TxT"))
			if tc.stop != (err == nil) {
				t.Fatalf("obsolete file kept %v: %v", tc.stop, err)
			}
			if _, err := os.Stat(filepath.Join(moves, "oldest.txt")); tc.stop != (err == nil) {
				t.Fatalf("later file kept %v: %v", tc.stop, err)
			}
			var stamp, sent, movements, flags int
			var report string
			err = e.DB.QueryRow(`SELECT dt_last_move_sendin_date,dl_number_of_moves_sent_in,(SELECT count(*) FROM tdta_Kontobewegungsarchiv),
				(SELECT coalesce(sum(db_compile_on_2nd_pass<>0),0) FROM tdta_order_to_be_executed),
				coalesce((SELECT dm_text FROM tdta_report WHERE fi_player_position=42 AND fi_report_type=2),'')
				FROM tkey_Mystic_Realms_position WHERE id_position=42`).Scan(&stamp, &sent, &movements, &flags, &report)
			if err != nil || stamp != 250 || sent != 0 || movements != 0 {
				t.Fatalf("stamp %d sent %d movements %d: %v", stamp, sent, movements, err)
			}
			if tc.name == "pending 2nd pass" {
				if flags != 1 || !strings.Contains(report, "Starting 2nd compilation pass:\r\n091: (see line in 1st pass)") || strings.Contains(report, "StartTurn") || strings.Contains(report, "FinishTurn") {
					t.Fatalf("flags %d report %q", flags, report)
				}
			} else if report != "" {
				t.Fatalf("report %q", report)
			}
			var logged int
			err = e.DB.QueryRow(`SELECT count(*) FROM tdta_simulation_log WHERE db_error<>0 AND ds_procedure=? AND ds_entry_text=?`, compileMoves, warning).Scan(&logged)
			if err != nil || logged != btoi(tc.warning != "") {
				t.Fatalf("warnings %d: %v", logged, err)
			}
		})
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Fill_Move_File_Table inserts files in Dir order, and Compile_Moves sorts
// only by date and fi_incoming. The tie order is a GAE guess, not observed.
func TestTiedMoveDates(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	e, opts := billingGame(t, "", substituteMove)
	moves := filepath.Join(opts.GamesRoot, "Game007", "Moves")
	writeMove(t, moves, "b.txt", "StartTurn(7,42,Max,13,b)", 300)
	writeMove(t, moves, "a.txt", "StartTurn(7,42,Max,13,a)", 300)
	got, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err != nil || len(got.Moves) != 3 {
		t.Fatalf("%+v: %v", got, err)
	}
	for i, name := range []string{"a.txt", "b.txt", "turn-12.one.TxT"} {
		if got.Moves[i].ImportedFile != name {
			t.Fatalf("move %d: %+v", i, got.Moves[i])
		}
	}
	if !got.Moves[2].MoveRecorded || !strings.Contains(logs.String(), "Unresolved Access move order") || !strings.Contains(logs.String(), "first=a.txt then=b.txt") {
		t.Fatalf("%+v %q", got.Moves[2], logs.String())
	}
	var warnings int
	if err := e.DB.QueryRow(`SELECT count(*) FROM tdta_simulation_log WHERE ds_entry_text LIKE '%Access%'`).Scan(&warnings); err != nil || warnings != 0 {
		t.Fatalf("simulation log %d: %v", warnings, err)
	}
}
