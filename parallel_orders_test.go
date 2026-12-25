// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"testing"
	"time"
)

// Synthetic cached executors. Location_Of uses the separated soul, a
// group's parent before its own map, and the building's estate.
const parallelSetup = retrySetup + `
	UPDATE tfix_order SET db_executor_parameter=1 WHERE id_order_code='SETP';
	INSERT INTO tkey_character(id_character,fi_body_map,db_separated_soul,fi_soul_map,fi_soul_x_coord,fi_soul_y_coord) VALUES(9,5,1,3,12,7);
	INSERT INTO tkey_group(id_group,fi_parent_group,fi_map,fi_x_coord,fi_y_coord) VALUES(11,12,2,9,8),(12,0,3,12,7);
	INSERT INTO tkey_soldier_unit(id_soldier_unit,fi_group) VALUES(13,11);
	INSERT INTO tkey_estate(id_estate,fi_map,fi_x_coord,fi_y_coord) VALUES(15,3,12,7);
	INSERT INTO tkey_building(id_building,fi_estate) VALUES(16,15);
	INSERT INTO tkey_dungeon(id_dungeon,fi_building) VALUES(17,16);
	INSERT INTO tdta_order_to_be_executed(fi_game,fi_position,fi_order,dl_module_day,fi_executing_game_object_type,dl_executing_game_object_id,di_first_runtime_param_index,ds_order_line,ds_condition_line) VALUES
	(7,42,'SETP',5,6,9,0,'myr_SET_Position_parameter(7,8)','myr_ORder_SUccessful(2)'),
	(7,42,'SETP',3,25,13,0,'myr_SET_Position_parameter(7,5)',NULL),
	(7,42,'SETP',5,8,17,0,'myr_SET_Position_parameter(7,9)',NULL);`

// Execute_Parallel_Orders_Main (676-701) runs only turn 2, but still
// draws a split. Requery by process retains even completed orders.
func TestParallelArea(t *testing.T) {
	e, opts := billingGame(t, parallelSetup, "StartTurn(7,42,Max,13,other)\rFinishTurn()")
	r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err != nil || r.Warning != "" {
		t.Fatalf("%+v: %v", r, err)
	}
	var ok bool
	var reports string
	err = e.DB.QueryRow(`SELECT count(*)=3 AND count(DISTINCT fi_simulation_process)=1 AND min(fi_order_execution_status)=7
		AND min(db_being_executed)<>0 AND min(db_finished)<>0 AND (SELECT fi_simulation_status FROM tkey_Mystic_Realms_game WHERE id_game=7)=1
		AND (SELECT dl_default_retries FROM tkey_Mystic_Realms_position WHERE id_position=42)=9,
		group_concat(dm_text,'|' ORDER BY id_report) FROM tdta_order_to_be_executed JOIN tdta_simulation_process ON id_simulation_process=fi_simulation_process
		JOIN tdta_report ON id_report=fi_execution_report`).Scan(&ok, &reports)
	if err != nil || !ok || reports != "retries 2: 5.|retries 2: 8.|retries 2: 9." {
		t.Fatalf("state %t reports %q: %v", ok, reports, err)
	}
	if draw := int(e.Rnd() * (1 << 24)); draw != 2921460 { // seed 100, one split and four shuffles
		t.Fatalf("next draw %d", draw)
	}
}

// Execute_Parallel_Orders_Main claims before dispatch. A Stop inside
// Get_Text precedes both the finished flag and the return to status 1.
func TestParallelStop(t *testing.T) {
	e, opts := billingGame(t, parallelSetup+`DELETE FROM tkey_text WHERE id_text=9880;`, "StartTurn(7,42,Max,13,other)\rFinishTurn()")
	opts.StopOnErrors = true
	r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err != nil || r.Warning != "Unknown text #9880" {
		t.Fatalf("%+v: %v", r, err)
	}
	var ok bool
	err = e.DB.QueryRow(`SELECT db_being_executed<>0 AND db_finished=0 AND fi_simulation_status=2
		AND dl_default_retries=5 AND fi_execution_report>0 AND fi_order_execution_status=0
		FROM tdta_order_to_be_executed JOIN tdta_simulation_process ON id_simulation_process=fi_simulation_process
		JOIN tkey_Mystic_Realms_game ON id_game=tdta_order_to_be_executed.fi_game JOIN tkey_Mystic_Realms_position ON id_position=fi_position
		WHERE id_order_to_be_executed=2`).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("stopped process %t: %v", ok, err)
	}
}

