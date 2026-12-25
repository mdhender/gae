// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"database/sql"
	"strings"
	"testing"
	"time"
)

// Synthetic definitions and template strings, not recovered scenario data.
func compileMove(t *testing.T, setup, body string) (*sql.DB, MasterResult, reportText) {
	t.Helper()
	db := cycleStore(t, 5, 0)
	_, err := db.Exec(`UPDATE tfix_order SET ds_basic_routine='Get_Compiling_Player' WHERE id_order_code='BMYS';
	UPDATE tkey_Mystic_Realms_scenario SET dl_scenario_starting_year=2008,dl_scenario_starting_day=29;
	UPDATE tfix_month SET ds_month_name='First',ds_month_name_german='Erster';
	INSERT INTO tkey_Adressen(id_Adress_Nr,ds_Vorname,ds_Nachname) VALUES(1,'Ada','Lovelace');
	INSERT INTO tkey_Spielteilnehmer(id_Spielteilnehmer,fi_Adresse,ds_login_name,ds_Kodewort) VALUES(12,1,'ada','secret');
	INSERT INTO tkey_Mystic_Realms_position(id_position,fi_Spielteilnehmer,db_default_order_urgency) VALUES(42,12,-1);
	INSERT INTO tfix_order(id_order_code,ds_order_name,ds_order_name_german,ds_basic_routine,id_order_code_german,dd_line_cost,
		db_date_parameter,db_retry_parameter,db_repeat_parameter,db_executor_parameter) VALUES('SD','Set_Date','Datum','myr_Set_Date','DT',0.25,0,0,0,0),
	('SETP','Position','Stelle','myr_SET_Position_parameter','SP',0.5,1,1,1,0),
	('SETA','Account','Konto','myr_SET_Account_parameter','SK',1,0,0,0,0),
	('ESC','Escape','Flucht','myr_ESCape','FL',1,0,0,0,1);
	INSERT INTO tfix_order_synonym VALUES('When','SD');` + setup)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeMove(t, dir, "turn.txt", "ignored\rAnfang(7,42,Ada,12,secret)\r"+body, 200)
	e := Engine{DB: db}
	r, err := e.MasterProcess(7, 1, MasterOptions{BackupRoot: t.TempDir(), MoveDirectory: dir, Timer: func() float32 { return 1 }}, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	var text reportText
	err = db.QueryRow(`SELECT dm_text,dm_text_german FROM tdta_report WHERE id_report=? AND fi_player_position=42 AND dl_module_day=5 AND fi_report_type=2`, r.CompilationReportID).Scan(&text.en, &text.de)
	if err != nil {
		t.Fatal(err)
	}
	return db, r, text
}

// Source-derived: Compile_Moves 268-433, Compile_Line 1190-1273,
// mstd_report.Create_Compilation_Report and Format_Compilation_Report_Line.
func TestCompilationReport(t *testing.T) {
	db, r, text := compileMove(t, "", "When(2.5)\rBogus(foo)\rDatum(-7)\rfirst: SP(,,_\r2,4,blue)\rFIRST: SETA(42,3,0)\rprefix ENDE suffix\rIgnored()")
	if !r.CompilationComplete || r.SyntaxErrors != 2 || r.OrderCount != 2.75 || r.SyntaxErrorCost != 0.2 {
		t.Fatalf("%+v", r)
	}
	want := strings.Repeat("-", 90) + "\r\n" + strings.Repeat(" ", 32) + "Compilation 03-First-2009\r\n" +
		"000: StartTurn(7,42,\"Ada\",12,\"***\")\r\n     OK default date=03-First-2009\r\n" +
		"001: Set_Date(2.5)\r\n     OK result=7; no. of orders=0.25\r\n" +
		"002: Bogus(\"foo\")\r\n     syntax error: Unknown Bogus\r\n" +
		"003: Set_Date(-7)\r\n     syntax error in expression parameters\r\n" +
		"005: Position(,,2,4,\"blue\")\r\n     OK; no. of orders=1.50; tag recorded (first)\r\n" +
		"006: Account(42,3,0)\r\n     OK; no. of orders=1; duplicate tag found - not recorded\r\n" +
		"007: FinishTurn()" + strings.Repeat(" ", 50) + "OK\r\n" + strings.Repeat("-", 45) + "\r\nErrors 2: 0.20 + 2.75 = 2.95\r\n"
	if text.en != want {
		t.Errorf("report %q, want %q", text.en, want)
	}
	for _, part := range []string{"000: Anfang(7,42,\"Ada\",12,\"***\")\r\n     OK Standarddatum=03-Erster-2009", "001: Datum(2.5)\r\n     OK Ergebnis=7; Befehlsanzahl=0,25", "Syntaxfehler: Unbekannt Bogus", "dopplelte Markierung gefunden - nicht gespeichert", "007: Ende()", "Fehler 2: 0,20 + 2,75 = 2,95\r\n"} {
		if !strings.Contains(text.de, part) {
			t.Errorf("missing %q in %q", part, text.de)
		}
	}
	var count int
	err := db.QueryRow(`SELECT count(*) FROM tdta_order_to_be_executed WHERE fi_game=7 AND fi_position=42 AND db_default_urgency=1
		AND ds_condition_line IS NULL AND db_compile_on_2nd_pass=0 AND ((fi_order='SETP' AND dl_module_day=7 AND dl_retries_left=3 AND dl_repeats_left=2
		AND dd_line_cost=1.5 AND di_first_runtime_param_index=3 AND dl_compilation_report_line_number=5
		AND ds_order_line='myr_SET_Position_parameter(Null,Null,2,4,''blue'')' AND ds_presentation_line_german='Stelle(,,2,4,"blue")')
		OR (fi_order='SETA' AND dl_module_day=5 AND di_first_runtime_param_index=0 AND dl_compilation_report_line_number=6))`).Scan(&count)
	if err != nil || count != 2 {
		t.Fatalf("queue count %d: %v", count, err)
	}
}

// Source-derived: Get_Compiletime_Params, myr_SET_Position_parameter,
// myr_SET_Account_parameter, Check_Parameters_Correctness and Watchdog_Check.
func TestOrderFailuresAndLimits(t *testing.T) {
	db, r, text := compileMove(t, `INSERT INTO tfix_watchdog_word VALUES('myr_ESCape',1);`, "ESC(9)\rAccount(0)\rSETP(0,2,1,5,)\rSETP(-8,31,91,3,-1)")
	if !r.CompilationComplete || r.SyntaxErrors != 3 || r.OrderCount != 45.5 || !strings.Contains(text.en, "004: FinishTurn()") {
		t.Fatalf("%+v %q", r, text.en)
	}
	var log string
	err := db.QueryRow(`SELECT group_concat(ds_entry_text,'|' ORDER BY id_simulation_log_entry) FROM tdta_simulation_log WHERE db_error<>0`).Scan(&log)
	if err != nil || log != "WATCHDOG ALERT: Position #42 being played by player#12 attempted illegal function call in line: ESC(9)|Line 001 by position #42 contains a syntax error: Escape(9)|Line 002 by position #42 contains a syntax error: Account(0)|Line 003 by position #42 contains a syntax error: Position(0,2,1,5,)" {
		t.Fatalf("%q %v", log, err)
	}
	var n int
	err = db.QueryRow(`SELECT count(*) FROM tdta_order_to_be_executed WHERE dl_module_day=0 AND dl_retries_left=30 AND dl_repeats_left=90 AND dd_line_cost=45.5`).Scan(&n)
	if err != nil || n != 1 {
		t.Fatalf("queue %d: %v", n, err)
	}
}

// Compile_Moves 335-388 flushes the pending line only at an actual EMYS.
// Replace_Function_Names prefers the position's language on a collision.
func TestCompilationContinuations(t *testing.T) {
	const setup = `UPDATE tkey_Mystic_Realms_position SET db_alternative_language=1;
		UPDATE tfix_order SET id_order_code_german='SETA' WHERE id_order_code='SD';`
	_, r, text := compileMove(t, setup, "SETA(\r2)\runfinished\rFinishTurn()")
	// The pending word takes EMYS's physical number, then 338-339 increment again.
	if !r.CompilationComplete || r.SyntaxErrors != 1 || r.OrderCount != 0.25 ||
		!strings.Contains(text.en, "002:  Set_Date(2)\r\n     OK result=7;") ||
		!strings.Contains(text.en, "004: \"unfinished\"\r\n     syntax error: unknown or no order called\r\n005: FinishTurn()") {
		t.Fatalf("%+v %q", r, text.en)
	}
	_, r, text = compileMove(t, setup, "unfinished")
	if !r.CompilationComplete || r.SyntaxErrors != 0 || strings.Contains(text.en, "unfinished") || !strings.Contains(text.en, "001: FinishTurn()") {
		t.Fatalf("%+v %q", r, text.en)
	}
}

// Compile_Moves keeps earlier writes. Stop before unsupported Eval rather
// than fabricating a warning, a successful end marker or a final cost.
func TestPartialCompilation(t *testing.T) {
	_, r, text := compileMove(t, `INSERT INTO tdta_report(id_report,fi_game,fi_player_position,dl_module_day,fi_report_type,dm_text) VALUES(81,9,42,5,2,'existing');`, "SD(1)\rEscape(9)\rSD(3)\rFinishTurn()")
	if r.CompilationComplete || r.CompilationReportID != 81 || r.UnresolvedLine != 2 || r.SyntaxErrors != 0 || r.OrderCount != 0.25 || !strings.HasPrefix(text.en, "existing000:") || !strings.HasPrefix(text.de, "000:") || strings.Contains(text.en, "FinishTurn") {
		t.Fatalf("%+v %+v", r, text)
	}
}
