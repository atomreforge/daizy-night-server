package dbware

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	abstract "github.com/atomreforge/daizy-night-server/internal/abstract/interface"
	"github.com/atomreforge/daizy-night-server/internal/errs"
	"github.com/atomreforge/daizy-night-server/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var _ abstract.InterfaceProviderDB = (*ProviderDB)(nil)

type ProviderDB struct {
	// db is the single-connection write handle.
	db *gorm.DB
	// rdb is the multi-connection read pool (WAL); may be nil (falls back to db).
	rdb *gorm.DB
}

func NewProviderDB(ctx struct {
	IsDebugMode bool
	DSN         string
}) (*ProviderDB, error) {
	logLevel := logger.Warn
	if ctx.IsDebugMode {
		logLevel = logger.Info
	}

	gormLogger := logger.NewSlogLogger(slog.Default(), logger.Config{
		LogLevel: logLevel,
		// expected lookups such as "calendar not created" / "notification hidden"
		// return gorm.ErrRecordNotFound as part of normal API behaviour; logging
		// them as SQL errors floods the logs and hides real failures
		IgnoreRecordNotFoundError: true,
	})

	// create or connect db. Per-connection SQLite options (busy_timeout,
	// foreign_keys, synchronous, txlock) are passed through the DSN so every
	// pooled connection gets them; the pool is deliberately not pinned to a
	// single connection so reads can run concurrently under WAL.
	writeDSN := withSQLiteParams(ctx.DSN)
	db, err := gorm.Open(sqlite.Open(writeDSN), &gorm.Config{
		Logger:         gormLogger,
		TranslateError: true,
		// single-statement writes do not need gorm's implicit transaction;
		// multi-statement operations already use explicit transactions
		SkipDefaultTransaction: true,
	})
	if err != nil {
		return nil, err
	}

	if err := applySQLitePragmas(db, ctx.DSN); err != nil {
		return nil, err
	}

	if err := db.AutoMigrate(
		&model.User{},
		&model.RefreshToken{},
		&model.RegistercodeRecord{},
		&model.CalendarTable{}, // AutoMigrate also creates the associated calendar_items table
		// has-many sub-table：gorm AutoMigrate wont be created automaticly as its father table，
		// u must explicitly state it or Calendar-Put will error with "no such table: calendar_items"
		&model.CalendarItem{},
		&model.Notification{},
	); err != nil {
		return nil, err
	}

	// legacy migration for databases created before the TokenHash removal
	if err := migrateLegacyTokenHash(db); err != nil {
		return nil, err
	}

	// A separate read pool lets SELECTs run concurrently under WAL while the
	// single write connection above serializes writers. In-memory shared-cache
	// databases do not support concurrent connections plus WAL, so they fall
	// back to the write handle for reads (tests only).
	var rdb *gorm.DB
	if !isMemoryDSN(ctx.DSN) {
		rdb, err = openReadDB(writeDSN, gormLogger)
		if err != nil {
			return nil, fmt.Errorf("init read db: %w", err)
		}
	}

	return &ProviderDB{db: db, rdb: rdb}, nil
}

// openReadDB opens the read-only query pool against the same SQLite file.
// WAL lets readers proceed concurrently while the single writer works; the
// pool is bounded, and per-connection pragmas come from the DSN.
func openReadDB(dsn string, gormLogger logger.Interface) (*gorm.DB, error) {
	rdb, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger:                 gormLogger,
		TranslateError:         true,
		SkipDefaultTransaction: true,
	})
	if err != nil {
		return nil, err
	}
	sqlDB, err := rdb.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(sqliteReadMaxOpenConns)
	sqlDB.SetMaxIdleConns(sqliteReadMaxOpenConns)
	sqlDB.SetConnMaxLifetime(0)
	return rdb, nil
}

// sqliteReadMaxOpenConns bounds the read pool. WAL lets readers run in
// parallel with the single writer; keeping reads and writes on separate pools
// avoids both the single-connection serialization bottleneck (all queries
// queued behind one connection) and multi-writer busy-timeout spinning.
const sqliteReadMaxOpenConns = 16

// isMemoryDSN reports whether the DSN points to an in-memory SQLite database
// (plain ":memory:" or a file: URI with mode=memory).
func isMemoryDSN(dsn string) bool {
	return dsn == ":memory:" || strings.Contains(dsn, "mode=memory")
}

