// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
)

// Get_Compiling_Player checks the requested date before looking at credit.
// The latest send-in timestamp has already been written, even on failure.
func (e *Engine) checkCompilation(arg string, result *MasterResult) error {
	// Get_Compiling_Player_Err resumes at the exit, retaining earlier writes.
	fail := func(code int, text string) error {
		result.Warning = text
		return e.writeSimulationLog(e.ModuleDate, true, "morg_order_compilation: Get_Compiling_Player", text, code)
	}
	var owner, sent, last, cycle, start, simulationCycle int32
	var confirmed, warned int
	err := e.DB.QueryRow(`SELECT p.fi_Spielteilnehmer,p.dl_number_of_moves_sent_in,p.dl_last_move_game_date,
        g.dl_move_cycle,g.dl_scenario_date_start,g.dl_simulation_cycle,
        p.db_early_move_already_confirmed,p.db_low_account_warning_sent
        FROM tkey_Mystic_Realms_position p JOIN tkey_Mystic_Realms_game g ON g.id_game=?
        WHERE p.id_position=?`, e.CurrentGame, result.PositionPlayed).Scan(&owner, &sent, &last, &cycle, &start, &simulationCycle, &confirmed, &warned)
	if err != nil {
		return err
	}
	earliest := int64(last) + int64(cycle)
	requested := int64(e.ModuleDate)
	switch {
	case arg == "":
	case arg[0] == '\'':
		requested, err = e.dateNumber(arg[1 : len(arg)-1])
		if err != nil {
			return err
		}
	default:
		n, err := strconv.ParseFloat(arg, 64)
		days := math.RoundToEven(n) // VBA CLng
		if err != nil || days < math.MinInt32 || days > math.MaxInt32 {
			return fail(6, "Overflow")
		}
		if days > 0 {
			requested = int64(start) + int64(days)
			if sent > 0 {
				requested = earliest + int64(days)
			}
		}
	}
	if requested < math.MinInt32 || requested > math.MaxInt32 || earliest < math.MinInt32 || earliest > math.MaxInt32 {
		return fail(6, "Overflow")
	}
	prefix := fmt.Sprintf("Move for player position #%d being played by player account #%d has been verified", result.PositionPlayed, result.PlayerAccount)
	if int64(e.ModuleDate) < requested || sent > 0 && int64(e.ModuleDate) < earliest {
		result.CompileLater = true
		// The maximum is used only in the mail template, not the saved date.
		result.CompilationPostponementDate = int32(requested)
		if err := e.appendRemark(compileMoves, prefix+" but will be compiled later."); err != nil || confirmed != 0 {
			return err
		}
		if simulationCycle == 0 {
			return fail(11, "Division by zero")
		}
		e.skipMail("Send_Player_Message_Txt", e.ModuleDate)
		_, err = e.DB.Exec(`UPDATE tkey_Mystic_Realms_position SET db_early_move_already_confirmed=1 WHERE id_position=?`, result.PositionPlayed)
		return err
	}
	// A holiday substitute plays under their own account but the position
	// owner's balance controls Check_Account_during_Compilation.
	var balance, limit int64
	if err := e.DB.QueryRow(`SELECT dc_Aktueller_Kontostand,dc_Kreditrahmen FROM qsel_Spielteilnehmer WHERE id_Spielteilnehmer=?`, owner).Scan(&balance, &limit); err != nil {
		return err
	}
	if balance < limit {
		result.Warning = fmt.Sprintf("Balance for player account #%d is at %s and is therefore below minimum account level of %s! Move compilation was postponed.", owner, formatCurrency(balance), formatCurrency(limit))
		if err := e.simulationLog(e.ModuleDate, true, "morg_player_accounting: Check_Account_during_Compilation", result.Warning); err != nil {
			return err
		}
		if warned == 0 {
			e.skipMail("Send_Player_Message_Txt", e.ModuleDate)
			if _, err := e.DB.Exec(`UPDATE tkey_Mystic_Realms_position SET db_low_account_warning_sent=1 WHERE id_position=?`, result.PositionPlayed); err != nil {
				return err
			}
		}
		result.CompileLater = true
		if e.ModuleDate == math.MaxInt32 {
			return fail(6, "Overflow")
		}
		result.CompilationPostponementDate = e.ModuleDate + 1
		return nil
	}
	if warned != 0 {
		if _, err := e.DB.Exec(`UPDATE tkey_Mystic_Realms_position SET db_low_account_warning_sent=0 WHERE id_position=?`, result.PositionPlayed); err != nil {
			return err
		}
	}
	result.ReadyForCompilation = true
	return e.appendRemark(getPlayer, prefix+" and is ready for compilation.")
}

// mstd_date.Datestring_to_Number accepts colon/slash but not slash/slash.
var dateShape = regexp.MustCompile(`^\d(?:.*-.*-|.*:.*[:/]|.*\..*\.)\d`)
var numericDate = regexp.MustCompile(`^(\d+)[-:.](\d+)[-:./](\d+)$`)

func (e *Engine) dateNumber(text string) (int64, error) {
	if !dateShape.MatchString(text) {
		return 0, nil
	}
	parts := numericDate.FindStringSubmatch(text)
	if parts == nil {
		return 0, errors.New("Datestring_to_Number: unresolved nonnumeric calendar date")
	}
	day, dErr := strconv.ParseInt(parts[1], 10, 16)
	month, mErr := strconv.ParseInt(parts[2], 10, 16)
	year, yErr := strconv.ParseInt(parts[3], 10, 32)
	if dErr != nil || mErr != nil || yErr != nil {
		return 0, errors.New("Datestring_to_Number: component overflow")
	}
	var startDay, startYear, yearDays, preceding int64
	err := e.DB.QueryRow(`SELECT dl_scenario_starting_day,dl_scenario_starting_year,
        (SELECT sum(di_number_of_days) FROM tfix_month WHERE id_month>0),
        (SELECT coalesce(sum(di_number_of_days),0) FROM tfix_month WHERE id_month>0 AND id_month<?)
        FROM tkey_Mystic_Realms_scenario WHERE id_scenario=?`, month, e.Scenario.ID).Scan(&startDay, &startYear, &yearDays, &preceding)
	if err != nil {
		return 0, err
	}
	if year < 100 {
		year += 100 * (startYear / 100)
	}
	return day + preceding - startDay + (year-startYear)*yearDays + 1, nil
}

// Format_Number with gcs_CURRENCY_FORMAT (0.00 €). Keep the conversion
// decimal even for balances too large to represent as float64.
func formatCurrency(amount int64) string {
	sign := ""
	units := uint64(amount)
	if amount < 0 {
		sign = "-"
		units = -units
	}
	cents := (units + 50) / 100
	return fmt.Sprintf("%s%d.%02d €", sign, cents/100, cents%100)
}
