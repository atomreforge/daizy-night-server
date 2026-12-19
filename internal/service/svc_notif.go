package service

import (
	"fmt"
	"net/http"
	"strconv"

	abstract "github.com/atomreforge/daizy-night-server/internal/abstract/interface"
	"github.com/atomreforge/daizy-night-server/internal/consts"
	"github.com/atomreforge/daizy-night-server/internal/dbware"
	"github.com/atomreforge/daizy-night-server/internal/errs"
	"github.com/atomreforge/daizy-night-server/internal/model"
)

var _ abstract.InterfaceServiceNotification = (*ServiceNotification)(nil)

type ServiceNotification struct {
	RepoNotification *dbware.RepoNotification
}

func NewServiceNotification(repoNotification *dbware.RepoNotification) *ServiceNotification {
	return &ServiceNotification{
		RepoNotification: repoNotification,
	}
}

func (s *ServiceNotification) CreateNotification(dto model.NotificationDTO) (*uint, error) {
	nid, err := s.RepoNotification.CreateItem(dto)
	if err != nil {
		return nil, err
	}
	return nid, nil
}

func (s *ServiceNotification) RemoveNotification(nid uint) error {
	return s.RepoNotification.RemoveItem(nid)
}

func (s *ServiceNotification) UpdateNotification(dto model.NotificationDTO) error {
	return s.RepoNotification.UpdateItem(dto)
}

// PostNotification stamps the notification as posted: `PostBy` records the
// acting publisher's uid (from the jwt claims) and `PostAt` the unix time.
func (s *ServiceNotification) PostNotification(nid uint, postBy uint) error {
	return s.RepoNotification.PostItem(nid, postBy)
}

// WithdrawNotification unpublishes a posted notification by clearing its
// post stamp; the notification itself stays in the repo.
func (s *ServiceNotification) WithdrawNotification(nid uint) error {
	return s.RepoNotification.WithdrawItem(nid)
}

// DeleteNotification soft-deletes a notification; its nid is never reused.
func (s *ServiceNotification) DeleteNotification(nid uint) error {
	return s.RepoNotification.RemoveItem(nid)
}

// GetNotificationSingleByNid is the raw lookup (internal/admin view): it
// returns the record regardless of its post state. Client-facing reads must
// go through GetPostedNotificationSingleByNid instead.
func (s *ServiceNotification) GetNotificationSingleByNid(nid uint) (*model.NotificationDTO, error) {
	// get latest nid from repo
	nidLatest, err := s.GetLatestNotificationNid()
	if err != nil {
		return nil, err
	}

	// compare nid & nidLatest(in repo)
	if nid > nidLatest {
		return nil, errs.BuildErrValidation(
			errs.ValidationKeyBadValue,
			http.StatusBadRequest,
			string(consts.JsonExprNid),
			strconv.FormatUint(uint64(nid), 10),
		)
	}

	// formal query
	n, err := s.RepoNotification.GetItemByNid(nid)
	if err != nil {
		return nil, err
	}

	// build dto from model
	dto := model.TransNotificationModel2DTO(n)

	// return
	return dto, nil
}

// GetPostedNotificationSingleByNid returns a posted notification by nid.
// Unposted/withdrawn rows are invisible to clients and map to the same 404 as
// a missing/deleted one (see RepoNotification.GetPostedItemByNid).
func (s *ServiceNotification) GetPostedNotificationSingleByNid(nid uint) (*model.NotificationDTO, error) {
	// check latest nid;
	nidLatest, err := s.GetLatestNotificationNid()
	if err != nil {
		return nil, err
	}

	// nid must be a strictly positive value within the allocated range
	if nid == 0 || nid > nidLatest {
		return nil, errs.BuildErrValidation(
			errs.ValidationKeyBadValue,
			http.StatusBadRequest,
			string(consts.JsonExprNid),
			strconv.FormatUint(uint64(nid), 10),
		)
	}

	// formal query;
	n, err := s.RepoNotification.GetPostedItemByNid(nid)
	if err != nil {
		return nil, err
	}

	// build dto from model;
	dto := model.TransNotificationModel2DTO(n)
	// return
	return dto, nil
}

func (s *ServiceNotification) GetNotificationBatchByNid(nidBegin uint, nidEnd uint) (*[]model.NotificationDTO, error) {
	// validate; nid is a strictly positive, monotonic integer, so zero is
	// never a valid bound and begin must stay strictly below end
	if nidBegin == 0 || nidEnd == 0 || nidBegin >= nidEnd {
		return nil, errs.BuildErrValidation(
			errs.ValidationKeyBadRange,
			http.StatusBadRequest,
			string(consts.UiExprNid),
			fmt.Sprintf("%d, %d", nidBegin, nidEnd),
		)
	}

	// formal query
	batch, err := s.RepoNotification.GetNotificationBatch(nidBegin, nidEnd)
	if err != nil {
		return nil, err
	}

	// build dto from model
	batchDTO := model.TransNotificationBatchModel2DTO(batch)

	// return
	return batchDTO, nil
}

// get true latest nid;
func (s *ServiceNotification) GetLatestNotificationNid() (uint, error) {
	latestNid, err := s.RepoNotification.GetLatestNotificationNid()
	if err != nil {
		return 0, err
	}
	return latestNid, nil
}

// get latest posted nid; for biz;
func (s *ServiceNotification) GetLatestPostedNotificationNid() (uint, error) {
	latestNid, err := s.RepoNotification.GetLatestPostedNotificationNid()
	if err != nil {
		return 0, err
	}
	return latestNid, nil
}

// GetNotificationBatchUpdate returns every posted notification strictly after
// the client's `clientLatestNid`, up to the server's latest posted one.
// Unposted/withdrawn notifications are omitted, so the result may contain nid
// gaps. With monotonic
// nid allocation the nid ordering equals the creation ordering, so a numeric
// window is a faithful delta. `clientLatestNid == 0` means the client holds
// nothing and yields the full history; a client that is already up-to-date
// (or ahead, e.g. after server-side removals) gets a 400 UnnecessaryBiz
// reply instead of an empty payload.
func (s *ServiceNotification) GetNotificationBatchUpdate(clientLatestNid uint) (*[]model.NotificationDTO, error) {
	// server-side latest nid; 0 when the repo is empty
	repoLatestNid, err := s.RepoNotification.GetLatestPostedNotificationNid()
	if err != nil {
		return nil, err
	}

	// nothing newer exists for the client
	if clientLatestNid >= repoLatestNid {
		return nil, errs.BuildErrUnnecBiz(
			errs.UnnecBizNidAlreadyLatest,
			http.StatusBadRequest,
			string(consts.UiExprNid),
		)
	}

	// strictly after the client's nid
	batch, err := s.RepoNotification.GetNotificationBatch(clientLatestNid+1, repoLatestNid)
	if err != nil {
		return nil, err
	}

	// build dto from model
	batchDTO := model.TransNotificationBatchModel2DTO(batch)

	return batchDTO, nil
}
