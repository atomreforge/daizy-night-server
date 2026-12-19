package abstract

import "gorm.io/gorm"

type InterfaceStatus interface {
	Check() error
	Close() error
	Reboot() error
}

type InterfaceProviderDB interface {
	Check() error
	Close() error
	// DB returns the write handle: single connection, used for writes and
	// transactions so SQLite's single writer never spins on busy locks.
	DB() *gorm.DB
	// ReadDB returns a handle dedicated to read-only queries backed by a
	// separate pool (WAL allows concurrent readers). Implementations may fall
	// back to DB when no separate read pool exists.
	ReadDB() *gorm.DB
}
