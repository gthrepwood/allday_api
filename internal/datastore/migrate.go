package datastore

// MigrateJSONToSQL is a no-op: the service starts from a fresh SQLite database.
func (s *SQLService) MigrateJSONToSQL(dir string) error {
	return nil
}
