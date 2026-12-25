// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func keywordPattern(word string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)` + regexp.QuoteMeta(word))
}

var moveQuotes = strings.NewReplacer("'", "''", `"`, "'")

func (e *moveCompiler) openingLine(begin, german, routine string) (string, error) {
	if begin == "" || german == "" {
		return "", errors.New("empty BMYS keyword")
	}
	keywords := []*regexp.Regexp{keywordPattern(begin), keywordPattern(german)}
	rows, err := e.DB.Query(`SELECT id_line,dm_line FROM ttmp_move_line WHERE dm_line IS NOT NULL ORDER BY id_line`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var line string
		if err := rows.Scan(&e.openingID, &line); err != nil {
			return "", err
		}
		line = moveQuotes.Replace(line)
		// Compile_Moves prefers English even if German occurs earlier on the line.
		for _, keyword := range keywords {
			if match := keyword.FindStringIndex(line); match != nil {
				call, _, closed := strings.Cut(line[match[0]:], ")")
				if !closed {
					// Mid(..., 1, 0) yields an empty expression. A later
					// match gives a negative length and enters the error handler.
					if match[0] == 0 {
						return "", nil
					}
					return "", errors.New("unresolved Compile_Moves Mid length for missing closing parenthesis")
				}
				return keyword.ReplaceAllLiteralString(call+")", routine), nil
			}
		}
	}
	return "", rows.Err()
}

func (e *Engine) watchdog(line string) (string, bool, error) {
	rows, err := e.DB.Query(`SELECT id_keyword,db_prevent_execution FROM tfix_watchdog_word ORDER BY rowid`)
	if err != nil {
		return "", false, err
	}
	defer rows.Close()
	for rows.Next() {
		var word string
		var block int
		if err := rows.Scan(&word, &block); err != nil {
			return "", false, err
		}
		pattern := keywordPattern(word)
		if pattern.MatchString(line) {
			line = pattern.ReplaceAllLiteralString(line, word+";")
			if block != 0 {
				return line, false, nil
			}
		}
	}
	return line, true, rows.Err()
}

// Only dispatch literal Get_Compiling_Player calls. Never pass player text to
// an expression evaluator. Other Eval inputs need a reference run recording
// the corrected expression and the resulting warning or player globals.
const playerText = `('(?:[^']|'')*'|[\pL_][\pL_0-9 ]*)`

var playerCall = regexp.MustCompile(`(?i)^Get_Compiling_Player *\( *([+-]?\d+) *, *([+-]?\d+) *, *` + playerText + ` *, *([+-]?\d+) *, *` + playerText + ` *(?:, *([+-]?\d+(?:\.\d+)?|'[^']*') *)?\)$`)

func (e *moveCompiler) verifyOpening(begin, german, routine string, stamp int64, now time.Time) error {
	result := e.MasterResult
	line, err := e.openingLine(begin, german, routine)
	if err != nil || line == "" {
		return err
	}
	line, allowed, err := e.watchdog(line)
	if err != nil {
		return err
	}
	if !allowed {
		result.Warning = "Player failed watchdog check at begin_Mys(...)"
		return e.simulationLog(e.ModuleDate, true, compileMoves, result.Warning)
	}
	line = strings.ReplaceAll(line, "%", "/100")
	args := playerCall.FindStringSubmatch(line)
	if args == nil || !strings.EqualFold(routine, "Get_Compiling_Player") {
		result.OpeningUnresolved = true
		return nil
	}
	game, gerr := strconv.ParseInt(args[1], 10, 16)
	pos, perr := strconv.ParseInt(args[2], 10, 32)
	account, aerr := strconv.ParseInt(args[4], 10, 32)
	length := utf8.RuneCountInString(line)
	for _, i := range []int{3, 5} {
		if strings.HasPrefix(args[i], "'") {
			args[i] = strings.ReplaceAll(args[i][1:len(args[i])-1], "''", "'")
		} else {
			if strings.EqualFold(strings.TrimSpace(args[i]), "Null") {
				result.OpeningUnresolved = true
				return nil
			}
			length += 2
			args[i] = strings.Trim(args[i], " ")
		}
	}
	if gerr != nil || perr != nil || aerr != nil || length > 255 {
		result.OpeningUnresolved = true
		return nil
	}
	err = e.verifyPlayer(int16(game), int32(pos), args[3], int32(account), args[5], stamp, now, result)
	if err != nil || !result.PlayerVerified || result.NewerMoveFileExists {
		return err
	}
	if err := e.checkCompilation(args[6], result); err != nil || !result.ReadyForCompilation {
		return err
	}
	// Rebuild the corrected call with the password masked before it reaches the report.
	indices := playerCall.FindStringSubmatchIndex(line)
	call := line[len(routine):indices[6]] + `"` + args[3] + `"` + line[indices[7]:indices[10]] + `"***"` + line[indices[11]:]
	return e.startReport(begin, german, strings.ReplaceAll(call, "'", `"`))
}

