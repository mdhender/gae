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
	for i, file := range files {
		// No incoming ID breaks ties for local files. Capture the first row
		// of the Access join with two equally dated files before picking one.
		if i+1 < len(files) && files[i+1].stamp == file.stamp {
			return fmt.Errorf("unresolved Access move order for %q and %q", file.name, files[i+1].name)
		}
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
		// Never consume a local file without an independent, identical backup.
		if count == 0 || opts.GamesRoot != "" {
			backup := filepath.Join(e.backupDirectory(opts.BackupRoot, *result.BackupDay), "Moves", file.name)
			original, err := os.Lstat(path)
			if err != nil {
				return err
			}
			copyInfo, err := os.Lstat(backup)
			if result.MoveCopyError != nil || err != nil || !original.Mode().IsRegular() || !copyInfo.Mode().IsRegular() || os.SameFile(original, copyInfo) {
				return fmt.Errorf("no independent backup of move %q", file.name)
			}
			saved, err := os.ReadFile(backup)
			if err != nil || !bytes.Equal(saved, data) {
				return fmt.Errorf("cannot confirm backup of move %q", file.name)
			}
		}
		if count > 0 {
			result.ImportedFile, result.ImportedLines = file.name, count
			if err := e.appendRemark(compileMoves, "Imported player command file: "+path); err != nil {
				return err
			}
			c := moveCompiler{Engine: e, MasterResult: result, date: e.ModuleDate, tags: make(map[string]int64)}
			if err := c.verifyOpening(begin, beginGerman, routine, file.stamp, now); err != nil || result.OpeningUnresolved {
				return err
			}
			if result.ReadyForCompilation {
				if err := c.compileOrders(end, endGerman); err != nil || result.UnresolvedLine != 0 {
					return err
				}
				if opts.GamesRoot == "" {
					return c.reportTotals()
				}
			} else if opts.GamesRoot == "" || result.PlayerVerified || e.StopOnErrors && result.Warning != "" {
				return nil
			}
			return c.finishMove(filepath.Dir(opts.MoveDirectory), data)
		}
		if err := e.appendRemark(compileMoves, "Player input file is empty. File deleted: "+path); err != nil {
			return err
		}
		if err := os.Remove(path); err != nil {
			return err
		}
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
	rows, err := e.DB.Query(`SELECT ds_move_file_name,dt_creation_date FROM ttmp_move_file ORDER BY dt_creation_date DESC,fi_incoming DESC`)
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
