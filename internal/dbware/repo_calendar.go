package dbware

import (
	"errors"
	"net/http"

	abstract "github.com/atomreforge/daizy-night-server/internal/abstract/interface"
	"github.com/atomreforge/daizy-night-server/internal/consts"
	"github.com/atomreforge/daizy-night-server/internal/errs"
	"github.com/atomreforge/daizy-night-server/internal/model"
	"github.com/atomreforge/daizy-night-server/internal/utils"

	"gorm.io/gorm"
)

var _ abstract.InterfaceRepoCalendar = (*RepoCalendar)(nil)

// maxGenIDAttempts bounds the retry loop for the rare collision of the
// random 7-digit business id.
const maxGenIDAttempts = 5

type RepoCalendar struct {
	pDB abstract.InterfaceProviderDB
}

func NewRepoCalendar(pDB abstract.InterfaceProviderDB) *RepoCalendar {
	return &RepoCalendar{pDB: pDB}
}

func (r *RepoCalendar) RecordNewCalendar(b *model.CalendarTable) error {
	return r.pDB.DB().Transaction(func(tx *gorm.DB) error {
		// single calendar per user
		var count int64
		if err := tx.Model(&model.CalendarTable{}).Where("user_id = ?", b.UserID).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return errs.BuildErrValidation(errs.ValidationKeyDuplicatedValue, http.StatusBadRequest, string(consts.ExprUserID), string(consts.UiExprCalendar))
		}
		// a soft-deleted calendar still occupies the unique user_id slot;
		// purge it (and its items) so a removed calendar can be recreated
		if err := purgeDeletedCalendars(tx, b.UserID); err != nil {
			return err
		}
		return createCalendar(tx, b)
	})
}

func (r *RepoCalendar) GetCalendarByUid(uid uint) (*model.CalendarTable, error) {
	var rec model.CalendarTable
	res := r.pDB.ReadDB().
		Preload("Records", func(db *gorm.DB) *gorm.DB { return db.Order("weekday ASC, start_min ASC") }).
		Where("user_id = ?", uid).First(&rec)
	if res.Error != nil {
		if errors.Is(res.Error, gorm.ErrRecordNotFound) {
			return nil, errs.BuildErrDbRecord(errs.DbRecordNotFound, http.StatusNotFound, string(consts.UiExprCalendar))
		}
		return nil, res.Error
	}
	return &rec, nil
}

// UpdateCalendar performs a full replacement of the user's timetable and
// auto looks up the row by uid; the row is created on first use, so a PUT
// never has to branch between create and update.
func (r *RepoCalendar) UpdateCalendar(b *model.CalendarTable) error {
	return r.pDB.DB().Transaction(func(tx *gorm.DB) error {
		var cur model.CalendarTable
		err := tx.Where("user_id = ?", b.UserID).First(&cur).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// a soft-deleted calendar still occupies the unique user_id slot;
			// purge it (and its items) so a removed calendar can be recreated
			if err := purgeDeletedCalendars(tx, b.UserID); err != nil {
				return err
			}
			return createCalendar(tx, b)
		}
		if err != nil {
			return err
		}

		// persist the calendar-level roaming columns: the item swap below
		// never touches the calendar row itself, and PUT is a full
		// replacement, so omitted roaming must clear the stored values
		// (map updates write zero values, struct updates would skip them).
		if err := tx.Model(&cur).Updates(map[string]any{
			"description": b.Description,
			"annotation":  b.Annotation,
		}).Error; err != nil {
			return err
		}

		// swap the stored items for b.Records
		if err := tx.Where("calendar_id = ?", cur.CalendarID).Delete(&model.CalendarItem{}).Error; err != nil {
			return err
		}
		items := make([]model.CalendarItem, 0, len(b.Records))
		for _, it := range b.Records {
			it.ID = 0 // never reuse soft-deleted primary keys
			it.CalendarID = cur.CalendarID
			items = append(items, it)
		}
		if len(items) > 0 {
			return tx.Create(&items).Error
		}
		return nil
	})
}

// RemoveCalendarByUid removes the user's calendar together with its items
// (soft delete; the sqlite foreign-key pragma is off, so a db-level
// CASCADE would never fire). idempotent: succeeds when none exists.
func (r *RepoCalendar) RemoveCalendarByUid(uid uint) error {
	return r.pDB.DB().Transaction(func(tx *gorm.DB) error {
		var cur model.CalendarTable
		err := tx.Where("user_id = ?", uid).First(&cur).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := tx.Where("calendar_id = ?", cur.CalendarID).Delete(&model.CalendarItem{}).Error; err != nil {
			return err
		}
		return tx.Delete(&cur).Error
	})
}

// RemoveCalendarByModel removes by primary key, cascading the items.
func (r *RepoCalendar) RemoveCalendarByModel(b *model.CalendarTable) error {
	if b == nil || b.ID == 0 {
		return errs.BuildErrDbRecord(errs.DbRecordNotFound, http.StatusBadRequest, string(consts.UiExprCalendar))
	}
	return r.pDB.DB().Transaction(func(tx *gorm.DB) error {
		var cur model.CalendarTable
		if err := tx.First(&cur, b.ID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		if err := tx.Where("calendar_id = ?", cur.CalendarID).Delete(&model.CalendarItem{}).Error; err != nil {
			return err
		}
		return tx.Delete(&cur).Error
	})
}

// purgeDeletedCalendars hard-deletes the user's soft-deleted calendars and their
// items. Soft-deleted rows still hold the unique user_id index, which otherwise
// blocks creating a new calendar after DELETE (textbook "delete then PUT" fails).
func purgeDeletedCalendars(tx *gorm.DB, uid uint) error {
	var calendarIDs []uint
	if err := tx.Unscoped().Model(&model.CalendarTable{}).
		Where("user_id = ? AND deleted_at IS NOT NULL", uid).
		Pluck("calendar_id", &calendarIDs).Error; err != nil {
		return err
	}
	if len(calendarIDs) > 0 {
		if err := tx.Unscoped().
			Where("calendar_id IN ?", calendarIDs).
			Delete(&model.CalendarItem{}).Error; err != nil {
			return err
		}
	}
	return tx.Unscoped().
		Where("user_id = ? AND deleted_at IS NOT NULL", uid).
		Delete(&model.CalendarTable{}).Error
}

// createCalendar generates the business id (same recipe as CreateUser) and
// inserts the calendar row plus its items. A duplicate-key error is attributed
// before retrying: only a calendar_id collision is retried, while an active
// calendar already owned by the user is reported as such instead of looping.
func createCalendar(tx *gorm.DB, b *model.CalendarTable) error {
	for i := 0; i < maxGenIDAttempts; i++ {
		id, err := utils.GenRandID()
		if err != nil {
			return err
		}
		b.CalendarID = id

		err = tx.Create(b).Error
		if err == nil {
			return nil
		}
		if !errors.Is(err, gorm.ErrDuplicatedKey) {
			return err
		}

		// attribute: an active calendar of this user means user_id collided
		var active int64
		if qerr := tx.Model(&model.CalendarTable{}).
			Where("user_id = ?", b.UserID).Count(&active).Error; qerr != nil {
			return qerr
		}
		if active > 0 {
			return errs.BuildErrValidation(errs.ValidationKeyDuplicatedValue, http.StatusBadRequest, string(consts.ExprUserID), string(consts.UiExprCalendar))
		}
		// otherwise the random calendar_id collided: retry with a new one
	}
	return errs.BuildErrValidation(errs.ValidationKeyDuplicatedValue, http.StatusInternalServerError, "calendar_id", "")
}
