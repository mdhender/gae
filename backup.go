// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"archive/zip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const preparation = "msim_main: Simulation_Cycle_Preparation"

func (e *Engine) backupDirectory(root string, day int32) string {
	return filepath.Join(root, fmt.Sprintf("Game%d", e.CurrentGame), fmt.Sprintf("Day%d", day))
}

func (e *Engine) backupAndReset(result *MasterResult, opts MasterOptions) error {
	dir := e.backupDirectory(opts.BackupRoot, *result.BackupDay)
	if err := e.snapshot(dir); err != nil {
		result.BackupError = err
		result.Warning = "Halted simulation because database backup to " + dir + " failed"
		if err := e.simulationLog(e.ModuleDate, true, preparation, result.Warning); err != nil {
			return err
		}
		// Simulation_Warning executes Stop before returning to its caller.
		if e.StopOnErrors {
			return nil
		}
		if err := e.simulationLog(e.ModuleDate, true, "msim_main: Simulation_Cycle_Main", "Preparation of simulation cycle 1 failed"); err != nil {
			return err
		}
		return e.stopFirstCycle(&result.MasterEntry)
	}
	if err := e.appendRemark(preparation, "Copied databases to: "+dir); err != nil {
		return err
	}
	if opts.MoveDirectory != "" {
		// Copy_All_Files warns and exits locally on the first error.
		result.MoveCopyError = copyMoves(opts.MoveDirectory, filepath.Join(dir, "Moves"))
	}
	if err := e.appendRemark(preparation, "Compressing old game day backup directories..."); err != nil {
		return err
	}
	if err := e.archiveOldDays(filepath.Dir(dir), result); err != nil || (result.Warning != "" && e.StopOnErrors) {
		return err
	}
	return e.resetForDay(result, opts)
}

func (e *Engine) archiveOldDays(root string, result *MasterResult) error {
	const procedure = "mod_database_backup: Compress_Old_Game_Backup_Directories"
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	var days []int
	for _, entry := range entries {
		// Only manage canonical GAE day directories containing a snapshot.
		suffix, ok := strings.CutPrefix(entry.Name(), "Day")
		day, err := strconv.Atoi(suffix)
		if !ok || !entry.IsDir() || err != nil || day < 0 || strconv.Itoa(day) != suffix {
			continue
		}
		if managedDay(filepath.Join(root, entry.Name())) {
			days = append(days, day)
		}
	}
	if len(days) <= 10 {
		return nil
	}
	// The reference retains by numeric date, then archives in name order.
	slices.Sort(days)
	var names []string
	for _, day := range days[:len(days)-10] {
		names = append(names, fmt.Sprintf("Day%d", day))
	}
	slices.Sort(names)
	compressed := 0
	for _, name := range names {
		dir := filepath.Join(root, name)
		if err := archiveDay(dir); err != nil {
			result.Warning = fmt.Sprintf("Error during compression of %s: %v", dir, err)
			if err := e.simulationLog(e.ModuleDate, true, procedure, result.Warning); err != nil || e.StopOnErrors {
				return err
			}
			continue
		}
		compressed++
	}
	if compressed > 0 {
		return e.appendRemark(procedure, fmt.Sprintf("Compressed %d game backup directory(s).", compressed))
	}
	return nil
}

func archiveDay(dir string) error {
	tmp, err := os.CreateTemp(filepath.Dir(dir), ".archive-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	w := zip.NewWriter(tmp)
	if err := errors.Join(w.AddFS(os.DirFS(dir)), w.Close(), tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	// Never replace an existing archive on a retry.
	if err := os.Link(tmp.Name(), dir+".zip"); err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

func managedDay(dir string) bool {
	info, err := os.Lstat(filepath.Join(dir, ".gae-backup"))
	return err == nil && info.Mode().IsRegular()
}

// VACUUM INTO includes committed WAL pages. Publish only a complete snapshot,
// so a failed retry cannot truncate the previous copy.
func (e *Engine) snapshot(dir string) error {
	root := filepath.Dir(dir)
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	if info, err := os.Lstat(root); err != nil || !info.IsDir() {
		return fmt.Errorf("invalid game backup directory %s", root)
	}
	if err := os.Mkdir(dir, 0700); err == nil {
		if err := os.WriteFile(filepath.Join(dir, ".gae-backup"), nil, 0600); err != nil {
			return err
		}
	} else if info, statErr := os.Lstat(dir); statErr != nil || !info.IsDir() || !managedDay(dir) {
		return err
	}
	var active string
	if err := e.DB.QueryRow(`SELECT file FROM pragma_database_list WHERE name='main'`).Scan(&active); err != nil {
		return err
	}
	if active != "" {
		abs, err := filepath.Abs(root)
		if err != nil {
			return err
		}
		parent, err := filepath.EvalSymlinks(abs)
		if err != nil {
			return err
		}
		if rel, err := filepath.Rel(parent, active); err == nil && filepath.IsLocal(rel) {
			return fmt.Errorf("active database inside backup tree %s", root)
		}
	}
	tmp, err := os.CreateTemp(dir, ".snapshot-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Close(); err != nil {
		return err
	}
	if _, err := e.DB.Exec(`VACUUM INTO ?`, tmp.Name()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, "game.db"))
}

func copyMoves(source, target string) error {
	files, err := os.ReadDir(source)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(target, 0700); err != nil {
		return err
	}
	if info, err := os.Lstat(target); err != nil || !info.IsDir() {
		return fmt.Errorf("invalid move backup directory %s", target)
	}
	for _, file := range files {
		if !file.Type().IsRegular() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(source, file.Name()))
		if err != nil {
			return err
		}
		tmp, err := os.CreateTemp(target, ".move-*")
		if err != nil {
			return err
		}
		_, writeErr := tmp.Write(data)
		err = errors.Join(writeErr, tmp.Close())
		if err == nil {
			err = os.Rename(tmp.Name(), filepath.Join(target, file.Name()))
		}
		if err != nil {
			os.Remove(tmp.Name())
			return err
		}
	}
	return nil
}
