package gae

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"time"
)

// Engine retains the VBA globals across calls against a SQLite store.
type Engine struct {
	DB              *sql.DB
	CurrentGame     int16
	DebugOutput     bool
	StopOnErrors    bool
	SimulationStart time.Time
	ModuleDate      int32
	ModuleMonth     int16
	Scenario        Scenario
	random          *rand.Rand
	statusText      string
	urgent          bool // gb_Order_Urgency survives compilation into execution.
	auraScenario    int16
	auraFactor      float64
	auraAddend      float64
}

type MasterOptions struct {
	DebugOutput           bool
	StopOnErrors          bool
	SuppressGMTaskWarning bool
	ReceiveEmailAtStart   bool
	// ConfirmGMTasks receives the prompt and any preceding mail request.
	// Leave nil to stop at the prompt without choosing an answer.
	ConfirmGMTasks func(MasterEntry) bool
	// A blank BackupRoot stops before any filesystem work. Otherwise the
	// GAE writes Game<id>/Day<day> beneath this dedicated backup root.
	BackupRoot string
	// GamesRoot enables billing and archiving in the reference GameNNN layout.
	// Use MoveDirectory instead for a standalone inbox that stops at the report.
	GamesRoot          string
	MoveDirectory      string
	GenerateRandomSeed bool
	// Timer supplies VBA Single seconds since midnight at seed generation.
	// A nil Timer reads the local clock.
	Timer func() float32
}

// MasterEntry describes where execution stopped, not the result of a day.
type MasterEntry struct {
	Started    bool
	Warning    string
	Prompt     string
	Remark     string
	TaskFilter string
	// GM_Task_Warning calls Send_Email before prompting. Record the request
	// without contacting a mail server.
	EmailTo, EmailSubject, EmailBody string
}

// BeginMasterProcess runs through scenario reload and the first GM task check.
// Started means the game is marked running, even if
// execution has paused for a prompt. No simulation cycle has run yet.
func (e *Engine) BeginMasterProcess(gameID, days int16, opts MasterOptions, now time.Time) (MasterEntry, error) {
	const warning = "Program error has occured in <msim_main: Master_Process>.\r\n\r\n"
	if days <= 0 {
		return MasterEntry{Warning: warning + "Number of days to simulate must be at least 1. Could not continue Master Process"}, nil
	}

	e.CurrentGame = gameID
	e.DebugOutput = opts.DebugOutput
	e.StopOnErrors = opts.StopOnErrors

	var status sql.NullInt16
	var date sql.NullInt32
	var updated sql.NullInt64
	err := e.DB.QueryRow(`SELECT fi_simulation_status, dl_current_module_date, db_current_module_date_updated
		FROM tkey_Mystic_Realms_game WHERE id_game = ?`, gameID).Scan(&status, &date, &updated)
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
	entry := MasterEntry{Started: true}
	entry.Prompt, err = e.reloadScenario()
	if err != nil || entry.Prompt != "" {
		return entry, err
	}
	// Maximum(Null, 1) returns Null. Stop at the unresolved VBA error path
	// rather than replacing a failed Long assignment with a guessed date.
	if !date.Valid || (date.Int32 == math.MaxInt32 && updated.Int64 != 0) {
		return entry, fmt.Errorf("game %d: module date assignment requires Master_Process_Err", gameID)
	}
	e.ModuleDate = max(date.Int32, 1)
	if updated.Int64 != 0 {
		e.ModuleDate++
	}
	err = e.checkGMTasks(&entry, opts)
	return entry, err
}

func (e *Engine) checkGMTasks(entry *MasterEntry, opts MasterOptions) error {
	// GM_Task_Warning counts unfinished tasks across all games. Only the
	// form opened after a No response filters by fi_game.
	var count int
	if err := e.DB.QueryRow(`SELECT COUNT(id_gamemaster_task) FROM tdta_gamemaster_task WHERE db_task_completed = 0`).Scan(&count); err != nil {
		return fmt.Errorf("count unfinished gamemaster tasks: %w", err)
	}
	if count == 0 {
		return nil
	}
	message := "There is 1 uncompleted gamemaster task"
	if count > 1 {
		message = fmt.Sprintf("There are %d uncompleted gamemaster tasks", count)
	}
	if !opts.SuppressGMTaskWarning {
		var email sql.NullString
		if err := e.DB.QueryRow(`SELECT ds_gamemaster_email FROM tkey_Mystic_Realms_game WHERE id_game = ?`, e.CurrentGame).Scan(&email); err != nil {
			return fmt.Errorf("look up gamemaster email: %w", err)
		}
		if email.String != "" {
			e.skipMail("Send_Email", e.ModuleDate)
			entry.EmailTo = email.String
			entry.EmailSubject = "Mysticora simulation halted"
			entry.EmailBody = message + "\r\nSimulation was halted."
		}
		entry.Prompt = message + ".\r\nContinue anyway?"
		if opts.ConfirmGMTasks == nil {
			return nil
		}
		if !opts.ConfirmGMTasks(*entry) {
			entry.TaskFilter = fmt.Sprintf("fi_game=%d AND db_task_completed=False", e.CurrentGame)
			return e.stopFirstCycle(entry)
		}
	}
	entry.Remark = message + " which are being skipped."
	return e.appendRemark("msim_main: GM_Task_Warning", entry.Remark)
}
