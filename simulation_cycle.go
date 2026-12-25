package gae

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// BackupDay identifies the requested backup, including day zero. Seed is
// set only after Random_Reset. Neither implies the whole day succeeded.
type MasterResult struct {
	MasterEntry
	BackupDay     *int32
	BackupError   error
	MoveCopyError error
	Seed          *int32
	// IncomingMailDay records the date passed to the mail stub.
	IncomingMailDay *int32
	MoveFileCount   int
	// MoveResult describes the last nonempty move file. Moves lists every
	// nonempty file in processing order, including the last.
	MoveResult
	Moves []MoveResult
}

// MoveResult follows one nonempty move file through Compile_Moves.
// Warnings are reported in MasterEntry.Warning.
type MoveResult struct {
	ImportedFile                string
	ImportedLines               int
	OpeningUnresolved           bool // Unsupported Access expression or routine; input remains staged.
	PlayerVerified              bool // Before compilation date checks and billing.
	PlayerAccount               int32
	PositionPlayed              int32
	NewerMoveFileExists         bool
	CompileLater                bool
	CompilationPostponementDate int32
	ReadyForCompilation         bool
	CompilationReportID         int64
	CompilationComplete         bool // Through the report footnote, before billing or archiving.
	UnresolvedLine              int  // Physical line after BMYS, zero if none.
	SyntaxErrors                int
	OrderCount                  float64
	SyntaxErrorCost             float64
	AccountMovementID           int64
	MoveRecorded                bool
	ArchivedFile                string
	ObsoleteDeleted             bool
}

type simulationCycle struct {
	*Engine
	*MasterResult
}

// Simulation_Warning executes Stop before returning to its caller. Unwind
// nested calls without discarding the writes that preceded the warning.
var errSimulationStopped = errors.New("simulation stopped on warning")

func (c *simulationCycle) warn(proc, text string, code int) error {
	c.Warning = text
	logged, err := c.writeSimulationLog(c.ModuleDate, true, proc, text, code)
	if logged && c.StopOnErrors {
		return errSimulationStopped
	}
	return err
}

// MasterProcess runs the first cycle through end-of-day positional fields.
// Mail calls only log diagnostics.
func (e *Engine) MasterProcess(gameID, days int16, opts MasterOptions, now time.Time) (MasterResult, error) {
	if opts.GamesRoot != "" && opts.BackupRoot != "" {
		if opts.MoveDirectory != "" {
			return MasterResult{}, fmt.Errorf("specify GamesRoot or MoveDirectory, not both")
		}
		opts.MoveDirectory = filepath.Join(opts.GamesRoot, fmt.Sprintf("Game%03d", gameID), "Moves")
		for _, dir := range []string{filepath.Dir(opts.MoveDirectory), opts.MoveDirectory} {
			info, err := os.Lstat(dir)
			if err != nil {
				return MasterResult{}, err
			}
			if !info.IsDir() {
				return MasterResult{}, fmt.Errorf("expected a directory, not a link or file: %s", dir)
			}
		}
	}
	entry, err := e.BeginMasterProcess(gameID, days, opts, now)
	result := MasterResult{MasterEntry: entry}
	if err != nil || !entry.Started || e.Scenario.ID <= 0 || (entry.Prompt != "" && opts.ConfirmGMTasks == nil) {
		return result, err
	}
	if opts.ReceiveEmailAtStart {
		e.skipMail("Receive_All_Mail", e.ModuleDate)
	}
	e.statusText = fmt.Sprintf("Starting simulation cycle 1 which will simulate module date #%d", e.ModuleDate)
	if err := e.simulationLog(e.ModuleDate, false, "msim_main: Simulation_Cycle_Main", e.statusText); err != nil {
		return result, err
	}
	if err := e.prepareDay(); err != nil {
		return result, err
	}
	// Current_Date still uses the temporary global until after Random_Reset.
	result.BackupDay = new(e.ModuleDate - 1)
	if opts.BackupRoot == "" {
		return result, nil
	}
	if err := e.backupAndReset(&result, opts); err != nil || result.Seed == nil {
		return result, err
	}
	month, err := e.currentMonth()
	if err != nil {
		return result, err
	}
	e.ModuleMonth = month
	e.statusText = "Compiling Moves (cycle 1)"
	if err := e.simulationLog(e.ModuleDate, false, "msim_main: Simulation_Cycle_Main", e.statusText); err != nil {
		return result, err
	}
	// The caller supplies the resolved Directory_Move_Files path. The
	// reference exits Compile_Moves on an empty string, not an empty folder.
	if opts.MoveDirectory == "" {
		result.Warning = "Could not find move files path. Move compilation cancelled."
		logged, err := e.writeSimulationLog(e.ModuleDate, true, compileMoves, result.Warning, 0)
		if err != nil || logged && e.StopOnErrors {
			return result, err
		}
	} else {
		result.IncomingMailDay = new(e.ModuleDate - 1)
		e.skipMail("Set_Incoming_Mails_to_Processed", *result.IncomingMailDay)
		e.skipMail("Get_All_EMails", e.ModuleDate)
		err = e.importMoves(opts, &result, now)
		if err == errSimulationStopped {
			return result, nil
		}
		// Standalone inboxes stop at the report, before billing and resets.
		if err != nil || result.OpeningUnresolved || result.UnresolvedLine != 0 || opts.GamesRoot == "" {
			return result, err
		}
	}
	cycle := simulationCycle{e, &result}
	if err = cycle.beginDayResets(); err == nil {
		err = cycle.startOrders()
	}
	if err == nil {
		err = cycle.startDayEnd()
	}
	if err == errSimulationStopped {
		return result, nil
	}
	return result, err
}

