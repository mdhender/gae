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
	if version == 10 {
		return nil
	}
	if version < 0 || version > 10 {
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
	PRAGMA user_version = 10;`)
	if err != nil {
		return err
	}
	return tx.Commit()
}