const getPlayer = "morg_player_order_compilation: Get_Compiling_Player"
const canPlay = "morg_player_accounting: Account_Can_Play_Position"

func (e *Engine) verifyPlayer(game int16, pos int32, name string, account int32, password string, stamp int64, now time.Time, result *MasterResult) error {
	reject := func(proc, mail, text string) error {
		result.Warning = text
		if err := e.simulationLog(e.ModuleDate, true, proc, text); err != nil {
			return err
		}
		if mail != "" {
			e.skipMail(mail, e.ModuleDate)
		}
		return nil
	}
	var first, last, login, secret sql.NullString
	err := e.DB.QueryRow(`SELECT ds_Vorname,ds_Nachname,ds_login_name,ds_Kodewort FROM qsel_Spielteilnehmer WHERE id_Spielteilnehmer=?`, account).Scan(&first, &last, &login, &secret)
	if errors.Is(err, sql.ErrNoRows) {
		return reject(getPlayer, "", fmt.Sprintf("Account number#%d does not exist.", account))
	}
	if err != nil {
		return err
	}
	var exists bool
	if err := e.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM tkey_Mystic_Realms_game WHERE id_game=?)`, game).Scan(&exists); err != nil {
		return err
	}
	if game <= 0 || !exists {
		return reject(getPlayer, "Send_Email", fmt.Sprintf("Impossible game number#%d. Please recheck.", game))
	}
	var owner int32
	var substitute, previous sql.NullInt64
	err = e.DB.QueryRow(`SELECT fi_Spielteilnehmer,fi_Urlaubsvertretung,dt_last_move_sendin_date FROM tkey_Mystic_Realms_position WHERE id_position=?`, pos).Scan(&owner, &substitute, &previous)
	if errors.Is(err, sql.ErrNoRows) {
		return reject(getPlayer, "Send_Email", fmt.Sprintf("Position #%d does not exist in game number#%d. Please recheck.", pos, game))
	}
	if err != nil {
		return err
	}
	if game != e.CurrentGame {
		return reject(getPlayer, "Send_Email", fmt.Sprintf("Position #%d from game #%d is trying to compile move in game #%d.", pos, game, e.CurrentGame))
	}
	if login.String == "" {
		if err := e.simulationLog(e.ModuleDate, true, "morg_player_order_compliation: Get_Compiling_Player", fmt.Sprintf("Player account #%d has no login name.", account)); err != nil {
			return err
		}
	}
	const message = "Send_Player_Message_Txt"
	trim := func(s string) string { return strings.Trim(s, " ") }
	matches := func(s string) bool { return strings.EqualFold(trim(name), trim(s)) }
	knownName := first.Valid && matches(first.String) || last.Valid && matches(last.String) ||
		login.Valid && matches(login.String) || matches(trim(first.String)+" "+trim(last.String)) ||
		matches(last.String+", "+first.String)
	if !knownName {
		return reject(getPlayer, message, fmt.Sprintf("Could not match %s with %s %s or %s from account number #%d.", name, first.String, last.String, login.String, account))
	}
	if password == "" {
		return reject(getPlayer, message, fmt.Sprintf("Empty passwords are not acceptable.Please note: account number#%d needs a correct password.", account))
	}
	if !secret.Valid {
		result.OpeningUnresolved = true
		return nil
	}
	if !strings.EqualFold(trim(password), trim(secret.String)) {
		return reject(getPlayer, message, fmt.Sprintf("Password not correct for account number#%d.", account))
	}
	if pos == 0 {
		return reject(canPlay, message, "Invalid position number given.")
	}
	if account == 0 {
		return reject(canPlay, message, "Invalid account number given.")
	}
	if account != owner {
		active := false
		if substitute.Int64 > 0 && substitute.Int64 == int64(account) {
			err := e.DB.QueryRow(`SELECT db_immer_Urlaubsvertretung_zulassen<>0 OR ? BETWEEN
				coalesce(dt_Urlaubsbeginn,'1899-12-30') AND coalesce(dt_Urlaubsende,'1899-12-30')
				FROM tkey_Spielteilnehmer WHERE id_Spielteilnehmer=?`, now.Format(time.DateOnly), owner).Scan(&active)
			if err != nil {
				return err
			}
		}
		if !active {
			return reject(canPlay, message, fmt.Sprintf("Player account #%d is not allowed to play position #%d anymore!", account, pos))
		}
	}
	result.PlayerVerified, result.PlayerAccount, result.PositionPlayed = true, account, pos
	if !previous.Valid || previous.Int64 < stamp {
		_, err = e.DB.Exec(`UPDATE tkey_Mystic_Realms_position SET dt_last_move_sendin_date=? WHERE id_position=?`, stamp, pos)
	} else {
		result.NewerMoveFileExists = previous.Int64 > stamp
	}
	return err
}
