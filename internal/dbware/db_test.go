package dbware

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/atomreforge/daizy-night-server/internal/config"
	"github.com/atomreforge/daizy-night-server/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// TestLegacyTokenHashColumnIsDropped simulates a database created before the
// TokenHash removal. The legacy table declares token_hash through a
// table-level UNIQUE constraint plus a separate unique index for lookup_hash
// — exactly what earlier gorm AutoMigrate runs produced — and asserts that
// opening it through NewProviderDB rebuilds the table without the column,
// keeping the rows and staying writable afterwards.
func TestLegacyTokenHashColumnIsDropped(t *testing.T) {
	// a unique name per run: shared-cache memory databases live for the whole
	// process, so a fixed name would collide under -count > 1
	dsn := fmt.Sprintf("file:dntest_legacy_tokenhash_%d?mode=memory&cache=shared", time.Now().UnixNano())

	// simulate the legacy database
	legacy, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}
	if err := legacy.Exec("CREATE TABLE `refresh_tokens` (" +
		"`id` integer PRIMARY KEY AUTOINCREMENT," +
		"`created_at` datetime," +
		"`updated_at` datetime," +
		"`deleted_at` datetime," +
		"`uid` integer NOT NULL," +
		"`token_hash` text NOT NULL," +
		"`lookup_hash` text NOT NULL," +
		"`revoked_at` datetime," +
		"CONSTRAINT `uni_refresh_tokens_token_hash` UNIQUE (`token_hash`))").Error; err != nil {
		t.Fatalf("create legacy table: %v", err)
	}
	if err := legacy.Exec("CREATE UNIQUE INDEX `idx_refresh_tokens_lookup_hash` ON `refresh_tokens`(`lookup_hash`)").Error; err != nil {
		t.Fatalf("create legacy index: %v", err)
	}
	if err := legacy.Exec("INSERT INTO `refresh_tokens`" +
		"(`uid`, `token_hash`, `lookup_hash`, `created_at`, `updated_at`)" +
		"VALUES (1, 'legacy-hash', 'legacy-lookup', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)").Error; err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}

	// open through the provider: AutoMigrate + legacy rebuild
	p, err := NewProviderDB(struct {
		IsDebugMode bool
		DSN         string
	}{false, dsn})
	if err != nil {
		t.Fatalf("provider on legacy db: %v", err)
	}
	defer p.Close()

	var cols []string
	if err := p.DB().Raw(`SELECT name FROM pragma_table_info('refresh_tokens')`).Scan(&cols).Error; err != nil {
		t.Fatalf("read columns: %v", err)
	}
	for _, c := range cols {
		if c == "token_hash" {
			t.Fatalf("token_hash column still present, columns = %v", cols)
		}
	}

	// the legacy row must survive the rebuild
	var n int64
	if err := p.DB().Raw(`SELECT count(*) FROM refresh_tokens WHERE lookup_hash = 'legacy-lookup'`).Scan(&n).Error; err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if n != 1 {
		t.Fatalf("legacy row lost after migration, count = %d", n)
	}

	// and the rebuilt table must be writable through the new schema
	cfg := &config.Config{}
	cfg.Security.JwtRefreshTokenExpireTime = 168 * time.Hour
	cfg.Security.JwtRevokedTokensRetainTime = 72 * time.Hour
	rt := &RepoToken{pDB: p, cfg: cfg}
	if err := rt.SaveRefreshToken(1, "fresh-token"); err != nil {
		t.Fatalf("insert into rebuilt table: %v", err)
	}
}

// TestCalendarItemTableCreatedAndUsable reproduces a production failure:
// gorm's AutoMigrate does not create has-many child tables, so databases
// provisioned through NewProviderDB lacked calendar_items and every calendar
// put failed with "no such table: calendar_items". The repo-level write +
// read roundtrip below fails unless the child table exists and is usable.
func TestCalendarItemTableCreatedAndUsable(t *testing.T) {
	dsn := fmt.Sprintf("file:dntest_calendaritem_%d?mode=memory&cache=shared", time.Now().UnixNano())

	p, err := NewProviderDB(struct {
		IsDebugMode bool
		DSN         string
	}{false, dsn})
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	defer p.Close()

	repo := &RepoCalendar{pDB: p}
	cal := &model.CalendarTable{
		UserID: 42,
		Records: []model.CalendarItem{
			{Weekday: 1, StartMin: 100, EndMin: 200, Title: "CS"},
		},
	}
	if err := repo.RecordNewCalendar(cal); err != nil {
		t.Fatalf("record calendar: %v", err)
	}

	got, err := repo.GetCalendarByUid(42)
	if err != nil {
		t.Fatalf("get calendar: %v", err)
	}
	if len(got.Records) != 1 || got.Records[0].Title != "CS" {
		t.Fatalf("records mismatch: %+v", got.Records)
	}
}

