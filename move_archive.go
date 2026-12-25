// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Compile_Moves 422-479 and Myr_Mail.mstd_directory_and_pathnames.
func (c *moveCompiler) finishMove(game string, imported []byte) error {
	root, err := os.OpenRoot(game)
	if err != nil {
		return err
	}
	defer root.Close()
	dir := "Moves_Error_Archive"
	name := strings.TrimSuffix(c.ImportedFile, filepath.Ext(c.ImportedFile)) + ".err"
	if c.PlayerVerified {
		dir = filepath.Join("Positions", fmt.Sprintf("Pos%04d", c.PositionPlayed), "Moves_Archive")
	}
	if err := root.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if c.PlayerVerified {
		if err := c.reportTotals(); err != nil {
			return err
		}
		name, err = c.recordMove()
		if err != nil || name == "" {
			return err
		}
	}
	source := filepath.Join("Moves", c.ImportedFile)
	info, err := root.Lstat(source)
	if err != nil {
		return err
	}
	data, err := root.ReadFile(source)
	if err != nil || !info.Mode().IsRegular() || !bytes.Equal(data, imported) {
		return fmt.Errorf("move changed during compilation: %s", source)
	}
	target, err := archiveName(root, dir, name)
	if err != nil {
		return err
	}
	// Unlike Rename, Link cannot overwrite a file created after the lookup.
	if err := root.Link(source, target); err != nil {
		return err
	}
	c.ArchivedFile = filepath.Join(game, target)
	if err := root.Remove(source); err != nil {
		return err
	}
	if !c.PlayerVerified {
		return c.appendRemark(compileMoves, "Could not compile "+c.ImportedFile+". Script contains errors.")
	}
	return nil
}

// Compile_Moves 393-413 informs the position owner, not the submitting
// substitute, then deletes the older move. It never reaches billing.
func (c *moveCompiler) deleteObsolete(path string, confirmBackup func() error) error {
	var owner int32
	var found bool
	err := c.DB.QueryRow(`SELECT p.fi_Spielteilnehmer,EXISTS(SELECT 1 FROM qsel_Spielteilnehmer WHERE id_Spielteilnehmer=p.fi_Spielteilnehmer)
		FROM tkey_Mystic_Realms_position p WHERE p.id_position=?`, c.PositionPlayed).Scan(&owner, &found)
	if err != nil {
		return err
	}
	if found {
		c.skipMail("Send_Player_Message_Txt", c.ModuleDate)
	} else {
		c.Warning = fmt.Sprintf("Could not find account #%d, could not inform player of deletion of old files.", owner)
		if err := c.simulationLog(c.ModuleDate, true, compileMoves, c.Warning); err != nil || c.StopOnErrors {
			return err
		}
	}
	if err := confirmBackup(); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	c.ObsoleteDeleted = true
	return c.appendRemark(compileMoves, "Deleted obsolete move file: "+path)
}

var archiveSuffix = regexp.MustCompile(`-(?:[aA]|[0-9]{1,2})$`)

// mod_file.New_Filename splits at the first dot and starts retries at zero.
func archiveName(root *os.Root, dir, name string) (string, error) {
	entries, err := fs.ReadDir(root.FS(), filepath.ToSlash(dir))
	if err != nil {
		return "", err
	}
	used := make(map[string]bool, len(entries))
	for _, entry := range entries {
		used[strings.ToLower(entry.Name())] = true
	}
	stem, ext, _ := strings.Cut(name, ".")
	stem = archiveSuffix.ReplaceAllString(stem, "")
	for i := 0; used[strings.ToLower(name)]; i++ {
		name = fmt.Sprintf("%s-%d.%s", stem, i, ext)
	}
	return filepath.Join(dir, name), nil
}
