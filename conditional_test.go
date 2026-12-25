// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"strings"
	"testing"
)

// Synthetic tfix_order mappings, including nonstandard IF/THEN spellings.
const conditionalSetup = `INSERT INTO tfix_order(id_order_code,ds_order_name,ds_order_name_german,ds_basic_routine,dd_line_cost) VALUES
	('IF','Provided','Falls',NULL,0),('THEN','Do','Dann',NULL,0),
	('ORSU','Succeeded','Erfolg','myr_ORder_SUccessful',0.25),('SU','Urgent','Eilig','myr_Set_Urgency',0.5);`

// Compile_Line 1139-1153 repeats the entire condition once, not once per
// tag. Get_Order_from_Tag accepts a trailing colon on the referenced label.
func TestCompoundTagCondition(t *testing.T) {
	db, r, text := compileMove(t, conditionalSetup, "a: Account(42)\rProvided Not ORSU(a:) And ORSU(b) Or ORSU(9) Do Account(7)\rb: Account(8)\rFinishTurn()")
	if !r.CompilationComplete || r.OrderCount != 4.5 || r.SyntaxErrors != 0 || !strings.Contains(text.en, "OK; no. of orders=1.75\r\n2nd compilation pass done.") {
		t.Fatalf("%+v %q", r, text.en)
	}
	var eval string
	err := db.QueryRow(`SELECT ds_condition_line FROM tdta_order_to_be_executed WHERE dl_compilation_report_line_number=2 AND db_compile_on_2nd_pass=0 AND dd_line_cost=2.5`).Scan(&eval)
	if err != nil || eval != "Not myr_ORder_SUccessful(1) And myr_ORder_SUccessful(3) Or myr_ORder_SUccessful(9)" {
		t.Fatalf("%q %v", eval, err)
	}
}

// Source-derived: Get_Conditional, Get_Tag_Label, Compile_Line 1119-1273,
// myr_ORder_SUccessful and Compile_Line_2nd_Pass. A tagged condition costs
// two evaluations in the first pass but only one in the second report.
func TestConditionalTagPasses(t *testing.T) {
	db, r, text := compileMove(t, conditionalSetup+`
	INSERT INTO tdta_order_to_be_executed(id_order_to_be_executed,fi_position,db_compile_on_2nd_pass) VALUES(70,99,1);
	CREATE TABLE queued(n INTEGER,cond TEXT,pending INTEGER);
	CREATE TRIGGER save_queue AFTER INSERT ON tdta_order_to_be_executed BEGIN
	INSERT INTO queued VALUES(NEW.dl_compilation_report_line_number,NEW.ds_condition_line,NEW.db_compile_on_2nd_pass); END;`,
		"outer: fAlLs Erfolg(later,False) Do ignored: Account(42)\rProvided ORSU(OUTER) dann later: Position(,,1,4,7)\rlater: Account(12)\rFinishTurn()")
	if !r.CompilationComplete || r.SyntaxErrors != 0 || r.OrderCount != 4 {
		t.Fatalf("%+v %q", r, text.en)
	}
	var n int
	err := db.QueryRow(`SELECT count(*) FROM queued WHERE (n=1 AND pending=1 AND cond='myr_ORder_SUccessful(''later'',False)') OR (n=2 AND pending=0 AND cond='myr_ORder_SUccessful(71)')`).Scan(&n)
	if err != nil || n != 2 {
		t.Fatalf("first pass %d %v", n, err)
	}
	var condition, en, de string
	var pending bool
	var cost float64
	err = db.QueryRow(`SELECT ds_condition_line,ds_presentation_line,ds_presentation_line_german,db_compile_on_2nd_pass,dd_line_cost FROM tdta_order_to_be_executed WHERE id_order_to_be_executed=71`).Scan(&condition, &en, &de, &pending, &cost)
	if err != nil || pending || cost != 1.5 || condition != "myr_ORder_SUccessful(72,False)" || en != `If Succeeded("later",False) then Account(42)` || de != `Wenn Erfolg("later",False) dann Konto(42)` {
		t.Fatalf("%q %q %q %t %g %v", condition, en, de, pending, cost, err)
	}
	for _, s := range []string{"OK; waiting for 2nd pass; tag recorded (outer)", "OK; no. of orders=1.50; tag recorded (later)", "duplicate tag found - not recorded\r\n\r\nStarting 2nd compilation pass:\r\n001: (see line in 1st pass)", "OK; no. of orders=1.25\r\n2nd compilation pass done.\r\n\r\n004: FinishTurn()"} {
		if !strings.Contains(text.en, s) {
			t.Errorf("missing %q in %q", s, text.en)
		}
	}
	if !strings.Contains(text.de, "Beginne 2. Kompilierungsdurchlauf:\r\n001: (siehe Zeile im 1. Durchlauf)") || !strings.Contains(text.de, "OK; Befehlsanzahl=1,25\r\n2. Kompilierungsdurchlauf beendet.") {
		t.Errorf("German report %q", text.de)
	}
}

