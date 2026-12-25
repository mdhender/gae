package gae

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Engine retains the VBA globals across calls against a SQLite store.
type Engine struct {
	DB              *sql.DB
	CurrentGame     int16
	DebugOutput     bool
	StopOnErrors    bool
	SimulationStart time.Time
}

type MasterOptions struct {
	DebugOutput  bool
	StopOnErrors bool
}

// MasterEntry describes where execution stopped, not the result of a day.
type MasterEntry struct {
	Started bool
	Warning string
	Prompt  string
}

// BeginMasterProcess runs msim_main.Master_Process through the first status
// write. A started game remains running; no simulation cycle has run yet.
func (e *Engine) BeginMasterProcess(gameID, days int16, opts MasterOptions, now time.Time) (MasterEntry, error) {
	const warning = "Program error has occured in <msim_main: Master_Process>.\r\n\r\n"
	if days <= 0 {
		return MasterEntry{Warning: warning + "Number of days to simulate must be at least 1. Could not continue Master Process"}, nil
	}

	e.CurrentGame = gameID
	e.DebugOutput = opts.DebugOutput
	e.StopOnErrors = opts.StopOnErrors

	var status sql.NullInt16
	err := e.DB.QueryRow(`SELECT fi_simulation_status FROM tkey_Mystic_Realms_game WHERE id_game = ?`, gameID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return MasterEntry{Warning: fmt.Sprintf(warning+"Could not find game #%d. Could not continue Master Process", gameID)}, nil
	}
	if err != nil {
		return MasterEntry{}, fmt.Errorf("read game %d: %w", gameID, err)
	}
	// In VBA, If Null <> 0 Then does not enter the rejection branch.
	if status.Valid && status.Int16 != 0 {
		return MasterEntry{Warning: fmt.Sprintf(warning+"Game #%d already being simulated. Could not continue Master Process", gameID)}, nil
	}

	e.SimulationStart = now
	if gameID <= 0 {
		// Current_Game asks for a selection before Set_Game_Simulation_Status.
		return MasterEntry{Prompt: "There is no game currently selected.\r\nDo you want to select a game?"}, nil
	}
	_, err = e.DB.Exec(`UPDATE tkey_Mystic_Realms_game SET fi_simulation_status = 1 WHERE id_game = ?`, gameID)
	if err != nil {
		return MasterEntry{}, fmt.Errorf("set game %d running: %w", gameID, err)
	}
	return MasterEntry{Started: true}, nil
}