func (e *Engine) prepareDay() error {
	var day int32
	var updated sql.NullInt64
	err := e.DB.QueryRow(`SELECT dl_current_module_date, db_current_module_date_updated
		FROM tkey_Mystic_Realms_game WHERE id_game = ?`, e.CurrentGame).Scan(&day, &updated)
	if err != nil {
		return fmt.Errorf("read preparation date: %w", err)
	}
	if !updated.Valid {
		return fmt.Errorf("game %d: CBool(Null) requires Simulation_Cycle_Preparation_Err", e.CurrentGame)
	}
	switch {
	case updated.Int64 != 0 && day > 0:
		day++
	case day <= 1:
		text := fmt.Sprintf("This is the very first day of game #%d", e.CurrentGame)
		if err := e.appendRemark("msim_main: Simulation_Cycle_Preparation", text); err != nil {
			return err
		}
		day = 1
	default:
		return nil
	}
	_, err = e.DB.Exec(`UPDATE tkey_Mystic_Realms_game SET dl_current_module_date = ?,
		db_current_module_date_updated = 0 WHERE id_game = ?`, day, e.CurrentGame)
	if err != nil {
		return fmt.Errorf("prepare game %d: %w", e.CurrentGame, err)
	}
	return nil
}

func (e *Engine) stopFirstCycle(entry *MasterEntry) error {
	e.StopOnErrors = false
	const text = "Master process failed because simulation cycle 1 was unsuccessful"
	// Master_Process temporarily subtracts one for the failure log. With no
	// positive date, Simulation_Warning calls Warning and then Current_Date.
	if e.ModuleDate == 1 {
		entry.Warning = "Program error has occured in <mstd_error: Simulation_Warning>.\r\n\r\nThere is no module date or game id yet!\r\nCould not record the following simulation warning:\r\n" + text + "\r\nin msim_main: Master_Process"
		var day int32
		if err := e.DB.QueryRow(`SELECT dl_current_module_date FROM tkey_Mystic_Realms_game WHERE id_game = ?`, e.CurrentGame).Scan(&day); err != nil {
			return err
		}
		e.ModuleDate = day + 1
	} else {
		entry.Warning = text
		if err := e.simulationLog(e.ModuleDate-1, true, "msim_main: Master_Process", text); err != nil {
			return err
		}
	}
	if _, err := e.DB.Exec(`UPDATE tkey_Mystic_Realms_game SET fi_simulation_status = 0 WHERE id_game = ?`, e.CurrentGame); err != nil {
		return fmt.Errorf("clear game %d running status: %w", e.CurrentGame, err)
	}
	entry.Started = false
	return nil
}

// Simulation_Remark prefixes follow-up remarks with the last new status text.
func (e *Engine) appendRemark(procedure, text string) error {
	if e.statusText != "" {
		text = e.statusText + ": " + text
	}
	return e.simulationLog(e.ModuleDate, false, procedure, text)
}

func (e *Engine) simulationLog(day int32, warning bool, procedure, text string) error {
	_, err := e.writeSimulationLog(day, warning, procedure, text, 0)
	return err
}

// mstd_error.Simulation_Remark and Simulation_Warning share a global row
// limit. Both counts 100000 and 100001 produce an overflow record.
// The overflow branches return before Simulation_Warning reaches Stop.
func (e *Engine) writeSimulationLog(day int32, warning bool, procedure, text string, code int) (bool, error) {
	var count int
	if err := e.DB.QueryRow(`SELECT COUNT(*) FROM tdta_simulation_log`).Scan(&count); err != nil {
		return false, err
	}
	switch {
	case count > 100001:
		return false, nil
	case count >= 100000:
		procedure = "mstd_error: Simulation_Remark"
		if warning {
			procedure = "mstd_error: Simulation_Warning"
		}
		warning = true
		code = 0
		text = "Simulation Log overflow. Maximum number of entries reached."
	}
	_, err := e.DB.Exec(`INSERT INTO tdta_simulation_log
		(fi_game, dl_module_day, db_error, ds_procedure, ds_entry_text, dl_error_code) VALUES (?, ?, ?, ?, substr(?, 1, 255), ?)`,
		e.CurrentGame, day, warning, procedure, text, code)
	return count < 100000 && err == nil, err
}
