// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"testing"
	"time"
)

// Synthetic orders and numbered templates. Expectations are derived from
// the February VBA, not an Access capture.
const retrySetup = conditionalSetup + `
	INSERT INTO tfix_order(id_order_code,ds_order_name,ds_order_name_german,ds_basic_routine,dd_line_cost,db_date_parameter,db_retry_parameter,db_repeat_parameter,db_executor_parameter)
	VALUES('SETP','Position','Stelle','myr_SET_Position_parameter',1,1,1,1,0),('SETA','Account','Konto','myr_SET_Account_parameter',1,0,0,0,0);
	INSERT INTO tfix_report_type VALUES(3,1);
	INSERT INTO tkey_text(id_text,dm_text,dm_text_german) VALUES(9865,'retries','Versuche'),(9880,'<#2> <#3>: <#4>.','<#4> <#2> (<#3>).');`

const positionSetup = retrySetup + `
	INSERT INTO tkey_text(id_text,dm_text,dm_text_german) VALUES
	(9856,'<#2>/<#3>/<#4>','<#2>/<#3>/<#4>'),(9857,'bad <#2>','falsch <#2>'),
	(9859,'sub <#1>=<#2>','Vertretung <#1>=<#2>'),(9860,'send <#1>','senden <#1>'),
	(9861,'receive <#1>','Empfang <#1>'),(9862,'format','Format'),
	(9864,'language <#1 off,"on, yes">','Sprache <#1 aus,ein>'),(9866,'urgent <#1>','eilig <#1>'),
	(9867,'map','Karte'),(9878,'sort <#1>','Sortierung <#1>'),
	(9879,'A<#1>:<#2><#3>.','a<#1>:<#2><#3>.'),(9881,'B<#1>:<#2><#3>.','b<#1>:<#2><#3>.');
	UPDATE tkey_text SET dm_text='<#2> <#3>: <#4><#5>.',dm_text_german='<#2> <#3>: <#4><#5>.' WHERE id_text=9880;`

// Set_Parameter_Status, SETP_Param_Text, Random_Select and Set_Parameter_Finalize.
// Seed 100 draws B,B,B,A after split and shuffle, even on invalid input.
func TestPositionSwitches(t *testing.T) {
	e, opts := billingGame(t, positionSetup, "StartTurn(7,42,Max,13,other)\rPosition(0,4,2,6,-0.25,6,True,20,False,8,wrong)\rFinishTurn()")
	r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err != nil || r.Warning != "" {
		t.Fatalf("%+v: %v", r, err)
	}
	var ok bool
	var en, de string
	err = e.DB.QueryRow(`SELECT db_alternative_language<>0 AND db_sort_objects_by_id=0 AND db_default_order_urgency=0
		AND fi_order_execution_status=6 AND dl_retries_left=4 AND dl_repeats_left=1,dm_text,dm_text_german
		FROM tdta_order_to_be_executed JOIN tdta_report ON id_report=fi_execution_report JOIN tkey_Mystic_Realms_position ON id_position=fi_player_position`).Scan(&ok, &en, &de)
	if err != nil || !ok || en != "B2:language on, yes. B0:language on, yes. B3:sort 1. A0:urgent 2bad wrong." || de != "B2:Sprache ein. B0:Sprache ein. B3:Sortierung 1. A0:eilig 2falsch wrong." {
		t.Fatalf("%t %q %q: %v", ok, en, de, err)
	}
	if next := int(e.Rnd() * (1 << 24)); next != 897177 {
		t.Fatalf("next draw %d", next)
	}
}

// SETP_Param_Text looks up the label before drawing for the main template.
// A stop in the second lookup keeps the edit and consumes the draw.
func TestPositionTemplateStop(t *testing.T) {
	e, opts := billingGame(t, positionSetup+`DELETE FROM tkey_text WHERE id_text=9881;`, "StartTurn(7,42,Max,13,other)\rPosition(0,0,0,8,True,7,5)\rFinishTurn()")
	opts.StopOnErrors = true
	r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err != nil || r.Warning != "Unknown text #9881" {
		t.Fatalf("%+v: %v", r, err)
	}
	var ok bool
	err = e.DB.QueryRow(`SELECT db_default_order_urgency<>0 AND dl_default_retries=3 AND fi_order_execution_status=0
		AND (SELECT dl_times_used FROM tkey_text WHERE id_text=9866)=1
		FROM tdta_order_to_be_executed JOIN tkey_Mystic_Realms_position ON id_position=fi_position`).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("partial settings %t: %v", ok, err)
	}
	if next := int(e.Rnd() * (1 << 24)); next != 11883562 {
		t.Fatalf("next draw %d", next)
	}
}

