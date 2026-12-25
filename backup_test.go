// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"archive/zip"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// mod_database_backup.Compress_Old_Game_Backup_Directories (909-958):
// numeric retention, recursive ZIP, and no removal after a failed archive.
func TestBackupRetention(t *testing.T) {
	root, moves := t.TempDir(), t.TempDir()
	game := filepath.Join(root, "Game7")
	if err := os.MkdirAll(filepath.Join(game, "Day0"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moves, "order"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	db := testWorld(t, filepath.Join(t.TempDir(), "active.db"))
	if _, err := db.Exec(`INSERT INTO tkey_Mystic_Realms_game(id_game,dl_random_seed_used) VALUES(7,42)`); err != nil {
		t.Fatal(err)
	}
	e := Engine{DB: db}
	for day := 1; day <= 12; day++ {
		if _, err := db.Exec(`UPDATE tkey_Mystic_Realms_game SET fi_simulation_status=0, dl_current_module_date=?, db_current_module_date_updated=1`, day); err != nil {
			t.Fatal(err)
		}
		if day == 12 {
			if err := os.WriteFile(filepath.Join(game, "Day2.zip"), []byte("prior archive"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		got, err := e.MasterProcess(7, 1, MasterOptions{BackupRoot: root, MoveDirectory: moves}, time.Unix(0, 0))
		if err != nil || got.Seed == nil || (got.Warning != "") != (day == 12) {
			t.Fatalf("day %d: %+v, %v", day, got, err)
		}
	}
	if _, err := os.Stat(filepath.Join(game, "Day1")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("archived directory: %v", err)
	}
	for day := 0; day <= 12; day++ {
		if day == 1 {
			continue
		}
		if _, err := os.Stat(filepath.Join(game, fmt.Sprintf("Day%d", day))); err != nil {
			t.Fatal(err)
		}
	}
	archive, err := zip.OpenReader(filepath.Join(game, "Day1.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	if data, err := fs.ReadFile(archive, "Moves/order"); err != nil || string(data) != "original" {
		t.Fatalf("archived move %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(game, "Day2.zip")); err != nil || string(data) != "prior archive" {
		t.Fatalf("existing archive %q, %v", data, err)
	}
}

// Source-derived: msim_main.Simulation_Cycle_Preparation (335-381),
// mod_database_backup.Backup_All_DBs and mod_file.Copy_All_Files. The GAE
// snapshot covers the unified SQLite database rather than separate stores.
func TestSnapshotBeforeSeed(t *testing.T) {
	db := cycleStore(t, 12, -1)
	if _, err := db.Exec(`UPDATE tkey_Mystic_Realms_game SET dl_random_seed_used=42`); err != nil {
		t.Fatal(err)
	}
	e := Engine{DB: db}
	root, moves := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(moves, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	const data = "move\r\n\x00\xff"
	if err := os.WriteFile(filepath.Join(moves, "turn.txt"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "Game7", "Day12")
	opts := MasterOptions{BackupRoot: root, MoveDirectory: moves, GenerateRandomSeed: true, Timer: func() float32 {
		b, err := os.ReadFile(filepath.Join(dir, "Moves", "turn.txt"))
		if err != nil || string(b) != data {
			t.Fatalf("moves at Timer = %q, %v", b, err)
		}
		return 12.375
	}}
	got, err := e.MasterProcess(7, 2, opts, time.Unix(0, 0))
	if err != nil || got.BackupError != nil || got.MoveCopyError != nil || got.Seed == nil || *got.Seed != 1237 {
		t.Fatalf("result %+v, %v", got, err)
	}
	if entries, err := os.ReadDir(filepath.Join(dir, "Moves")); err != nil || len(entries) != 1 {
		t.Fatalf("moves %v, %v", entries, err)
	}
	snapshot, err := sql.Open("sqlite", filepath.Join(dir, "game.db")+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Close()
	for store, want := range map[*sql.DB]int{snapshot: 42, db: 1237} {
		var status, day, updated, seed int
		err := store.QueryRow(`SELECT fi_simulation_status,dl_current_module_date,db_current_module_date_updated,dl_random_seed_used FROM tkey_Mystic_Realms_game WHERE id_game=7`).Scan(&status, &day, &updated, &seed)
		if err != nil || status != 1 || day != 13 || updated != 0 || seed != want {
			t.Fatalf("state %d/%d/%d/%d, want 1/13/0/%d, %v", status, day, updated, seed, want, err)
		}
	}
	checkTrace(t, snapshot, "status=1,msim_main: Simulation_Cycle_Main@13,date=13/0")
	// Fill_Move_File_Table (600) and Transfer_Text_to_Input_Table (532)
	// log the file count and successful import after the snapshot.
	checkTrace(t, db, "status=1,msim_main: Simulation_Cycle_Main@13,date=13/0,msim_main: Simulation_Cycle_Preparation@13,msim_main: Simulation_Cycle_Preparation@13,msim_main: Simulation_Cycle_Preparation@13,msim_main: Simulation_Cycle_Main@13,morg_order_compilation: Fill_Move_File_Table@13,morg_player_order_compilation: Compile_Moves@13")
}

// msim_main.Simulation_Cycle_Preparation, Simulation_Cycle_Main and
// Master_Process propagate a false backup result. mstd_error.Simulation_Warning
// stops after logging if gb_Stop_on_Errors is set. No rollback is requested.
func TestBackupFailure(t *testing.T) {
	for _, stop := range []bool{false, true} {
		db := cycleStore(t, 12, 1)
		e := Engine{DB: db}
		blocked := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(blocked, nil, 0600); err != nil {
			t.Fatal(err)
		}
		got, err := e.MasterProcess(7, 1, MasterOptions{BackupRoot: blocked, StopOnErrors: stop, Timer: func() float32 { t.Fatal("unexpected Timer"); return 0 }}, time.Unix(0, 0))
		if err != nil || got.BackupError == nil || got.Seed != nil || got.Started != stop || e.ModuleDate != 13 || e.random != nil {
			t.Fatalf("failure %+v, %v", got, err)
		}
		want := "status=1,msim_main: Simulation_Cycle_Main@13,date=13/0,msim_main: Simulation_Cycle_Preparation@13"
		if !stop {
			want += ",msim_main: Simulation_Cycle_Main@13,msim_main: Master_Process@12,status=0"
		}
		checkTrace(t, db, want)
	}
}

// Seed selection is source-derived from msim_main (368-381). Draw vectors
// are independent integer calculations using Microsoft.VisualBasic.VBMath,
// not captured Access output. Compare the first four Rnd calls after
// mstd_math.Random_Reset CLng(42) in the reference build to verify the model.
func TestRandomReset(t *testing.T) {
	for _, tc := range []struct {
		name  string
		seed  any
		timer float32
		want  int32
		draws [4]int
	}{
		{"reuse", 42, 0, 42, [4]int{15230513, 10252336, 2821683, 7274538}},
		{"null", nil, 12.375, 1237, [4]int{2325553, 12791344, 3068979, 16494122}},
		{"midnight", 0, 0, 0, [4]int{5584177, 5374768, 1463603, 8989482}},
		{"negative", -7, 0, -7, [4]int{8708401, 7536432, 10707251, 1181482}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := cycleStore(t, 0, -1)
			if _, err := db.Exec(`UPDATE tkey_Mystic_Realms_game SET dl_random_seed_used=?`, tc.seed); err != nil {
				t.Fatal(err)
			}
			e := Engine{DB: db}
			calls := 0
			opts := MasterOptions{BackupRoot: t.TempDir(), MoveDirectory: filepath.Join(t.TempDir(), "missing"), Timer: func() float32 { calls++; return tc.timer }}
			got, err := e.MasterProcess(7, 1, opts, time.Unix(0, 0))
			wantCalls := 0
			if tc.seed == nil || tc.seed == 0 {
				wantCalls = 1
			}
			if err != nil || got.MoveCopyError == nil || got.Seed == nil || *got.Seed != tc.want || calls != wantCalls || e.ModuleDate != 1 || *got.BackupDay != 1 {
				t.Fatalf("result %+v, calls %d, %v", got, calls, err)
			}
			for i, want := range tc.draws {
				if got := e.Rnd(); got != float32(want)/16777216 {
					t.Fatalf("draw %d = %v, want %d/16777216", i, got, want)
				}
			}
		})
	}
}
