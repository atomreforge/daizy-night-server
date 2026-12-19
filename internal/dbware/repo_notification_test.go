package dbware

import (
	"fmt"
	"testing"
	"time"

	"github.com/atomreforge/daizy-night-server/internal/consts"
	"github.com/atomreforge/daizy-night-server/internal/errs"
	"github.com/atomreforge/daizy-night-server/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// newNotifTestEnv spins up an isolated in-memory database with the
// notification table migrated and a RepoNotification bound to it.
func newNotifTestEnv(t *testing.T) *RepoNotification {
	t.Helper()

	dsn := fmt.Sprintf("file:dntest_notif_%d?mode=memory&cache=shared", time.Now().UnixNano())
	gdb, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{TranslateError: true})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		t.Fatalf("sql db: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := gdb.AutoMigrate(&model.Notification{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	return &RepoNotification{pDB: &ProviderDB{db: gdb}}
}

// mustCreateNotif inserts a notification and returns its server-assigned nid.
func mustCreateNotif(t *testing.T, r *RepoNotification, title string) uint {
	t.Helper()
	n := model.NotificationDTO{
		Markdown:     model.Markdown{Title: title, Content: "content of " + title},
		TitlePreview: title,
	}
	nidPtr, err := r.CreateItem(n)
	if err != nil {
		t.Fatalf("create %q: %v", title, err)
	}
	if nidPtr == nil || *nidPtr == 0 {
		t.Fatalf("create %q returned invalid nid: %v", title, nidPtr)
	}
	latest, err := r.GetLatestNotificationNid()
	if err != nil {
		t.Fatalf("latest nid after create %q: %v", title, err)
	}
	if *nidPtr != latest {
		t.Fatalf("create %q returned nid %d, latest nid %d", title, *nidPtr, latest)
	}
	return *nidPtr
}

// Nid is a strictly positive, monotonically increasing server-assigned
// integer: 1, 2, 3, ... regardless of what the caller passes in.
func TestCreateItemAllocatesSequentialPositiveNid(t *testing.T) {
	r := newNotifTestEnv(t)

	if nid := mustCreateNotif(t, r, "first"); nid != 1 {
		t.Fatalf("first nid = %d, want 1", nid)
	}
	if nid := mustCreateNotif(t, r, "second"); nid != 2 {
		t.Fatalf("second nid = %d, want 2", nid)
	}
	if nid := mustCreateNotif(t, r, "third"); nid != 3 {
		t.Fatalf("third nid = %d, want 3", nid)
	}
}

// A caller-provided Nid is ignored: the repo never persists client-chosen
// ids (they could collide with the unique index or break the monotonic order).
func TestCreateItemIgnoresCallerProvidedNid(t *testing.T) {
	r := newNotifTestEnv(t)

	n := model.NotificationDTO{
		Markdown:     model.Markdown{Title: "forged", Content: "forged content"},
		TitlePreview: "forged",
		Nid:          9999,
	}
	nidPtr, err := r.CreateItem(n)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if nidPtr == nil || *nidPtr != 1 {
		t.Fatalf("CreateItem returned nid %v, want 1", nidPtr)
	}
	if _, err := r.GetItemByNid(9999); err == nil {
		t.Fatal("caller-provided nid 9999 must not be persisted")
	}
	if nid, err := r.GetLatestNotificationNid(); err != nil || nid != 1 {
		t.Fatalf("allocated nid = %d (err %v), want 1", nid, err)
	}
}

// Nids of soft-deleted notifications are never reused: the allocation
// counter runs over every row, deleted ones included.
func TestCreateItemNeverReusesSoftDeletedNid(t *testing.T) {
	r := newNotifTestEnv(t)

	first := mustCreateNotif(t, r, "doomed")
	if err := r.RemoveItem(first); err != nil {
		t.Fatalf("remove: %v", err)
	}

	nid := mustCreateNotif(t, r, "after-delete")
	if nid != first+1 {
		t.Fatalf("nid after removal = %d, want %d (no reuse)", nid, first+1)
	}
	_, err := r.GetItemByNid(first)
	if !errs.Eas[*errs.ErrDbRecord](err) {
		t.Fatalf("removed nid must stay unavailable, err = %v", err)
	}
}

// GetLatestNotificationNid: 0 on an empty repo; the greatest live nid
// otherwise (soft-deleted rows do not count).
func TestGetLatestNotificationNid(t *testing.T) {
	r := newNotifTestEnv(t)

	if nid, err := r.GetLatestNotificationNid(); err != nil || nid != 0 {
		t.Fatalf("empty repo latest = %d (err %v), want 0", nid, err)
	}

	mustCreateNotif(t, r, "one")
	mustCreateNotif(t, r, "two")
	third := mustCreateNotif(t, r, "three")

	if err := r.RemoveItem(third); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if nid, err := r.GetLatestNotificationNid(); err != nil || nid != third-1 {
		t.Fatalf("latest after removing the max = %d (err %v), want %d", nid, err, third-1)
	}
}

// GetItemByNid maps a missing record to a 404-classified ErrDbRecord.
func TestGetItemByNidNotFoundIs404(t *testing.T) {
	r := newNotifTestEnv(t)
	mustCreateNotif(t, r, "only")

	_, err := r.GetItemByNid(42)
	if err == nil {
		t.Fatal("expected error for missing nid")
	}
	recErr, ok := errs.Easx[*errs.ErrDbRecord](err)
	if !ok {
		t.Fatalf("expected *errs.ErrDbRecord, got %T", err)
	}
	if recErr.StatusCode() != 404 {
		t.Fatalf("missing nid status = %d, want 404", recErr.StatusCode())
	}
}

// GetNotificationBatch returns the closed nid range ascending and never a
// nil slice (an empty range marshals to []).
func TestGetNotificationBatchRangeAndOrdering(t *testing.T) {
	r := newNotifTestEnv(t)

	for _, title := range []string{"a", "b", "c", "d"} {
		nid := mustCreateNotif(t, r, title)
		if err := r.PostItem(nid, 1); err != nil {
			t.Fatalf("post %q: %v", title, err)
		}
	}

	batch, err := r.GetNotificationBatch(2, 3)
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	if len(*batch) != 2 || (*batch)[0].Nid != 2 || (*batch)[1].Nid != 3 {
		t.Fatalf("batch(2,3) = %+v, want nids [2 3]", *batch)
	}

	empty, err := r.GetNotificationBatch(9, 10)
	if err != nil {
		t.Fatalf("empty batch: %v", err)
	}
	if empty == nil || *empty == nil {
		t.Fatal("empty batch must not be a nil slice")
	}
	if len(*empty) != 0 {
		t.Fatalf("empty batch len = %d, want 0", len(*empty))
	}
}

// UpdateItem replaces the content fields but keeps server-owned columns
// (created_at / deleted_at / post_by / post_at) intact.
func TestUpdateItemPreservesServerOwnedColumns(t *testing.T) {
	r := newNotifTestEnv(t)

	nid := mustCreateNotif(t, r, "original")
	if err := r.PostItem(nid, 42); err != nil {
		t.Fatalf("post: %v", err)
	}
	rec, err := r.GetItemByNid(nid)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	origCreated := rec.CreatedAt
	origPostBy := rec.PostBy
	origPostAt := rec.PostAt

	updated := model.NotificationDTO{
		Markdown:     model.Markdown{Title: "edited", Content: "edited content"},
		Nid:          nid,
		TitlePreview: "edited",
		Levels:       consts.Levels{Emergence: consts.B, Importance: 5},
	}
	if err := r.UpdateItem(updated); err != nil {
		t.Fatalf("update: %v", err)
	}

	got, err := r.GetItemByNid(nid)
	if err != nil {
		t.Fatalf("re-get: %v", err)
	}
	if got.TitlePreview != "edited" || got.Md.Content != "edited content" {
		t.Fatalf("content not updated: %+v", got)
	}
	if got.Levels.Emergence != consts.B || got.Levels.Importance != 5 {
		t.Fatalf("levels not updated: %+v", got.Levels)
	}
	if !got.CreatedAt.Equal(origCreated) {
		t.Fatalf("created_at changed: %v -> %v", origCreated, got.CreatedAt)
	}
	if got.PostBy != origPostBy {
		t.Fatalf("post_by changed: %d -> %d", origPostBy, got.PostBy)
	}
	if got.PostAt != origPostAt {
		t.Fatalf("post_at changed: %d -> %d", origPostAt, got.PostAt)
	}
}

// PostItem stamps post_by with the publisher's uid and post_at with the
// unix time.
func TestPostItemStampsPostByAndPostAt(t *testing.T) {
	r := newNotifTestEnv(t)
	nid := mustCreateNotif(t, r, "draft")

	before := time.Now().Unix()
	if err := r.PostItem(nid, 42); err != nil {
		t.Fatalf("post: %v", err)
	}

	got, err := r.GetItemByNid(nid)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.PostBy != 42 {
		t.Fatalf("post_by = %d, want 42", got.PostBy)
	}
	if got.PostAt < uint(before) {
		t.Fatalf("post_at = %d, want >= %d", got.PostAt, before)
	}
}

func TestPostItemUnknownNidIs404(t *testing.T) {
	r := newNotifTestEnv(t)

	err := r.PostItem(99, 1)
	recErr, ok := errs.Easx[*errs.ErrDbRecord](err)
	if !ok || recErr.StatusCode() != 404 {
		t.Fatalf("expected 404 ErrDbRecord, got %v", err)
	}
}

// WithdrawItem clears the post stamp; the row itself stays retrievable.
func TestWithdrawItemClearsStamp(t *testing.T) {
	r := newNotifTestEnv(t)
	nid := mustCreateNotif(t, r, "posted")

	if err := r.PostItem(nid, 7); err != nil {
		t.Fatalf("post: %v", err)
	}
	if err := r.WithdrawItem(nid); err != nil {
		t.Fatalf("withdraw: %v", err)
	}

	got, err := r.GetItemByNid(nid)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.PostBy != 0 || got.PostAt != 0 {
		t.Fatalf("post stamp not cleared: post_by=%d post_at=%d", got.PostBy, got.PostAt)
	}
}

func TestWithdrawItemUnknownNidIs404(t *testing.T) {
	r := newNotifTestEnv(t)

	err := r.WithdrawItem(5)
	recErr, ok := errs.Easx[*errs.ErrDbRecord](err)
	if !ok || recErr.StatusCode() != 404 {
		t.Fatalf("expected 404 ErrDbRecord, got %v", err)
	}
}

// CreateItem always starts a notification as unposted: caller-provided post
// stamps are ignored.
func TestCreateItemZeroesPostStamp(t *testing.T) {
	r := newNotifTestEnv(t)

	n := model.NotificationDTO{
		Markdown:     model.Markdown{Title: "forged-stamp", Content: "content"},
		TitlePreview: "forged-stamp",
		PostBy:       7,
		PostAt:       12345,
	}
	nidPtr, err := r.CreateItem(n)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if nidPtr == nil || *nidPtr == 0 {
		t.Fatalf("CreateItem returned invalid nid: %v", nidPtr)
	}
	got, err := r.GetItemByNid(*nidPtr)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.PostBy != 0 || got.PostAt != 0 {
		t.Fatalf("post stamp must start zeroed: post_by=%d post_at=%d", got.PostBy, got.PostAt)
	}
}

// GetPostedItemByNid hides unposted and withdrawn rows behind the same
// 404-classified error as missing/deleted ones.
func TestGetPostedItemByNidHidesUnpostedAndWithdrawn(t *testing.T) {
	r := newNotifTestEnv(t)
	nid := mustCreateNotif(t, r, "draft")

	_, err := r.GetPostedItemByNid(nid)
	recErr, ok := errs.Easx[*errs.ErrDbRecord](err)
	if !ok || recErr.StatusCode() != 404 {
		t.Fatalf("unposted: expected 404 ErrDbRecord, got %v", err)
	}

	if err := r.PostItem(nid, 1); err != nil {
		t.Fatalf("post: %v", err)
	}
	if _, err := r.GetPostedItemByNid(nid); err != nil {
		t.Fatalf("posted must be visible: %v", err)
	}

	if err := r.WithdrawItem(nid); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	_, err = r.GetPostedItemByNid(nid)
	recErr, ok = errs.Easx[*errs.ErrDbRecord](err)
	if !ok || recErr.StatusCode() != 404 {
		t.Fatalf("withdrawn: expected 404 ErrDbRecord, got %v", err)
	}
}

// GetNotificationBatch only returns posted notifications; drafts and
// withdrawn ones are omitted from the range.
func TestGetNotificationBatchOmitsUnposted(t *testing.T) {
	r := newNotifTestEnv(t)
	mustCreateNotif(t, r, "draft")
	posted := mustCreateNotif(t, r, "posted")
	if err := r.PostItem(posted, 1); err != nil {
		t.Fatalf("post: %v", err)
	}

	batch, err := r.GetNotificationBatch(1, 2)
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	if len(*batch) != 1 || (*batch)[0].Nid != posted {
		t.Fatalf("batch(1,2) = %+v, want only nid %d", *batch, posted)
	}
}

// CreateItem persists Levels; the DTO carries it and the repo must not drop it.
func TestCreateItemPersistsLevels(t *testing.T) {
	r := newNotifTestEnv(t)

	n := model.NotificationDTO{
		Markdown:     model.Markdown{Title: "levels", Content: "content"},
		TitlePreview: "levels",
		Levels:       consts.Levels{Emergence: consts.A, Importance: 9},
	}
	nidPtr, err := r.CreateItem(n)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if nidPtr == nil || *nidPtr == 0 {
		t.Fatalf("CreateItem returned invalid nid: %v", nidPtr)
	}
	got, err := r.GetItemByNid(*nidPtr)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Levels.Emergence != consts.A || got.Levels.Importance != 9 {
		t.Fatalf("levels lost on create: %+v", got.Levels)
	}
}

// The nid returned by CreateItem is the real allocated nid: a fresh draft is
// not client-visible, and PostItem(returned nid) makes it retrievable.
func TestCreateItemReturnedNidIsPostable(t *testing.T) {
	r := newNotifTestEnv(t)

	n := model.NotificationDTO{
		Markdown:     model.Markdown{Title: "postable", Content: "content"},
		TitlePreview: "postable",
	}
	nidPtr, err := r.CreateItem(n)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if nidPtr == nil || *nidPtr == 0 {
		t.Fatalf("CreateItem returned invalid nid: %v", nidPtr)
	}
	nid := *nidPtr

	if _, err := r.GetPostedItemByNid(nid); err == nil {
		t.Fatal("fresh notification must not be posted")
	}
	if err := r.PostItem(nid, 42); err != nil {
		t.Fatalf("post returned nid %d: %v", nid, err)
	}
	got, err := r.GetPostedItemByNid(nid)
	if err != nil {
		t.Fatalf("get posted by returned nid: %v", err)
	}
	if got.Nid != nid || got.TitlePreview != "postable" || got.PostBy != 42 {
		t.Fatalf("unexpected notification: %+v", got)
	}
}