// SETP_Param_Data_Integrity_Special validates the substitute against maps.
// A compression extension match replaces the error argument, not the flag.
func TestPositionLookups(t *testing.T) {
	e, opts := billingGame(t, positionSetup+`
		INSERT INTO tkey_map(id_map,fi_game,ds_map_name,ds_map_name_german) VALUES(22,8,'Coast','Küste'),(23,8,'Land','Land');
		INSERT INTO tfix_mailing_mode VALUES(2,'Letter','Brief'),(3,'File','Datei');
		INSERT INTO tfix_compression_format VALUES(1,'Plain','Klar','txt'),(2,'Archive','Archiv','zip');`,
		"StartTurn(7,42,Max,13,other)\rPosition(0,0,1,1,23,9,K\xfcs,2,bri,3,2)\rPosition(0,0,1,4,zip)\rFinishTurn()")
	r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err != nil || r.Warning != "" || !r.MoveRecorded {
		t.Fatalf("%+v: %v", r, err)
	}
	var ok bool
	var states, en, de string
	err = e.DB.QueryRow(`SELECT fi_Urlaubsvertretung=23 AND fi_default_map=22 AND fi_send_report_mode=2 AND fi_receive_move_mode=2 AND fi_compression_format=1,
		group_concat(fi_order_execution_status ORDER BY id_order_to_be_executed),group_concat(dm_text,'|' ORDER BY id_order_to_be_executed),group_concat(dm_text_german,'|' ORDER BY id_order_to_be_executed)
		FROM tdta_order_to_be_executed JOIN tdta_report ON id_report=fi_execution_report JOIN tkey_Mystic_Realms_position ON id_position=fi_player_position`).Scan(&ok, &states, &en, &de)
	if err != nil || !ok || states != "7,5" || en != "B2:sub 3=23. map 2: Coast. B2:send Letter. B2:receive Letter.|format 0: Plaincompression_format/2/'2'." || de != "B2:Vertretung 3=23. Karte 2: Küste. B2:senden Brief. B2:Empfang Brief.|Format 0: KlarKompressionsverfahren/2/'2'." {
		t.Fatalf("%t %q %q %q: %v", ok, states, en, de, err)
	}
}

// Execute_Single_Set_Of_Orders, myr_ORder_SUccessful, SETP_Param_Text and
// Execute_Single_Order. The second condition reads the first saved result.
func TestExecutePositionMove(t *testing.T) {
	e, opts := billingGame(t, retrySetup, "StartTurn(7,42,Max,13,other)\rfirst: Position(0,4,2,7,4.5,7,4)\rProvided ORSU(first) Do Position(0,2,0,7,9)\rFinishTurn()")
	r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err != nil || r.Warning != "" || !r.MoveRecorded {
		t.Fatalf("%+v: %v", r, err)
	}
	var retries, uses int
	var results, en, de string
	err = e.DB.QueryRow(`SELECT (SELECT dl_default_retries FROM tkey_Mystic_Realms_position WHERE id_position=42),
		(SELECT sum(dl_times_used) FROM tkey_text WHERE id_text IN (9865,9880)),
		group_concat(fi_order_execution_status||':'||dl_retries_left||':'||dl_repeats_left ORDER BY id_order_to_be_executed),
		group_concat(dm_text,'|' ORDER BY id_order_to_be_executed),group_concat(dm_text_german,'|' ORDER BY id_order_to_be_executed)
		FROM tdta_order_to_be_executed o JOIN tdta_report r ON r.id_report=o.fi_execution_report
		WHERE r.fi_game=7 AND r.fi_player_position=42 AND r.fi_report_type=3 AND r.dl_module_day=5 AND r.db_public=0 AND r.db_non_proportional_font<>0`).Scan(&retries, &uses, &results, &en, &de)
	if err != nil || retries != 9 || uses != 6 || results != "7:4:1,7:2:0" || en != "retries 2: 4. retries 0: 4.|retries 2: 9." || de != "4 Versuche (2). 4 Versuche (0).|9 Versuche (2)." {
		t.Fatalf("retries %d uses %d results %q reports %q %q: %v", retries, uses, results, en, de, err)
	}
	// One split draw, two executing rounds, one empty round per half.
	if next := int(e.Rnd() * (1 << 24)); next != 2921460 {
		t.Fatalf("next draw %d", next)
	}
}

