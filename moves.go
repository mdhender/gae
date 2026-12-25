// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/text/encoding/charmap"
)

// Keep reconstruction diagnostics out of the reference simulation log and
// its row limit. Do not include addresses, move contents or credentials.
func (e *Engine) skipMail(routine string, day int32) {
	slog.Warn("Mail stub: skipped call needs investigation", "routine", routine, "game", e.CurrentGame, "day", day)
}

const compileMoves = "morg_player_order_compilation: Compile_Moves"

// Simulation_Warning executes Stop before returning to its caller. Unwind
// nested report and order calls without discarding writes already made.
var errCompilationStopped = errors.New("compilation stopped on warning")

func (c *moveCompiler) warn(proc, text string, code int) error {
	c.Warning = text
	logged, err := c.writeSimulationLog(c.ModuleDate, true, proc, text, code)
	if logged && c.StopOnErrors {
		return errCompilationStopped
	}
	return err
}

func (e *Engine) importMoves(opts MasterOptions, result *MasterResult, now time.Time) error {
	files, err := e.localMoveFiles(opts.MoveDirectory)
	if err != nil {
		return err
	}
	result.MoveFileCount = len(files)
	// Compile_Moves reads both definitions even if Fill_Move_File_Table
	// found nothing. Never substitute English keywords for missing rows.
	var begin, beginGerman, routine, end, endGerman string
	if err := e.DB.QueryRow(`SELECT ds_order_name, ds_order_name_german, ds_basic_routine FROM tfix_order WHERE id_order_code='BMYS'`).Scan(&begin, &beginGerman, &routine); err != nil {
		return fmt.Errorf("load BMYS: %w", err)
	}
	if err := e.DB.QueryRow(`SELECT ds_order_name, ds_order_name_german FROM tfix_order WHERE id_order_code='EMYS'`).Scan(&end, &endGerman); err != nil {
		return fmt.Errorf("load EMYS: %w", err)
	}
	// Only fi_incoming is indexed, and local files all have the default 0, so
	// Jet's sort decides the order of equally dated files. Until a reference
	// run captures it, keep Fill_Move_File_Table's insertion order and say so.
	for i := 1; i < len(files); i++ {
		if files[i].stamp == files[i-1].stamp {
			slog.Warn("Unresolved Access move order: processing equally dated files in directory order", "game", e.CurrentGame, "day", e.ModuleDate, "first", files[i-1].name, "then", files[i].name)
		}
	}
	// Compile_Moves 252-497 compiles each nonempty file before the next one
	// clears ttmp_move_line, then resets the position and player globals.
	compile := func(file localMove, path string, data []byte) (bool, error) {
		if err := e.appendRemark(compileMoves, "Imported player command file: "+path); err != nil {
			return true, err
		}
		c := moveCompiler{Engine: e, MasterResult: result, date: e.ModuleDate, tags: make(map[string]int64)}
		if err := c.verifyOpening(begin, beginGerman, routine, file.stamp, now); err != nil || result.OpeningUnresolved {
			return true, err
		}
		var err error
		switch {
		case result.ReadyForCompilation:
			err = c.compileOrders(end, endGerman)
		case result.PlayerVerified:
			// Lines 371-381 run the 2nd pass for gl_Position_Being_Played even
			// when Get_Compiling_Player postponed or rejected an older move.
			if err = c.loadSettings(); err == nil {
				err = c.secondPass()
			}
		default:
			err = c.unverifiedSecondPass()
		}
		if err != nil || result.UnresolvedLine != 0 {
			return true, err
		}
		switch {
		case result.NewerMoveFileExists:
			return false, c.deleteObsolete(path, func() error { return e.confirmBackup(opts, result, path, data) })
		case result.ReadyForCompilation && opts.GamesRoot == "":
			return false, c.reportTotals()
		case opts.GamesRoot == "" || result.PlayerVerified && !result.ReadyForCompilation:
			// Update_Incoming_Table needs an incoming record. Local files have none.
			return false, nil
		}
		return false, c.finishMove(filepath.Dir(opts.MoveDirectory), data)
	}
	for _, file := range files {
		if _, err := e.DB.Exec(`DELETE FROM ttmp_move_line`); err != nil {
			return err
		}
		path := filepath.Join(opts.MoveDirectory, file.name)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		count, err := e.importLines(data)
		if err != nil {
			return err
		}
		if count == 0 || opts.GamesRoot != "" {
			if err := e.confirmBackup(opts, result, path, data); err != nil {
				return err
			}
		}
		if count == 0 {
			if err := e.appendRemark(compileMoves, "Player input file is empty. File deleted: "+path); err != nil {
				return err
			}
			if err := os.Remove(path); err != nil {
				return err
			}
			continue
		}
		result.MoveResult = MoveResult{ImportedFile: file.name, ImportedLines: count}
		stop, err := compile(file, path, data)
		result.Moves = append(result.Moves, result.MoveResult)
		if err != nil || stop {
			return err
		}
	}
	return nil
}