// Compile_Line_2nd_Pass 1421-1437 subtracts the recomputed cost, deletes,
// then reads a deleted dynaset field. DAO documents error 3021 for that read:
// https://learn.microsoft.com/office/vba/access/concepts/data-access-objects/delete-a-record-from-a-dao-recordset
func TestMissingTagDeletesBeforeReport(t *testing.T) {
	db, r, text := compileMove(t, conditionalSetup, "Provided ORSU(absent) Do Account(42)\rProvided ORSU(next) Do Account(12)\rnext: Account(8)\rFinishTurn()")
	if !r.CompilationComplete || r.SyntaxErrors != 1 || r.OrderCount != 2.75 || r.SyntaxErrorCost != 0.1 {
		t.Fatalf("%+v", r)
	}
	var ids, log string
	err := db.QueryRow(`SELECT group_concat(id_order_to_be_executed ORDER BY id_order_to_be_executed) FROM tdta_order_to_be_executed WHERE db_compile_on_2nd_pass=0`).Scan(&ids)
	if err != nil || ids != "2,3" {
		t.Fatalf("queue %s %v", ids, err)
	}
	err = db.QueryRow(`SELECT group_concat(dl_error_code||':'||ds_entry_text,'|' ORDER BY id_simulation_log_entry) FROM tdta_simulation_log WHERE db_error<>0`).Scan(&log)
	if err != nil || log != "0:Line 001 by position #42 contains a syntax error (discovered in 2nd compilation pass).|3021:No current record." {
		t.Fatalf("%q %v", log, err)
	}
	if strings.Contains(text.en, "001: (see") || !strings.Contains(text.en, "002: (see") || !strings.Contains(text.en, "Errors 1: 0.10 + 2.75 = 2.85") {
		t.Fatalf("%q", text.en)
	}
}

// Compile_Line evaluates the body first, restores the conditional date,
// and restores the count on failure, but not the body's default-date change.
func TestConditionalStateAndFailures(t *testing.T) {
	db, r, text := compileMove(t, conditionalSetup+`INSERT INTO tfix_watchdog_word VALUES('myr_ESCape',1);`,
		"Provided Bogus() Do SD(2)\rProvided SD(8) Do Position()\rProvided SU(False) Do Position()\rProvided ORSU(0) Do Account(12)\rProvided Escape(1) Do Account(42)\rProvided Bogus() Do Account(0)\rFinishTurn()")
	if !r.CompilationComplete || r.SyntaxErrors != 4 || r.OrderCount != 1.75 {
		t.Fatalf("%+v %q", r, text.en)
	}
	var states string
	err := db.QueryRow(`SELECT group_concat(dl_module_day||':'||db_default_urgency||':'||ds_condition_line,'|' ORDER BY id_order_to_be_executed) FROM tdta_order_to_be_executed`).Scan(&states)
	if err != nil || states != "7:1:myr_Set_Date(8)|7:0:myr_Set_Urgency(False)" {
		t.Fatalf("%q %v", states, err)
	}
	if strings.Count(text.en, "Line was not compiled because of") != 3 || !strings.Contains(text.en, "syntax error in order line conditional: Unknown Bogus\r\n001: If Bogus() then Set_Date(2)") || !strings.Contains(text.de, "Syntaxfehler in Bedingung für Befehlszeile: verbotener Befehlsaufruf") || !strings.Contains(text.en, "006: Account(0)") {
		t.Fatalf("%+v", text)
	}
}

// Compile_Moves selects by position alone. Compile_Line_2nd_Pass assigns
// Null to a String before Eval; a failed Eval instead takes the early exit.
func TestPreexistingSecondPass(t *testing.T) {
	db, r, text := compileMove(t, conditionalSetup+`INSERT INTO tdta_order_to_be_executed(fi_game,fi_position,db_compile_on_2nd_pass,dl_compilation_report_line_number,ds_order_line,ds_condition_line) VALUES
	(8,42,1,91,'myr_SET_Account_parameter(42)',NULL),(8,42,1,92,'myr_SET_Account_parameter(0)',''),
	(8,42,1,93,'myr_SET_Account_parameter(42)',''),(7,43,1,94,'unsupported()',NULL);`, "FinishTurn()")
	if !r.CompilationComplete || r.SyntaxErrors != 0 || r.OrderCount != 1 || !strings.Contains(text.en, "093: (see line in 1st pass)") {
		t.Fatalf("%+v %q", r, text.en)
	}
	var log, flags string
	err := db.QueryRow(`SELECT group_concat(dl_error_code||':'||ds_entry_text,'|' ORDER BY dl_error_code) FROM tdta_simulation_log WHERE db_error<>0`).Scan(&log)
	if err != nil || log != "0:Unnecessary 2nd compilation pass made|94:Invalid use of Null" {
		t.Fatalf("%q %v", log, err)
	}
	err = db.QueryRow(`SELECT group_concat(db_compile_on_2nd_pass ORDER BY dl_compilation_report_line_number) FROM tdta_order_to_be_executed`).Scan(&flags)
	if err != nil || flags != "1,1,0,1" {
		t.Fatalf("%q %v", flags, err)
	}
}
