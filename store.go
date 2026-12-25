package gae

import (
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

// OpenStore opens or creates the GAE SQLite database. The caller closes it.
func OpenStore(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	// Keep a single connection, including for private :memory: databases.
	db.SetMaxOpenConns(1)
	if err := initializeStore(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize SQLite store: %w", err)
	}
	return db, nil
}

func initializeStore(db *sql.DB) error {
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version == 19 {
		return nil
	}
	if version < 0 || version > 19 {
		return fmt.Errorf("unsupported schema version %d", version)
	}
	// Version zero includes the original two-column game table.
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if version == 0 {
		_, err = tx.Exec(`CREATE TABLE IF NOT EXISTS tkey_Mystic_Realms_game (
		id_game INTEGER PRIMARY KEY,
		fi_simulation_status INTEGER DEFAULT 0
	) STRICT;
	ALTER TABLE tkey_Mystic_Realms_game ADD COLUMN dl_current_module_date INTEGER DEFAULT 0;
	ALTER TABLE tkey_Mystic_Realms_game ADD COLUMN db_current_module_date_updated INTEGER DEFAULT 0;
	ALTER TABLE tkey_Mystic_Realms_game ADD COLUMN ds_gamemaster_email TEXT;
	CREATE TABLE tdta_gamemaster_task (
		id_gamemaster_task INTEGER PRIMARY KEY,
		fi_game INTEGER,
		db_task_completed INTEGER NOT NULL
	) STRICT;`)
		if err != nil {
			return err
		}
	}
	if version < 2 {
		_, err = tx.Exec(`CREATE TABLE tdta_simulation_log (
		id_simulation_log_entry INTEGER PRIMARY KEY,
		fi_game INTEGER,
		dl_module_day INTEGER,
		db_error INTEGER,
		ds_entry_text TEXT,
		ds_procedure TEXT
	) STRICT;`)
		if err != nil {
			return err
		}
	}
	if version < 3 {
		if _, err := tx.Exec(`ALTER TABLE tkey_Mystic_Realms_game ADD COLUMN dl_random_seed_used INTEGER DEFAULT 0`); err != nil {
			return err
		}
	}
	if version < 4 {
		_, err = tx.Exec(`CREATE TABLE tfix_database_parameters (
		id_database_parameter INTEGER PRIMARY KEY,
		fi_scenario INTEGER,
		ds_database_name TEXT
	) STRICT;
	CREATE TABLE tkey_Mystic_Realms_scenario (
		id_scenario INTEGER PRIMARY KEY,
		ds_database_name TEXT,
		ds_original_database_name TEXT,
		ds_game_files_directory TEXT,
		dn_magic_factor REAL DEFAULT 1,
		di_magic_fluctuation_seed INTEGER NOT NULL DEFAULT 0,
		dn_magic_fluctuation_variable REAL DEFAULT 2,
		dl_scenario_starting_day INTEGER DEFAULT 1
	) STRICT;
	CREATE TABLE tfix_month (
		id_month INTEGER PRIMARY KEY,
		di_number_of_days INTEGER
	) STRICT;`)
		if err != nil {
			return err
		}
	}
	if version < 5 {
		_, err = tx.Exec(`CREATE TABLE ttmp_move_file (
		ds_move_file_name TEXT,
		dt_creation_date INTEGER,
		fi_incoming INTEGER DEFAULT 0
	) STRICT;
	CREATE TABLE ttmp_move_line (
		id_line INTEGER PRIMARY KEY AUTOINCREMENT,
		dm_line TEXT
	) STRICT;
	CREATE TABLE tfix_order (
		id_order_code TEXT PRIMARY KEY COLLATE NOCASE,
		ds_order_name TEXT,
		ds_order_name_german TEXT,
		ds_basic_routine TEXT
	) STRICT;
	`)
		if err != nil {
			return err
		}
	}
	if version < 6 {
		// Move timestamps use Unix seconds like ttmp_move_file. Holiday dates
		// use local calendar dates (YYYY-MM-DD), independent of module time.
		_, err = tx.Exec(`CREATE TABLE tfix_watchdog_word (
		id_keyword TEXT PRIMARY KEY COLLATE NOCASE CHECK(length(id_keyword)>0),
		db_prevent_execution INTEGER NOT NULL
	) STRICT;
	CREATE TABLE tkey_Adressen (
		id_Adress_Nr INTEGER PRIMARY KEY, ds_Vorname TEXT, ds_Nachname TEXT
	) STRICT;
	CREATE TABLE tkey_Spielteilnehmer (
		id_Spielteilnehmer INTEGER PRIMARY KEY, fi_Adresse INTEGER,
		ds_login_name TEXT, ds_Kodewort TEXT,
		db_immer_Urlaubsvertretung_zulassen INTEGER NOT NULL DEFAULT 0,
		dt_Urlaubsbeginn TEXT, dt_Urlaubsende TEXT
	) STRICT;
	CREATE VIEW qsel_Spielteilnehmer AS SELECT a.*, s.* FROM tkey_Adressen a
		JOIN tkey_Spielteilnehmer s ON a.id_Adress_Nr=s.fi_Adresse;
	CREATE TABLE tkey_Mystic_Realms_position (
		id_position INTEGER PRIMARY KEY, fi_Spielteilnehmer INTEGER,
		fi_Urlaubsvertretung INTEGER, dt_last_move_sendin_date INTEGER
	) STRICT;
	`)
		if err != nil {
			return err
		}
	}
	if version < 7 {
		// Jet Currency is a signed integer in ten-thousandths, including the
		// default credit limit of -30. Never round before comparing balances.
		_, err = tx.Exec(`ALTER TABLE tkey_Mystic_Realms_game ADD COLUMN dl_move_cycle INTEGER DEFAULT 15;
	ALTER TABLE tkey_Mystic_Realms_game ADD COLUMN dl_simulation_cycle INTEGER DEFAULT 3;
	ALTER TABLE tkey_Mystic_Realms_game ADD COLUMN dl_scenario_date_start INTEGER DEFAULT 1;
	ALTER TABLE tkey_Mystic_Realms_scenario ADD COLUMN dl_scenario_starting_year INTEGER DEFAULT 0;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN dl_number_of_moves_sent_in INTEGER DEFAULT 0;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN dl_last_move_game_date INTEGER DEFAULT 0;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN db_early_move_already_confirmed INTEGER DEFAULT 0;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN db_low_account_warning_sent INTEGER DEFAULT 0;
	ALTER TABLE tkey_Spielteilnehmer ADD COLUMN dc_Aktueller_Kontostand INTEGER DEFAULT 0;
	ALTER TABLE tkey_Spielteilnehmer ADD COLUMN dc_Kreditrahmen INTEGER DEFAULT -300000;
	ALTER TABLE tdta_simulation_log ADD COLUMN dl_error_code INTEGER DEFAULT 0;`)
		if err != nil {
			return err
		}
	}
	if version < 8 {
		_, err = tx.Exec(`ALTER TABLE tfix_month ADD COLUMN ds_month_name TEXT;
	ALTER TABLE tfix_month ADD COLUMN ds_month_name_german TEXT;
	ALTER TABLE tkey_Mystic_Realms_game ADD COLUMN dd_syntax_error_line_size REAL DEFAULT 0.1;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN db_alternative_language INTEGER DEFAULT 0;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN dl_default_retries INTEGER DEFAULT 3;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN db_default_order_urgency INTEGER DEFAULT 0;
	ALTER TABLE tfix_order ADD COLUMN id_order_code_german TEXT COLLATE NOCASE;
	ALTER TABLE tfix_order ADD COLUMN dd_line_cost REAL;
	ALTER TABLE tfix_order ADD COLUMN db_date_parameter INTEGER;
	ALTER TABLE tfix_order ADD COLUMN db_retry_parameter INTEGER;
	ALTER TABLE tfix_order ADD COLUMN db_repeat_parameter INTEGER;
	ALTER TABLE tfix_order ADD COLUMN db_executor_parameter INTEGER;
	CREATE TABLE tfix_order_synonym(id_order_synonym TEXT PRIMARY KEY COLLATE NOCASE, fi_order TEXT) STRICT;
	CREATE TABLE tkey_text(id_text INTEGER PRIMARY KEY, db_template_text INTEGER, dm_text TEXT, dm_text_german TEXT) STRICT;
	CREATE TABLE tdta_report (
		id_report INTEGER PRIMARY KEY AUTOINCREMENT, fi_game INTEGER, fi_player_position INTEGER,
		dl_module_day INTEGER, fi_report_type INTEGER, db_public INTEGER, db_non_proportional_font INTEGER,
		dm_text TEXT, dm_text_german TEXT
	) STRICT;
	CREATE TABLE tdta_order_to_be_executed (
		id_order_to_be_executed INTEGER PRIMARY KEY AUTOINCREMENT, fi_game INTEGER, fi_position INTEGER,
		fi_order TEXT, dl_module_day INTEGER, dl_retries_left INTEGER, dl_repeats_left INTEGER,
		ds_condition_line TEXT, ds_order_line TEXT, dd_line_cost REAL, db_default_urgency INTEGER,
		di_first_runtime_param_index INTEGER, db_compile_on_2nd_pass INTEGER, dl_compilation_report_line_number INTEGER,
		ds_presentation_line TEXT, ds_presentation_line_german TEXT, fi_execution_report INTEGER DEFAULT 0,
		fi_order_execution_status INTEGER DEFAULT 0, fi_simulation_process INTEGER DEFAULT 0,
		fi_executing_game_object_type INTEGER DEFAULT 0
	) STRICT;`)
		if err != nil {
			return err
		}
	}
	if version < 9 {
		// SeaJay defaults, including Testspieler=Yes. Currency uses 1/10000 units.
		_, err = tx.Exec(`ALTER TABLE tkey_Mystic_Realms_game ADD COLUMN db_test_mode INTEGER DEFAULT 0;
	ALTER TABLE tkey_Mystic_Realms_game ADD COLUMN dl_free_beginning_moves INTEGER DEFAULT 0;
	ALTER TABLE tkey_Mystic_Realms_game ADD COLUMN dc_move_line_cost INTEGER DEFAULT 300;
	ALTER TABLE tkey_Mystic_Realms_game ADD COLUMN dc_minimum_move_cost INTEGER DEFAULT 30000;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN db_free_mode INTEGER DEFAULT 0;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN db_active INTEGER DEFAULT 1;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN db_next_report_on_hold INTEGER DEFAULT 0;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN dd_last_move_size REAL DEFAULT 0;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN dl_last_move_syntax_errors INTEGER DEFAULT 0;
	ALTER TABLE tkey_Spielteilnehmer ADD COLUMN db_Testspieler INTEGER DEFAULT 1;
	CREATE TABLE tfix_Kontobewegungstyp (
		id_Kontobewegungstyp INTEGER PRIMARY KEY, dn_factor INTEGER DEFAULT 1 CHECK(dn_factor IN (-1,1))
	) STRICT;
	CREATE TABLE tdta_Kontobewegungsarchiv (
		id_Kontobewegung INTEGER PRIMARY KEY AUTOINCREMENT, fi_Bewegungstyp INTEGER DEFAULT 0,
		fi_Spielteilnehmer INTEGER NOT NULL DEFAULT 0, fi_position INTEGER, dt_Datum INTEGER DEFAULT (unixepoch()),
		dc_Zahlung INTEGER DEFAULT 0, dc_Umsatzsteueranteil INTEGER DEFAULT 0, ds_Anmerkung TEXT,
		dc_Neuer_Kontostand INTEGER, db_berichtet INTEGER DEFAULT 0
	) STRICT;
	`)
		if err != nil {
			return err
		}
	}
	if version < 10 {
		// Myr_NM1 linked columns and keys, with NM_orig-2008 defaults.
		_, err = tx.Exec(`CREATE TABLE tkey_character (
		id_character INTEGER PRIMARY KEY, cf_ordering_game INTEGER DEFAULT 0, cf_physical_game INTEGER DEFAULT 0,
		dd_current_freshness REAL DEFAULT 1, dd_current_health REAL DEFAULT 1
	) STRICT;
	CREATE TABLE tkey_group (
		id_group INTEGER PRIMARY KEY, cf_ordering_game INTEGER DEFAULT 0, cf_physical_game INTEGER DEFAULT 0
	) STRICT;
	CREATE TABLE tkey_soldier_unit (
		id_soldier_unit INTEGER PRIMARY KEY, fi_group INTEGER DEFAULT 0, dn_freshness REAL DEFAULT 1, dn_unwounded REAL DEFAULT 1
	) STRICT;
	CREATE TABLE tfix_ailment (
		id_ailment INTEGER PRIMARY KEY, dn_fatigue_reduction REAL DEFAULT 0, dn_health_loss REAL DEFAULT 0
	) STRICT;
	CREATE TABLE trel_character_x_ailment (
		fi_character INTEGER, fi_ailment INTEGER, dl_ailment_duration INTEGER DEFAULT 0,
		di_multiple_application INTEGER DEFAULT 0, db_momentarily_ineffective INTEGER DEFAULT 0,
		PRIMARY KEY(fi_character,fi_ailment)
	) STRICT;
	CREATE TABLE trel_soldier_unit_x_ailment (
		fi_soldier_unit INTEGER, fi_ailment INTEGER, dl_ailment_duration INTEGER DEFAULT 0,
		db_momentarily_ineffective INTEGER DEFAULT 0, PRIMARY KEY(fi_soldier_unit,fi_ailment)
	) STRICT;
	CREATE TABLE tdta_organizational_threads (
		fi_game INTEGER, fi_Mystic_Realms_simulation_status INTEGER, fi_gobject_type INTEGER,
		dl_lower_bound INTEGER, dl_upper_bound INTEGER DEFAULT 0,
		db_being_executed INTEGER DEFAULT 0, db_finished INTEGER DEFAULT 0,
		PRIMARY KEY(fi_game,fi_Mystic_Realms_simulation_status,fi_gobject_type,dl_lower_bound)
	) STRICT;
	`)
		if err != nil {
			return err
		}
	}
	if version < 11 {
		// msim_day_begin uses local Jet tables for pending edits. In particular,
		// a new character edit starts with soul health 1, not the original value.
		_, err = tx.Exec(`CREATE TABLE ttmp_character_day_begin (
		id_character INTEGER PRIMARY KEY, dd_current_freshness REAL DEFAULT 1 CHECK(dd_current_freshness BETWEEN 0 AND 1),
		dd_current_soul_health REAL DEFAULT 1 CHECK(dd_current_soul_health<=1),
		dd_current_health REAL DEFAULT 1 CHECK(dd_current_health BETWEEN -1 AND 1),
		dn_time_left REAL DEFAULT 0, fi_current_equipment INTEGER DEFAULT 0
	) STRICT;
	CREATE TABLE ttmp_soldier_unit_day_begin (
		id_soldier_unit INTEGER PRIMARY KEY, dn_freshness REAL DEFAULT 1 CHECK(dn_freshness BETWEEN 0 AND 1),
		dn_unwounded REAL DEFAULT 1 CHECK(dn_unwounded BETWEEN 0 AND 1), dn_time_left REAL DEFAULT 1
	) STRICT;
	ALTER TABLE tkey_Mystic_Realms_scenario ADD COLUMN dn_days_per_lunar_cycle REAL DEFAULT 29.53 CHECK(dn_days_per_lunar_cycle>0);
	ALTER TABLE tkey_character ADD COLUMN fi_race INTEGER DEFAULT 1;
	ALTER TABLE tkey_character ADD COLUMN fi_people INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN dn_constitution REAL DEFAULT 3;
	ALTER TABLE tkey_character ADD COLUMN dn_time_left REAL DEFAULT 1;
	ALTER TABLE tkey_character ADD COLUMN dd_current_soul_health REAL DEFAULT 1;
	ALTER TABLE tkey_character ADD COLUMN fi_current_equipment INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN fi_travel_equipment INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN fi_body_map INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN fi_body_x_coord INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN fi_body_y_coord INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN db_separated_soul INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN db_hospitalized INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN db_enslaved INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN db_imprisoned INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN db_currently_moving INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN fi_social_class INTEGER DEFAULT 0;
	ALTER TABLE tkey_group ADD COLUMN fi_parent_group INTEGER DEFAULT 0;
	ALTER TABLE tkey_group ADD COLUMN fi_map INTEGER DEFAULT 0;
	ALTER TABLE tkey_group ADD COLUMN fi_x_coord INTEGER DEFAULT 0;
	ALTER TABLE tkey_group ADD COLUMN fi_y_coord INTEGER DEFAULT 0;
	ALTER TABLE tkey_soldier_unit ADD COLUMN dn_time_left REAL DEFAULT 1;
	ALTER TABLE tkey_soldier_unit ADD COLUMN dl_amount INTEGER DEFAULT 0;
	ALTER TABLE tkey_soldier_unit ADD COLUMN fi_soldier_type INTEGER DEFAULT 0;
	ALTER TABLE tkey_soldier_unit ADD COLUMN db_prisoners INTEGER DEFAULT 0;
	ALTER TABLE tkey_soldier_unit ADD COLUMN db_illusion INTEGER DEFAULT 0;
	ALTER TABLE tkey_soldier_unit ADD COLUMN fi_origin_rural_pop_group INTEGER DEFAULT 0;
	ALTER TABLE tkey_soldier_unit ADD COLUMN fi_origin_urban_pop_group INTEGER DEFAULT 0;
	ALTER TABLE tkey_soldier_unit ADD COLUMN fi_origin_people INTEGER DEFAULT 0;
	ALTER TABLE tfix_ailment ADD COLUMN dn_self_heal_probability REAL DEFAULT 0;
	ALTER TABLE tfix_ailment ADD COLUMN dn_constitution_factor REAL DEFAULT 1;
	CREATE TABLE tkey_map(id_map INTEGER PRIMARY KEY, fi_game INTEGER DEFAULT 0, fi_plane INTEGER DEFAULT 0) STRICT;
	CREATE TABLE tkey_plane(id_plane INTEGER PRIMARY KEY, db_material INTEGER DEFAULT 1) STRICT;
	CREATE TABLE tkey_area(fi_map INTEGER, id_x_coord INTEGER, id_y_coord INTEGER, dn_magic_flux REAL DEFAULT 1,
		PRIMARY KEY(id_x_coord,id_y_coord,fi_map)) STRICT;
	CREATE TABLE tkey_people(id_people INTEGER PRIMARY KEY, fi_minimum_temperature INTEGER DEFAULT 1, fi_maximum_temperature INTEGER DEFAULT 3) STRICT;
	CREATE TABLE tkey_race(id_race INTEGER PRIMARY KEY, db_magical INTEGER DEFAULT 0, dn_constitution REAL DEFAULT 3,
		fi_minimum_temperature INTEGER DEFAULT 2, fi_maximum_temperature INTEGER DEFAULT 4) STRICT;
	CREATE TABLE trel_race_x_terrain_type(fi_race INTEGER, fi_terrain_type INTEGER, dn_hostility REAL DEFAULT 0, PRIMARY KEY(fi_race,fi_terrain_type)) STRICT;
	CREATE TABLE tkey_soldier_type(id_soldier_type INTEGER PRIMARY KEY, fi_race INTEGER DEFAULT 1, fi_mutation INTEGER DEFAULT 0) STRICT;
	CREATE TABLE tkey_rural_pop_group(fi_estate INTEGER PRIMARY KEY, fi_people INTEGER DEFAULT 0) STRICT;
	CREATE TABLE tkey_urban_pop_group(id_urban_pop_group INTEGER PRIMARY KEY, fi_people INTEGER DEFAULT 0) STRICT;
	CREATE TABLE tfix_character_trait(id_character_trait INTEGER PRIMARY KEY, fi_opposite_trait INTEGER DEFAULT 0,
		dn_basic_variation REAL DEFAULT 1, dn_extreme_variation REAL DEFAULT 2) STRICT;
	CREATE TABLE trel_character_x_character_trait(fi_character INTEGER, fi_character_trait INTEGER, db_extreme INTEGER DEFAULT 0,
		db_momentarily_forgotten INTEGER DEFAULT 0, PRIMARY KEY(fi_character,fi_character_trait)) STRICT;
	CREATE TABLE tfix_special_ability(id_special_ability INTEGER PRIMARY KEY, db_magical_if_by_character INTEGER DEFAULT 1,
		db_magical_if_by_race INTEGER DEFAULT 0, db_magical_if_by_mutation INTEGER DEFAULT 1) STRICT;
	CREATE TABLE trel_character_x_special_ability(fi_character INTEGER, fi_special_ability INTEGER, db_momentarily_ineffective INTEGER DEFAULT 0,
		PRIMARY KEY(fi_character,fi_special_ability)) STRICT;
	CREATE TABLE trel_race_x_special_ability(fi_race INTEGER, fi_special_ability INTEGER, PRIMARY KEY(fi_race,fi_special_ability)) STRICT;
	CREATE TABLE trel_character_x_mutation(fi_character INTEGER, fi_mutation INTEGER, PRIMARY KEY(fi_character,fi_mutation)) STRICT;
	CREATE TABLE trel_mutation_x_special_ability(fi_mutation INTEGER, fi_special_ability INTEGER, PRIMARY KEY(fi_mutation,fi_special_ability)) STRICT;
	CREATE TABLE tkey_item(id_item INTEGER PRIMARY KEY, db_edible INTEGER DEFAULT 0) STRICT;
	CREATE TABLE trel_character_x_item(fi_character INTEGER, fi_item INTEGER, dl_amount INTEGER DEFAULT 0, dn_item_condition REAL DEFAULT 1,
		PRIMARY KEY(fi_character,fi_item)) STRICT;
	CREATE TABLE trel_group_x_item(fi_group INTEGER, fi_item INTEGER, dl_amount INTEGER DEFAULT 0, dn_fraction REAL DEFAULT 0,
		dn_item_condition REAL DEFAULT 1, PRIMARY KEY(fi_group,fi_item)) STRICT;
	`)
		if err != nil {
			return err
		}
	}
	if version < 12 {
		_, err = tx.Exec(`CREATE TABLE tfix_duty_type(id_duty_type INTEGER PRIMARY KEY, dn_daily_time_cost REAL DEFAULT 0) STRICT;
	CREATE TABLE tdta_character_duty(fi_character INTEGER PRIMARY KEY, fi_duty_type INTEGER DEFAULT 0) STRICT;
	CREATE TABLE tdta_group_duty(fi_group INTEGER PRIMARY KEY, fi_duty_type INTEGER DEFAULT 4) STRICT;
	ALTER TABLE tkey_character ADD COLUMN fi_soul_map INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN fi_soul_in_group INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN fi_soul_in_habitation INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN fi_soul_in_building INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN fi_soul_in_dungeon INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN fi_group INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN fi_habitation INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN fi_building INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN fi_dungeon INTEGER DEFAULT 0;
	ALTER TABLE tkey_group ADD COLUMN fi_habitation INTEGER DEFAULT 0;
	ALTER TABLE tkey_group ADD COLUMN fi_building INTEGER DEFAULT 0;
	ALTER TABLE tkey_group ADD COLUMN fi_dungeon INTEGER DEFAULT 0;
	CREATE TABLE tkey_habitation(id_habitation INTEGER PRIMARY KEY, fi_map INTEGER DEFAULT 0) STRICT;
	CREATE TABLE tkey_estate(id_estate INTEGER PRIMARY KEY, fi_map INTEGER DEFAULT 1) STRICT;
	CREATE TABLE tkey_building(id_building INTEGER PRIMARY KEY, fi_map INTEGER DEFAULT 0, fi_habitation INTEGER DEFAULT 0, fi_estate INTEGER DEFAULT 0) STRICT;
	CREATE TABLE tkey_dungeon(id_dungeon INTEGER PRIMARY KEY, fi_map INTEGER DEFAULT 0, fi_habitation INTEGER DEFAULT 0, fi_building INTEGER DEFAULT 0) STRICT;
	ALTER TABLE tfix_order ADD COLUMN db_parallel_execution INTEGER DEFAULT 1;
	ALTER TABLE tfix_order ADD COLUMN di_execution_priority INTEGER DEFAULT 10;
	`)
		if err != nil {
			return err
		}
	}
	if version < 13 {
		_, err = tx.Exec(`ALTER TABLE tdta_order_to_be_executed ADD COLUMN dd_no_of_preparation_days REAL DEFAULT 0;
	ALTER TABLE tdta_order_to_be_executed ADD COLUMN fi_user_error_type INTEGER DEFAULT 0;
	ALTER TABLE tkey_text ADD COLUMN dl_times_used INTEGER DEFAULT 0;
	ALTER TABLE tdta_order_to_be_executed ADD COLUMN dl_executing_game_object_id INTEGER DEFAULT 0;
	CREATE TABLE tfix_report_type(id_report_type INTEGER PRIMARY KEY, db_use_non_proportional_font INTEGER DEFAULT 0) STRICT;
	`)
		if err != nil {
			return err
		}
	}
	if version < 14 {
		// SeaJay position defaults. Language and urgency already exist in v8.
		_, err = tx.Exec(`CREATE TABLE tfix_mailing_mode(id_mailing_mode INTEGER PRIMARY KEY, ds_mailing_mode_name TEXT, ds_mailing_mode_name_german TEXT) STRICT;
	CREATE TABLE tfix_compression_format(id_compression_format INTEGER PRIMARY KEY, ds_compression_format_name TEXT, ds_compression_format_name_german TEXT, ds_compression_extension TEXT) STRICT;
	ALTER TABLE tkey_map ADD COLUMN ds_map_name TEXT;
	ALTER TABLE tkey_map ADD COLUMN ds_map_name_german TEXT;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN fi_send_report_mode INTEGER DEFAULT 3;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN fi_receive_move_mode INTEGER DEFAULT 3;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN fi_compression_format INTEGER DEFAULT 1;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN fi_default_map INTEGER;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN db_password_protect_compressed INTEGER DEFAULT 1;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN db_translate_messages INTEGER DEFAULT 0;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN db_numeric_report INTEGER DEFAULT 1;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN db_show_compiler_report INTEGER DEFAULT 1;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN db_show_position_data INTEGER DEFAULT 1;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN db_show_character_data INTEGER DEFAULT 1;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN db_show_building_data INTEGER DEFAULT 1;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN db_show_habitation_data INTEGER DEFAULT 1;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN db_show_estate_data INTEGER DEFAULT 1;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN db_show_group_data INTEGER DEFAULT 1;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN db_group_events_by_object INTEGER DEFAULT 1;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN db_sort_objects_by_id INTEGER DEFAULT 1;
	`)
		if err != nil {
			return err
		}
	}
	if version < 15 {
		_, err = tx.Exec(`ALTER TABLE tkey_Adressen ADD COLUMN fi_Land INTEGER DEFAULT 0;
	CREATE TABLE tfix_Laender(id_land INTEGER PRIMARY KEY, ds_land_name TEXT, ds_land_name_german TEXT, ds_date_format TEXT DEFAULT 'yyyy-mm-dd') STRICT;`)
		if err != nil {
			return err
		}
	}
	if version < 16 {
		_, err = tx.Exec(`CREATE TABLE tdta_simulation_process(
		id_simulation_process INTEGER PRIMARY KEY AUTOINCREMENT, db_being_executed INTEGER NOT NULL DEFAULT 0,
		db_finished INTEGER NOT NULL DEFAULT 0 CHECK(db_finished=0 OR db_being_executed<>0)
	) STRICT;
	ALTER TABLE tkey_character ADD COLUMN fi_soul_x_coord INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN fi_soul_y_coord INTEGER DEFAULT 0;
	ALTER TABLE tkey_urban_pop_group ADD COLUMN fi_habitation INTEGER DEFAULT 0;
	ALTER TABLE tkey_habitation ADD COLUMN fi_x_coord INTEGER DEFAULT 0;
	ALTER TABLE tkey_habitation ADD COLUMN fi_y_coord INTEGER DEFAULT 0;
	ALTER TABLE tkey_estate ADD COLUMN fi_x_coord INTEGER DEFAULT 0;
	ALTER TABLE tkey_estate ADD COLUMN fi_y_coord INTEGER DEFAULT 0;
	ALTER TABLE tkey_building ADD COLUMN fi_x_coord INTEGER DEFAULT 0;
	ALTER TABLE tkey_building ADD COLUMN fi_y_coord INTEGER DEFAULT 0;
	ALTER TABLE tkey_dungeon ADD COLUMN fi_x_coord INTEGER DEFAULT 0;
	ALTER TABLE tkey_dungeon ADD COLUMN fi_y_coord INTEGER DEFAULT 0;
	`)
		if err != nil {
			return err
		}
	}
	if version < 17 {
		_, err = tx.Exec(`CREATE TABLE trel_Mystic_Realms_module_in_scenario(fi_scenario INTEGER DEFAULT 0, fi_game INTEGER DEFAULT 0 CHECK(fi_game>=0)) STRICT;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN fi_game INTEGER DEFAULT 0;
	ALTER TABLE tkey_Mystic_Realms_position ADD COLUMN fi_main_character INTEGER DEFAULT 0;
	CREATE TABLE tkey_title(id_title INTEGER PRIMARY KEY, fi_title_holder INTEGER DEFAULT 0, cf_ordering_game_position INTEGER DEFAULT 0) STRICT;
	ALTER TABLE tkey_character ADD COLUMN fi_controlling_character INTEGER DEFAULT 0;
	ALTER TABLE tkey_character ADD COLUMN cf_ordering_game_position INTEGER DEFAULT 0;
	ALTER TABLE tkey_group ADD COLUMN fi_leading_character INTEGER DEFAULT 0;
	ALTER TABLE tkey_group ADD COLUMN cf_ordering_game_position INTEGER DEFAULT 0;
	ALTER TABLE tkey_building ADD COLUMN fi_personal_possession INTEGER DEFAULT 0;
	ALTER TABLE tkey_building ADD COLUMN fi_titular_possession INTEGER DEFAULT 0;
	ALTER TABLE tkey_building ADD COLUMN cf_ordering_game_position INTEGER DEFAULT 0;
	ALTER TABLE tkey_building ADD COLUMN cf_ordering_game INTEGER DEFAULT 0;
	ALTER TABLE tkey_building ADD COLUMN cf_physical_game INTEGER DEFAULT 0;
	ALTER TABLE tkey_dungeon ADD COLUMN cf_physical_game INTEGER DEFAULT 0;
	ALTER TABLE tkey_estate ADD COLUMN fi_current_ruler INTEGER DEFAULT 0;
	ALTER TABLE tkey_estate ADD COLUMN cf_ordering_game_position INTEGER DEFAULT 0;
	ALTER TABLE tkey_estate ADD COLUMN cf_ordering_game INTEGER DEFAULT 0;
	ALTER TABLE tkey_habitation ADD COLUMN fi_current_ruler INTEGER DEFAULT 0;
	ALTER TABLE tkey_habitation ADD COLUMN cf_ordering_game_position INTEGER DEFAULT 0;
	ALTER TABLE tkey_habitation ADD COLUMN cf_ordering_game INTEGER DEFAULT 0;
	`)
		if err != nil {
			return err
		}
	}
	if version < 18 {
		_, err = tx.Exec(`ALTER TABLE tkey_race ADD COLUMN dn_food_consumption_factor REAL DEFAULT 1;
	CREATE TABLE tkey_mutation(id_mutation INTEGER PRIMARY KEY, db_need_no_food INTEGER DEFAULT 0, fi_special_supply INTEGER DEFAULT 0) STRICT;
	ALTER TABLE trel_character_x_mutation ADD COLUMN db_momentarily_ineffective INTEGER DEFAULT 0;
	ALTER TABLE trel_character_x_mutation ADD COLUMN dy_counter INTEGER DEFAULT 1;
	ALTER TABLE trel_character_x_item ADD COLUMN dn_fraction REAL DEFAULT 0;
	ALTER TABLE tkey_item ADD COLUMN dn_food_supply_value REAL DEFAULT 0;
	ALTER TABLE tkey_item ADD COLUMN db_divisible INTEGER DEFAULT 0;
	ALTER TABLE tkey_item ADD COLUMN fi_activated_effect INTEGER DEFAULT 0;
	ALTER TABLE tkey_item ADD COLUMN dn_price REAL DEFAULT 0;
	ALTER TABLE tkey_item ADD COLUMN dn_spoil_chance REAL DEFAULT 0;
	ALTER TABLE tkey_item ADD COLUMN db_money INTEGER DEFAULT 0;
	ALTER TABLE tkey_item ADD COLUMN dn_money_value REAL DEFAULT 0;
	`)
		if err != nil {
			return err
		}
	}
	_, err = tx.Exec(`CREATE TABLE tfix_building_type(id_building_type INTEGER PRIMARY KEY, db_lodging INTEGER DEFAULT 0, db_serve_food INTEGER DEFAULT 0) STRICT;
	ALTER TABLE tkey_building ADD COLUMN fi_building_type INTEGER DEFAULT 0;
	ALTER TABLE tkey_building ADD COLUMN dn_entry_fee REAL DEFAULT 0;
	ALTER TABLE tkey_title ADD COLUMN db_prototype INTEGER DEFAULT 0;
	ALTER TABLE tkey_habitation ADD COLUMN fi_government_type INTEGER DEFAULT 3;
	ALTER TABLE tkey_soldier_unit ADD COLUMN fi_owning_character INTEGER DEFAULT 0;
	CREATE TABLE trel_building_x_item(fi_building INTEGER, fi_item INTEGER, dl_amount INTEGER DEFAULT 0, dn_fraction REAL DEFAULT 0,
		dn_item_condition REAL DEFAULT 1, PRIMARY KEY(fi_building,fi_item)) STRICT;
	PRAGMA user_version = 19;`)
	if err != nil {
		return err
	}
	return tx.Commit()
}