// Never consume a local file without an independent, identical backup.
func (e *Engine) confirmBackup(opts MasterOptions, result *MasterResult, path string, data []byte) error {
	name := filepath.Base(path)
	backup := filepath.Join(e.backupDirectory(opts.BackupRoot, *result.BackupDay), "Moves", name)
	original, err := os.Lstat(path)
	if err != nil {
		return err
	}
	copyInfo, err := os.Lstat(backup)
	if result.MoveCopyError != nil || err != nil || !original.Mode().IsRegular() || !copyInfo.Mode().IsRegular() || os.SameFile(original, copyInfo) {
		return fmt.Errorf("no independent backup of move %q", name)
	}
	current, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(current, data) {
		return fmt.Errorf("move changed during compilation: %s", path)
	}
	saved, err := os.ReadFile(backup)
	if err != nil || !bytes.Equal(saved, data) {
		return fmt.Errorf("cannot confirm backup of move %q", name)
	}
	return nil
}

type localMove struct {
	name  string
	stamp int64
}

func (e *Engine) localMoveFiles(dir string) ([]localMove, error) {
	if _, err := e.DB.Exec(`DELETE FROM ttmp_move_file`); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, entry := range entries {
		// Myr_Mail.mdb (2008-02-06), morg_mail_const:18 defines
		// gcs_MOVE_FILE_FILTER = "TXT". No incoming mail lookup in local mode.
		if !entry.Type().IsRegular() || !strings.EqualFold(filepath.Ext(entry.Name()), ".txt") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		if _, err := e.DB.Exec(`INSERT INTO ttmp_move_file(ds_move_file_name,dt_creation_date) VALUES (?,?)`, entry.Name(), info.ModTime().Unix()); err != nil {
			return nil, err
		}
	}
	rows, err := e.DB.Query(`SELECT ds_move_file_name,dt_creation_date FROM ttmp_move_file ORDER BY dt_creation_date DESC,fi_incoming DESC,rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var files []localMove
	for rows.Next() {
		var file localMove
		if err := rows.Scan(&file.name, &file.stamp); err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, e.appendRemark("morg_player_order_compilation: Fill_Move_File_Table", "No move files found.")
	}
	return files, e.appendRemark("morg_order_compilation: Fill_Move_File_Table", fmt.Sprintf("Found %d move files.", len(files)))
}

func (e *Engine) importLines(data []byte) (int, error) {
	insert, err := e.DB.Prepare(`INSERT INTO ttmp_move_line(dm_line) VALUES (?)`)
	if err != nil {
		return 0, err
	}
	defer insert.Close()
	count := 0
	// VBA Line Input # consumes CR or CRLF. A bare LF is a control
	// character within a line, handled by Remove_Unwanted_ASCII_Characters.
	for len(data) > 0 {
		var line []byte
		line, data, _ = bytes.Cut(data, []byte{'\r'})
		data = bytes.TrimPrefix(data, []byte{'\n'})
		line, _, _ = bytes.Cut(line, []byte{';'})
		var text strings.Builder
		for _, b := range line {
			if b < 32 {
				b = ' '
			}
			text.WriteRune(charmap.Windows1252.DecodeByte(b))
		}
		if cleaned := strings.Trim(text.String(), " "); cleaned != "" {
			if _, err := insert.Exec(cleaned); err != nil {
				return count, err
			}
			count++
		}
	}
	return count, nil
}