// Get_Current_Orders_Report links before Set_Parameter_RS_Update. Get_Text
// can stop after updating the position but before saving the result.
func TestStopDuringPositionReport(t *testing.T) {
	e, opts := billingGame(t, retrySetup+`DELETE FROM tkey_text WHERE id_text=9880;`, "StartTurn(7,42,Max,13,other)\rPosition(0,0,2,7,8)\rFinishTurn()")
	opts.StopOnErrors = true
	r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err != nil || r.Warning != "Unknown text #9880" {
		t.Fatalf("%+v: %v", r, err)
	}
	var ok bool
	err = e.DB.QueryRow(`SELECT dl_default_retries=8 AND dl_repeats_left=2 AND fi_order_execution_status=0 AND dm_text IS NULL AND dm_text_german IS NULL
		FROM tdta_order_to_be_executed JOIN tdta_report ON id_report=fi_execution_report JOIN tkey_Mystic_Realms_position ON id_position=fi_player_position`).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("partial execution %t: %v", ok, err)
	}
}

// Requery_Orders_To_Be_Executed drops the finished first order when
// linking the second. Its old absolute mark now skips the third order.
func TestSerialReportRequery(t *testing.T) {
	e, opts := billingGame(t, retrySetup, "StartTurn(7,42,Max,13,other)\rPosition(0,0,0,7,5)\rPosition(0,0,0,7,6)\rPosition(0,0,0,7,7)\rFinishTurn()")
	r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err != nil || r.Warning != "" {
		t.Fatalf("%+v: %v", r, err)
	}
	var states string
	err = e.DB.QueryRow(`SELECT group_concat(fi_order_execution_status ORDER BY id_order_to_be_executed) FROM tdta_order_to_be_executed`).Scan(&states)
	if err != nil || states != "7,7,0" {
		t.Fatalf("states %q: %v", states, err)
	}
}

// myr_SET_Account_parameter ReDims 0 To -1 after consuming the position.
// Execute_Single_Order warns again before persisting the system error.
func TestAccountWithoutParameters(t *testing.T) {
	e, opts := billingGame(t, retrySetup, "StartTurn(7,42,Max,13,other)\rAccount(42)\rFinishTurn()")
	r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err != nil || r.Warning != "myr_SET_Account_parameter(42) was not linked to a report. Maybe report #1 should be used here?" {
		t.Fatalf("%+v: %v", r, err)
	}
	var ok bool
	err = e.DB.QueryRow(`SELECT fi_order_execution_status=1 AND fi_execution_report=0 AND
		(SELECT group_concat(dl_error_code ORDER BY id_simulation_log_entry) FROM tdta_simulation_log WHERE db_error<>0)='9,0' FROM tdta_order_to_be_executed`).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("account failure %t: %v", ok, err)
	}
}

// Is_Orders_Conditional_OK, myr_ORder_SUccessful, myr_Set_Date and
// myr_Set_Urgency. ORSU reads other games, evaluates both sides and
// includes half success by default. A reused report gets only one CRLF.
func TestExecutionConditions(t *testing.T) {
	e, opts := billingGame(t, retrySetup+`
		INSERT INTO tdta_report(id_report,dm_text,dm_text_german) VALUES(50,'old','alt'||char(13,10));
		INSERT INTO tdta_order_to_be_executed(fi_game,fi_position,fi_order,dl_module_day,fi_order_execution_status,ds_condition_line,ds_order_line,di_first_runtime_param_index,fi_execution_report,dl_retries_left,dd_no_of_preparation_days) VALUES
		(8,42,'SETP',1,6,NULL,NULL,0,0,0,0),
		(7,42,'SETP',5,0,'myr_Set_Date(0)',NULL,0,0,0,0),
		(7,42,'SETP',5,0,'myr_Set_Urgency(True)',NULL,0,0,0,0),
		(7,42,'SETP',5,0,'myr_ORder_SUccessful(1,False)',NULL,0,0,0,0),
		(7,42,'SETP',5,0,'myr_ORder_SUccessful(1,Null) Or myr_ORder_SUccessful(99) And Not myr_ORder_SUccessful(1) Xor myr_ORder_SUccessful(1,0)','myr_SET_Position_parameter(7)',0,50,2,3);`, "StartTurn(7,42,Max,13,other)\rFinishTurn()")
	r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err != nil || r.Warning != "Unknown order #99 given" {
		t.Fatalf("%+v: %v", r, err)
	}
	var en, de string
	var ok bool
	err = e.DB.QueryRow(`SELECT fi_order_execution_status=2 AND dl_retries_left=1 AND dd_no_of_preparation_days=0,dm_text,dm_text_german
		FROM tdta_order_to_be_executed JOIN tdta_report ON id_report=fi_execution_report WHERE id_order_to_be_executed=5`).Scan(&ok, &en, &de)
	if err != nil || !ok || en != "old\r\nWrong number or arguments given." || de != "alt\r\nFalsche Anzahl von Parametern gegeben." {
		t.Fatalf("%t %q %q: %v", ok, en, de, err)
	}
}

