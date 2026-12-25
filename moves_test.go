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
	for _, reason := range []string{"missing EMYS", "tied dates", "changed after backup"} {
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
			case "tied dates":
				writeMove(t, dir, "b.txt", "other", 100)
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
