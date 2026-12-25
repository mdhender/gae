// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
)

const compileMovesError = "morg_order_compilation: Compile_Moves"

// Compile_Moves 434-466. The position edit follows Change_Account, even
// when Bill_Position returns False. A later failure doesn't undo billing.
func (c *moveCompiler) recordMove() (string, error) {
	var owner, sent, freeMoves int32
	var testGame, testPlayer, freeMode bool
	var lineCost, minimum sql.NullInt64
	var factor int64
	err := c.DB.QueryRow(`SELECT p.fi_Spielteilnehmer,p.dl_number_of_moves_sent_in,g.dl_free_beginning_moves,
		coalesce(g.db_test_mode,0)<>0,coalesce(a.db_Testspieler,0)<>0,coalesce(p.db_free_mode,0)<>0,
		g.dc_move_line_cost,g.dc_minimum_move_cost,coalesce(t.dn_factor,1)
		FROM tkey_Mystic_Realms_position p JOIN tkey_Mystic_Realms_game g ON g.id_game=?
		LEFT JOIN tkey_Spielteilnehmer a ON a.id_Spielteilnehmer=p.fi_Spielteilnehmer
		LEFT JOIN tfix_Kontobewegungstyp t ON t.id_Kontobewegungstyp=2 WHERE p.id_position=?`, c.CurrentGame, c.PositionPlayed).
		Scan(&owner, &sent, &freeMoves, &testGame, &testPlayer, &freeMode, &lineCost, &minimum, &factor)
	if errors.Is(err, sql.ErrNoRows) {
		msg := fmt.Sprintf("Could not find position #%d in game #%d, could not bill move and update position.", c.PositionPlayed, c.CurrentGame)
		return c.ImportedFile, c.warn(compileMoves, msg, 0)
	}
	if err != nil {
		return "", err
	}
	if !lineCost.Valid {
		return "", c.warn(compileMovesError, "Invalid use of Null", 94)
	}
	size := c.OrderCount + c.SyntaxErrorCost
	// CDbl converts the Currency rate to major units before multiplication.
	// CCur rounds back to ten-thousandths before Maximum compares the minimum.
	units := math.RoundToEven(size * (float64(lineCost.Int64) / 10000) * 10000)
	if units >= 0x1p63 || units < -0x1p63 {
		return "", c.warn(compileMovesError, "Overflow", 6)
	}
	amount := int64(units)
	if minimum.Valid {
		amount = max(amount, minimum.Int64)
	}
	// Is_Free_Move uses the old move count and the owner, not a substitute.
	// Bill_Position still posts positive amounts even for a free move.
	free := testGame || owner > 0 && testPlayer || freeMode || sent < freeMoves
	if amount == math.MinInt64 {
		err = c.warn("morg_player_accounting: Bill_Position", "Overflow", 6)
	} else {
		amount = max(amount, -amount) * factor
		if !free || amount > 0 {
			err = c.changeAccount(owner, amount)
		}
	}
	if err != nil {
		return "", err
	}
	if sent == math.MaxInt32 {
		return "", c.warn(compileMovesError, "Overflow", 6)
	}
	sent++
	_, err = c.DB.Exec(`UPDATE tkey_Mystic_Realms_position SET db_next_report_on_hold=0,db_early_move_already_confirmed=0,
		dl_number_of_moves_sent_in=?,dl_last_move_game_date=?,dd_last_move_size=?,dl_last_move_syntax_errors=?,db_active=1
		WHERE id_position=?`, sent, c.ModuleDate, size, c.SyntaxErrors, c.PositionPlayed)
	if err != nil {
		return "", err
	}
	c.MoveRecorded = true
	msg := fmt.Sprintf("A new move has been compiled and recorded for position #%d through player #%d in game #%d.", c.PositionPlayed, c.PlayerAccount, c.CurrentGame)
	if err := c.appendRemark(compileMoves, msg); err != nil {
		return "", err
	}
	return fmt.Sprintf("Mov%03d-a%s", sent, filepath.Ext(c.ImportedFile)), nil
}

// Change_Account buffers the movement in DAO AddNew. The balance update
// commits first; only then does the movement's Update insert the row.
func (c *moveCompiler) changeAccount(owner int32, amount int64) error {
	var balance sql.NullInt64
	err := c.DB.QueryRow(`SELECT dc_Aktueller_Kontostand FROM qsel_Spielteilnehmer WHERE id_Spielteilnehmer=?`, owner).Scan(&balance)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		msg := fmt.Sprintf("Could not find account #%d for billing move costs of %s", owner, formatCurrency(amount))
		if err := c.warn("morg_player_accounting: Compile_Moves", msg, 0); err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		if balance.Valid && (amount > 0 && balance.Int64 > math.MaxInt64-amount || amount < 0 && balance.Int64 < math.MinInt64-amount) {
			if err := c.warn("morg_player_accounting: Change_Account", "Overflow", 6); err != nil {
				return err
			}
			value := strconv.FormatFloat(float64(amount)/10000, 'f', -1, 64)
			return c.appendRemark("morg_player_accounting: bill_Position", fmt.Sprintf("Player account #%d was not billed with %s.", owner, value))
		}
		balance.Int64 += amount
		if _, err := c.DB.Exec(`UPDATE tkey_Spielteilnehmer SET dc_Aktueller_Kontostand=? WHERE id_Spielteilnehmer=?`, balance, owner); err != nil {
			return err
		}
	}
	return c.DB.QueryRow(`INSERT INTO tdta_Kontobewegungsarchiv(fi_Bewegungstyp,fi_Spielteilnehmer,fi_position,dt_Datum,dc_Zahlung,dc_Neuer_Kontostand)
		VALUES(2,?,?,?,?,?) RETURNING id_Kontobewegung`, owner, c.PositionPlayed, c.SimulationStart.Unix(), amount, balance).Scan(&c.AccountMovementID)
}
