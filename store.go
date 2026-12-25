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
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS tkey_Mystic_Realms_game (
		id_game INTEGER PRIMARY KEY,
		fi_simulation_status INTEGER DEFAULT 0
	) STRICT`)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize game table: %w", err)
	}
	return db, nil
}
