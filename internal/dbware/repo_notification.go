package dbware

import (
	"errors"
	"net/http"
	"time"

	abstract "github.com/atomreforge/daizy-night-server/internal/abstract/interface"
	"github.com/atomreforge/daizy-night-server/internal/consts"
	"github.com/atomreforge/daizy-night-server/internal/errs"
	"github.com/atomreforge/daizy-night-server/internal/model"
	"gorm.io/gorm"
)

var _ abstract.InterfaceRepoNotification = (*RepoNotification)(nil)

// maybe we should use a separate table for posted notif;
// or furthermore, use account-specifc notif table for each user/group?

type RepoNotification struct {
	pDB abstract.InterfaceProviderDB
}

func NewRepoNotification(pDB abstract.InterfaceProviderDB) *RepoNotification {
	return &RepoNotification{pDB: pDB}
}

// CreateItem inserts a notification.
//
// `Nid` is always server-allocated:
// a strictly positive, monotonically increasing integer (COALESCE(MAX(nid),0)+1,
// taken over every row — soft-deleted included — so the nid of a removed
// notification is never reused). Nid starts at 1 and is never zero; any
// caller-provided `Nid` is ignored and overwritten. SQLite serializes writes,
// so the in-transaction MAX+1 allocation is race-free.
//
// `PostAt` & `PostBy` will be set to zero on creation; will be stamped when the notif is posted.
func (r *RepoNotification) CreateItem(dto model.NotificationDTO) (*uint, error) {
	var nid uint
	err := r.pDB.DB().Transaction(func(tx *gorm.DB) error {
		// build notif and set zero: nid is server-allocated and post stamps are
		// only set when the notification is posted
		n := model.TransNotificationDTO2Model(&dto)
		n.Nid = 0
		n.PostBy = 0
		n.PostAt = 0

		// allocate next nid
		var nextNid uint
		if err := tx.Raw(`SELECT COALESCE(MAX(nid), 0) + 1 FROM notifications`).Scan(&nextNid).Error; err != nil {
			return err
		}
		n.Nid = nextNid
		if err := tx.Create(n).Error; err != nil {
			return err
		}
		nid = n.Nid
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &nid, nil
}

// wait for fix: to require a withdraw-first before a delete for a posted notif.
func (r *RepoNotification) RemoveItem(nid uint) error {
	return r.pDB.DB().Transaction(func(tx *gorm.DB) error {
		return tx.Where("nid = ?", nid).
			Delete(&model.Notification{}).Error
	})
}

// PostItem stamps a notification as posted: `PostBy` records the acting
// publisher's uid and `PostAt` the unix timestamp. Unknown or soft-deleted
// nids map to a 404-classified error.
func (r *RepoNotification) PostItem(nid uint, postBy uint) error {
	res := r.pDB.DB().Model(&model.Notification{}).
		Where("nid = ?", nid).
		Updates(map[string]any{
			"post_by": postBy,
			"post_at": uint(time.Now().Unix()),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errs.BuildErrDbRecord(
			errs.DbRecordNotFound,
			http.StatusNotFound,
			string(consts.ExprNotificationItem),
		)
	}
	return nil
}

// WithdrawItem unpublishes a posted notification by clearing its post stamp
// (post_by/post_at back to zero); the row itself stays. Unknown or
// soft-deleted nids map to a 404-classified error.
func (r *RepoNotification) WithdrawItem(nid uint) error {
	res := r.pDB.DB().Model(&model.Notification{}).
		Where("nid = ?", nid).
		Updates(map[string]any{
			"post_by": 0,
			"post_at": 0,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errs.BuildErrDbRecord(
			errs.DbRecordNotFound,
			http.StatusNotFound,
			string(consts.ExprNotificationItem),
		)
	}
	return nil
}

// wait for fix: should warn or block a delete of a posted notif (require withdraw-first);
func (r *RepoNotification) UpdateItem(dto model.NotificationDTO) error {
	rec, err := r.GetItemByNid(dto.Nid)
	if err != nil {
		return err
	}

	// build model from dto; the dto carries no server-owned fields, so the
	// persisted stamps/metadata are copied over from the existing record
	n := model.TransNotificationDTO2Model(&dto)
	n.ID = rec.ID
	n.PostAt = rec.PostAt
	n.PostBy = rec.PostBy
	n.CreatedAt = rec.CreatedAt
	n.DeletedAt = rec.DeletedAt

	return r.pDB.DB().Transaction(func(tx *gorm.DB) error {
		return tx.Model(&rec).Save(n).Error
	})
}

func (r *RepoNotification) GetItemByNid(nid uint) (*model.Notification, error) {
	var n model.Notification
	res := r.pDB.ReadDB().Where("nid = ?", nid).First(&n)
	if res.Error != nil {
		if errors.Is(res.Error, gorm.ErrRecordNotFound) {
			return nil, errs.BuildErrDbRecord(
				errs.DbRecordNotFound,
				http.StatusNotFound,
				string(consts.ExprNotificationItem),
			)
		}
		return nil, res.Error
	}
	return &n, nil
}

// GetPostedItemByNid looks a notification up by nid and returns it only
// when it is posted. Missing, soft-deleted, unposted and withdrawn rows all
// map to a 404-classified error so a reader cannot tell them apart.
func (r *RepoNotification) GetPostedItemByNid(nid uint) (*model.Notification, error) {
	var n model.Notification
	res := r.pDB.ReadDB().Where("nid = ?", nid).First(&n)
	if res.Error != nil {
		if errors.Is(res.Error, gorm.ErrRecordNotFound) {
			return nil, errs.BuildErrDbRecord(
				errs.DbRecordNotFound,
				http.StatusNotFound,
				string(consts.ExprNotificationItem),
			)
		}
		return nil, res.Error
	}
	if n.PostAt == 0 {
		return nil, errs.BuildErrDbRecord(
			errs.DbRecordConcealed,
			http.StatusNotFound,
			string(consts.ExprNotificationItem),
		)
	}
	return &n, nil
}

// get latest `nid` in repo; with monotonic nid allocation the greatest live
// nid is simply the greatest one (soft-deleted rows are excluded by gorm)
//
// also consider unposted or withdrawn notif:
// this func always returns the true latest nid,
// for biz like "get all notif since last seen nid" the caller must deal with unposted/withdrawn notif itself.
// so we ask require admin permission to call this func?;
func (r *RepoNotification) GetLatestNotificationNid() (uint, error) {
	var n model.Notification
	res := r.pDB.ReadDB().Order("nid DESC").First(&n)
	if res.Error != nil {
		if errors.Is(res.Error, gorm.ErrRecordNotFound) {
			return 0, nil
		} else {
			return 0, errs.BuildErrDbRecord(
				errs.DbRecordNotFound,
				http.StatusInternalServerError,
				string(consts.ExprNotificationItem))
		}
	}
	return n.Nid, nil
}

// for biz use: to get the latest posted notif's nid;
// unposted/withdrawn ones are ignored; if no posted notif exists, returns 0.
func (r *RepoNotification) GetLatestPostedNotificationNid() (uint, error) {
	var n model.Notification
	res := r.pDB.ReadDB().Where("post_at != 0").Order("nid DESC").First(&n)
	if res.Error != nil {
		if errors.Is(res.Error, gorm.ErrRecordNotFound) {
			return 0, nil
		} else {
			return 0, errs.BuildErrDbRecord(
				errs.DbRecordNotFound,
				http.StatusInternalServerError,
				string(consts.ExprNotificationItem))
		}
	}
	return n.Nid, nil
}

// GetNotificationBatch fetches posted notifications whose `nid` lies in the
// closed range [nidBegin, nidEnd], ascending by nid. Unposted/withdrawn
// notifications are invisible to clients and are omitted. The returned
// slice is never nil, so an empty result marshals to `[]` rather than `null`.
func (r *RepoNotification) GetNotificationBatch(nidBegin, nidEnd uint) (*[]model.Notification, error) {
	batch := []model.Notification{}

	res := r.pDB.ReadDB().
		Where("nid >= ? AND nid <= ? AND post_at != 0", nidBegin, nidEnd).
		Order("nid ASC").
		Find(&batch)
	if res.Error != nil {
		return nil, res.Error
	}
	return &batch, nil
}