// withSQLiteParams appends per-connection SQLite options to the DSN:
//   - _busy_timeout=5000: wait for the writer lock instead of failing with
//     SQLITE_BUSY ("database is locked");
//   - _foreign_keys=on: enforce declared relations (e.g. calendar_items);
//   - _synchronous=NORMAL: durable default recommended together with WAL;
//   - _txlock=immediate: write transactions take the write lock at BEGIN
//     instead of failing later with SQLITE_BUSY_SNAPSHOT on lock upgrade.
//
// Options already present in the caller's DSN are left untouched.
func withSQLiteParams(dsn string) string {
	defaults := []string{
		"_busy_timeout=5000",
		"_foreign_keys=on",
		"_synchronous=NORMAL",
		"_txlock=immediate",
	}
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	var b strings.Builder
	b.WriteString(dsn)
	for _, kv := range defaults {
		key := kv[:strings.IndexByte(kv, '=')]
		if strings.Contains(dsn, key+"=") {
			continue
		}
		b.WriteString(sep)
		b.WriteString(kv)
		sep = "&"
	}
	return b.String()
}

// applySQLitePragmas configures the SQLite connection for reliable, concurrent
// behaviour under API traffic:
//   - journal_mode=WAL (persistent database setting): readers do not block the
//     writer and vice versa;
//   - busy_timeout / foreign_keys / synchronous / txlock are set per connection
//     through the DSN in withSQLiteParams;
//   - a bounded multi-connection pool allows concurrent reads while writes wait
//     on busy_timeout.
func applySQLitePragmas(db *gorm.DB, _ string) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	// SQLite has a single writer. Serializing writes on one connection in Go
	// avoids SQLite busy-timeout spinning between pooled writer connections,
	// while the separate read pool (openReadDB) serves concurrent SELECTs.
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	sqlDB.SetConnMaxLifetime(0)

	// WAL is persisted in the database file; set it once on startup.
	if err := db.Exec("PRAGMA journal_mode = WAL").Error; err != nil {
		return fmt.Errorf("apply PRAGMA journal_mode = WAL: %w", err)
	}
	return nil
}

// migrateLegacyTokenHash rebuilds refresh_tokens without the removed
// token_hash column. Legacy tables declare it through a table-level UNIQUE
// constraint (the gorm `unique` tag compiles to CONSTRAINT ... UNIQUE),
// which neither ALTER TABLE DROP COLUMN nor Migrator.DropColumn can remove —
// the constraint clause keeps referencing the dropped column — so the table
// is renamed, recreated fresh, and its rows are copied over explicitly.
func migrateLegacyTokenHash(db *gorm.DB) error {
	var hasTokenHash int64
	if err := db.Raw(`SELECT count(*) FROM pragma_table_info('refresh_tokens') WHERE name = 'token_hash'`).Scan(&hasTokenHash).Error; err != nil {
		return err
	}
	if hasTokenHash == 0 {
		return nil
	}

	const legacy = "refresh_tokens_legacy"
	if err := db.Migrator().RenameTable("refresh_tokens", legacy); err != nil {
		return err
	}

	// named indexes travel with the renamed table and would collide with the
	// ones AutoMigrate creates on the fresh table; drop them up front. the
	// autoindexes of table-level constraints go away with DROP TABLE.
	var idxNames []string
	if err := db.Raw(`SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = ? AND name NOT LIKE 'sqlite_autoindex_%'`, legacy).Scan(&idxNames).Error; err != nil {
		return err
	}
	for _, idx := range idxNames {
		if err := db.Exec("DROP INDEX IF EXISTS " + idx).Error; err != nil {
			return err
		}
	}

	if err := db.AutoMigrate(&model.RefreshToken{}); err != nil {
		return err
	}
	if err := db.Exec(`INSERT INTO refresh_tokens
		(id, created_at, updated_at, deleted_at, uid, lookup_hash, revoked_at)
		SELECT id, created_at, updated_at, deleted_at, uid, lookup_hash, revoked_at
		FROM ` + legacy).Error; err != nil {
		return err
	}
	return db.Migrator().DropTable(legacy)
}

// check db health
func (p *ProviderDB) Check() error {
	if p.db == nil {
		return errs.BuildErrConnDb(
			errs.ConnDb,
			http.StatusInternalServerError,
		)
	}
	sql, err := p.db.DB()
	if err != nil {
		return err
	}
	return sql.Ping()
}

func (p *ProviderDB) Close() error {
	var firstErr error
	if sqlDB, err := p.db.DB(); err != nil {
		firstErr = err
	} else if err := sqlDB.Close(); err != nil {
		firstErr = err
	}
	if p.rdb != nil {
		if sqlDB, err := p.rdb.DB(); err != nil {
			if firstErr == nil {
				firstErr = err
			}
		} else if err := sqlDB.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (p *ProviderDB) DB() *gorm.DB { return p.db }

func (p *ProviderDB) ReadDB() *gorm.DB {
	if p.rdb != nil {
		return p.rdb
	}
	return p.db
}
