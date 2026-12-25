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
	if version == 3 {
		return nil
	}
	if version < 0 || version > 3 {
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
	_, err = tx.Exec(`ALTER TABLE tkey_Mystic_Realms_game ADD COLUMN dl_random_seed_used INTEGER DEFAULT 0;
	PRAGMA user_version = 3;`)
	if err != nil {
		return err
	}
	return tx.Commit()
}