// Execute_Parallel_Orders groups on all three IDs. Ascending process ID
// is the approved variance (#1), not an observed Access claim order.
const threeAreas = parallelSetup + `UPDATE tkey_estate SET fi_y_coord=6; UPDATE tkey_character SET fi_soul_x_coord=13;`

func TestParallelAssignments(t *testing.T) {
	e, opts := billingGame(t, threeAreas, "StartTurn(7,42,Max,13,other)\rFinishTurn()")
	r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err != nil || r.Warning != "" {
		t.Fatalf("%+v: %v", r, err)
	}
	var ok bool
	err = e.DB.QueryRow(`SELECT group_concat(fi_simulation_process ORDER BY id_order_to_be_executed)='2,1,3'
		AND group_concat(fi_simulation_process ORDER BY fi_execution_report)='1,2,3' AND min(fi_order_execution_status)=7
		AND (SELECT fi_simulation_status FROM tkey_Mystic_Realms_game WHERE id_game=7)=1
		AND (SELECT count(*) FROM tdta_simulation_process WHERE db_being_executed<>0 AND db_finished<>0)=3 FROM tdta_order_to_be_executed`).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("assignments %t: %v", ok, err)
	}
	if draw := int(e.Rnd() * (1 << 24)); draw != 12071160 { // seed 100, three splits and six shuffles
		t.Fatalf("next draw %d", draw)
	}
}

// Execute_Parallel_Orders_Main claims one process at a time. Stop in
// the second process leaves the third assigned but unclaimed.
func TestParallelStopBetweenAreas(t *testing.T) {
	e, opts := billingGame(t, threeAreas+`UPDATE tdta_order_to_be_executed SET ds_order_line='myr_SET_Position_parameter(8,True)' WHERE id_order_to_be_executed=1;`, "StartTurn(7,42,Max,13,other)\rFinishTurn()")
	opts.StopOnErrors = true
	r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err != nil || r.Warning != "Unknown text #9866" {
		t.Fatalf("%+v: %v", r, err)
	}
	var states string
	err = e.DB.QueryRow(`SELECT group_concat(db_being_executed||db_finished||':'||fi_order_execution_status ORDER BY id_simulation_process)
		FROM tdta_simulation_process JOIN tdta_order_to_be_executed ON fi_simulation_process=id_simulation_process`).Scan(&states)
	if err != nil || states != "11:7,10:0,00:0" {
		t.Fatalf("processes %q: %v", states, err)
	}
}

// Execute_Parallel_Orders (823-843) separates absent locations from
// improper cached types and map/plane objects. No Eval on these paths.
func TestParallelMissingLocation(t *testing.T) {
	e, opts := billingGame(t, retrySetup+`UPDATE tfix_order SET db_executor_parameter=1 WHERE id_order_code='SETP';
		INSERT INTO tdta_order_to_be_executed(fi_game,fi_position,fi_order,dl_module_day,fi_executing_game_object_type,dl_executing_game_object_id,
		fi_order_execution_status,dl_retries_left,dl_repeats_left,ds_order_line) VALUES
		(7,42,'SETP',5,6,99,0,3,5,'new'),(7,42,'SETP',5,12,99,2,3,5,'retry'),(7,42,'SETP',5,25,99,6,3,5,'repeat'),
		(7,42,'SETP',5,40,99,0,3,5,'bad'),(7,42,'SETP',5,15,99,4,3,5,'map');`, "StartTurn(7,42,Max,13,other)\rFinishTurn()")
	r, err := e.MasterProcess(7, 1, opts, time.Unix(400, 0))
	if err != nil || r.Warning != "Parallel order #5(map) cannot be assigned to an area." {
		t.Fatalf("%+v: %v", r, err)
	}
	var states, warnings string
	err = e.DB.QueryRow(`SELECT group_concat(fi_order_execution_status||dl_retries_left||dl_repeats_left ORDER BY id_order_to_be_executed),
		(SELECT group_concat(ds_entry_text,'|' ORDER BY id_simulation_log_entry) FROM tdta_simulation_log WHERE db_error<>0)
		FROM tdta_order_to_be_executed WHERE fi_simulation_process=0`).Scan(&states, &warnings)
	if err != nil || states != "235,225,234,035,435" || warnings != "Order #4(bad) has no valid executing GOB|"+r.Warning {
		t.Fatalf("states %q warnings %q: %v", states, warnings, err)
	}
}