// Set_Account_Parameter (816-850), myr_SET_Account_parameter (7844-7854)
// and Execute_Single_Order (186-192). The failed backup or timestamp
// leaves the linked report blank. Only a resumed call converts 0 to 1.
func TestAccountFailures(t *testing.T) {
	const setup = positionSetup + `
		INSERT INTO tfix_Laender(id_land,ds_land_name,ds_land_name_german) VALUES(4,'Germany','Deutschland');
		INSERT INTO tkey_text(id_text,dm_text,dm_text_german) VALUES(9903,'<#1> <#2>','<#2> <#1>'),
		(9910,'country','Land'),(9902,'<#2> <#4> <#5>','<#5> <#4> <#2>');`
	for _, tc := range []struct {
		name, pairs, codes, uses string
		stop                     bool
	}{
		{"stop before edit", "1,False,8,99", "3265", "", true},
		{"address after invalid switch", "1,wrong,7,Berlin", "3265,0", "9857,9903", false},
		{"country prefix", "8,Deu", "3265,0", "", false},
		{"parameter exceeds CInt", "32768,1", "6,0", "", false},
		{"timestamp without edit", "8,99,1,wrong", "3020,0", "9856,9857,9902,9903,9910", false},
		{"missing date country", `2,"03/04/2008"`, "3021,0", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, opts := billingGame(t, setup, "StartTurn(7,42,Max,13,other)\rAccount(42,"+tc.pairs+")\rFinishTurn()")
			opts.StopOnErrors = tc.stop
			r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
			if err != nil || !r.MoveRecorded {
				t.Fatalf("%+v: %v", r, err)
			}
			var codes, uses, line string
			var ok bool
			err = e.DB.QueryRow(`SELECT ds_order_line, fi_order_execution_status=? AND dm_text IS NULL AND dm_text_german IS NULL
				AND db_immer_Urlaubsvertretung_zulassen<>0 AND fi_Land=0 AND dt_Urlaubsbeginn IS NULL,
				(SELECT group_concat(dl_error_code ORDER BY id_simulation_log_entry) FROM tdta_simulation_log WHERE db_error<>0),
				(SELECT coalesce(group_concat(id_text ORDER BY id_text),'') FROM tkey_text WHERE id_text>=9856 AND dl_times_used=1)
				FROM tdta_order_to_be_executed JOIN tdta_report ON id_report=fi_execution_report
				JOIN tkey_Mystic_Realms_position ON id_position=fi_player_position JOIN qsel_Spielteilnehmer ON id_Spielteilnehmer=fi_Spielteilnehmer`, !tc.stop).Scan(&line, &ok, &codes, &uses)
			want := line + " returned a value of 0"
			if tc.stop {
				want = "Item not found in this collection."
			}
			if err != nil || !ok || codes != tc.codes || uses != tc.uses || r.Warning != want {
				t.Fatalf("state %t codes %q uses %q warning %q: %v", ok, codes, uses, r.Warning, err)
			}
			if tc.codes == "3020,0" {
				// Seed 100: split, three shuffles and one country template.
				if next := int(e.Rnd() * (1 << 24)); next != 2921460 {
					t.Fatalf("next draw %d", next)
				}
			}
		})
	}
}

// Execute_Parallel_Orders handles an empty executor before any condition.
// Unlike the missing-location branch, even a repeat consumes a retry.
func TestEmptyExecutor(t *testing.T) {
	e, opts := billingGame(t, retrySetup+`UPDATE tfix_order SET db_executor_parameter=1 WHERE id_order_code='SETA';
		INSERT INTO tdta_order_to_be_executed(fi_game,fi_position,fi_order,dl_module_day,fi_order_execution_status,ds_condition_line,ds_order_line,dl_retries_left,dl_repeats_left)
		VALUES(7,42,'SETA',5,7,'unsupported()','myr_SET_Account_parameter(42)',2,3);`, "StartTurn(7,42,Max,13,other)\rFinishTurn()")
	r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err != nil || r.Warning != "" {
		t.Fatalf("%+v: %v", r, err)
	}
	var ok bool
	err = e.DB.QueryRow(`SELECT fi_order_execution_status=2 AND dl_retries_left=1 AND dl_repeats_left=3 AND fi_execution_report=0
		AND EXISTS(SELECT 1 FROM tdta_simulation_log WHERE ds_entry_text LIKE '%Could not determine executor for order #1.%') FROM tdta_order_to_be_executed`).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("empty executor %t: %v", ok, err)
	}
}