// NewProviderDB must enable SQLite's safety pragmas (WAL, busy_timeout,
// foreign keys, synchronous=NORMAL) for every pooled connection and keep a
// bounded multi-connection pool (single-connection pooling serialized all
// queries and destroyed throughput under load).
func TestSQLitePragmasApplied(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "pragmas.db")
	p, err := NewProviderDB(struct {
		IsDebugMode bool
		DSN         string
	}{false, dsn})
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	defer p.Close()

	var journal string
	if err := p.ReadDB().Raw("PRAGMA journal_mode").Scan(&journal).Error; err != nil {
		t.Fatalf("query journal_mode: %v", err)
	}
	if !strings.EqualFold(journal, "wal") {
		t.Fatalf("journal_mode = %q, want wal", journal)
	}

	var busyTimeout int
	if err := p.ReadDB().Raw("PRAGMA busy_timeout").Scan(&busyTimeout).Error; err != nil {
		t.Fatalf("query busy_timeout: %v", err)
	}
	if busyTimeout != 5000 {
		t.Fatalf("busy_timeout = %d, want 5000", busyTimeout)
	}

	var foreignKeys int
	if err := p.ReadDB().Raw("PRAGMA foreign_keys").Scan(&foreignKeys).Error; err != nil {
		t.Fatalf("query foreign_keys: %v", err)
	}
	if foreignKeys != 1 {
		t.Fatalf("foreign_keys = %d, want 1", foreignKeys)
	}

	var syncMode int
	if err := p.ReadDB().Raw("PRAGMA synchronous").Scan(&syncMode).Error; err != nil {
		t.Fatalf("query synchronous: %v", err)
	}
	if syncMode != 1 { // 1 == NORMAL
		t.Fatalf("synchronous = %d, want 1 (NORMAL)", syncMode)
	}

	writeDB, err := p.DB().DB()
	if err != nil {
		t.Fatalf("sql write db: %v", err)
	}
	if got := writeDB.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("write MaxOpenConnections = %d, want 1 (single writer)", got)
	}
	if p.ReadDB() == p.DB() {
		t.Fatal("file-backed DB must use a separate read pool")
	}
	readDB, err := p.ReadDB().DB()
	if err != nil {
		t.Fatalf("sql read db: %v", err)
	}
	if got := readDB.Stats().MaxOpenConnections; got != sqliteReadMaxOpenConns {
		t.Fatalf("read MaxOpenConnections = %d, want %d", got, sqliteReadMaxOpenConns)
	}
	if sqliteReadMaxOpenConns <= 1 {
		t.Fatalf("sqliteReadMaxOpenConns must allow concurrent reads, got %d", sqliteReadMaxOpenConns)
	}
}

// Concurrent writes must serialize cleanly instead of failing with
// SQLITE_BUSY ("database is locked").
func TestSQLiteConcurrentWritesNoLockError(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "concurrent.db")
	p, err := NewProviderDB(struct {
		IsDebugMode bool
		DSN         string
	}{false, dsn})
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	defer p.Close()

	const n = 16
	var wg sync.WaitGroup
	errCh := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rec := &model.RegistercodeRecord{
				RawHex: model.RegistercodeRawHex(fmt.Sprintf("concurrent-code-%02d", i)),
			}
			if err := p.DB().Create(rec).Error; err != nil {
				errCh <- err
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent write failed: %v", err)
	}

	var count int64
	if err := p.DB().Model(&model.RegistercodeRecord{}).Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != n {
		t.Fatalf("rows = %d, want %d", count, n)
	}
}

// withSQLiteParams must preserve caller-provided DSN parameters and only add
// the missing per-connection options exactly once.
func TestWithSQLiteParams(t *testing.T) {
	plain := withSQLiteParams("./data.db")
	for _, want := range []string{
		"./data.db?",
		"_busy_timeout=5000",
		"_foreign_keys=on",
		"_synchronous=NORMAL",
		"_txlock=immediate",
	} {
		if !strings.Contains(plain, want) {
			t.Fatalf("plain DSN %q missing %q", plain, want)
		}
	}

	fileDSN := withSQLiteParams("file:test.db?mode=memory&cache=shared")
	if !strings.HasPrefix(fileDSN, "file:test.db?mode=memory&cache=shared&") {
		t.Fatalf("existing query params must be preserved: %q", fileDSN)
	}
	if strings.Count(fileDSN, "_busy_timeout=5000") != 1 {
		t.Fatalf("busy_timeout must be appended once: %q", fileDSN)
	}
	if strings.Count(fileDSN, "?") != 1 {
		t.Fatalf("must not introduce a second '?': %q", fileDSN)
	}

	custom := withSQLiteParams("./data.db?_txlock=exclusive")
	if strings.Count(custom, "_txlock=") != 1 || !strings.Contains(custom, "_txlock=exclusive") {
		t.Fatalf("caller txlock must win without duplication: %q", custom)
	}
}
