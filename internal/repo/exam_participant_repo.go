package repo

import (
	"context"
	"errors"
	"strings"
	"time"

	"exam-theory/internal/model"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ExamParticipantRepo 考核场次考生名单快照数据访问层（操作 exam_theory_exam_participant）。
type ExamParticipantRepo struct {
	BaseRepo
}

// NewExamParticipantRepo 创建考生名单 Repository 实例。
func NewExamParticipantRepo(base *gorm.DB) *ExamParticipantRepo {
	return &ExamParticipantRepo{BaseRepo: NewBaseRepo(base)}
}

// ExamParticipantListFilter 考生名单分页查询条件。
type ExamParticipantListFilter struct {
	PageQuery
	ExamID   string // 所属考核场次 ID（必填）
	Keyword  string // 关键字（匹配姓名、证件号、考号、部门）
	DeptName string // 部门名称模糊筛选
}

// ParticipantAttemptBrief 考生在本场考核中的最新答卷状态摘要。
type ParticipantAttemptBrief struct {
	ParticipantID string   // 参试记录 ID
	AttemptID     string   // 最新答卷 ID
	Status        int16    // 答卷状态：0 未开考 / 1 进行中 / 2 已交卷 / 3 已作废
	Score         *float64 // 得分（已交卷时有值）
	LevelCode     string   // 评定等级代码
}

// List 按条件分页查询指定考核场次的考生名单快照。
func (r *ExamParticipantRepo) List(ctx context.Context, filter ExamParticipantListFilter) (*PageResult[model.ExamParticipant], error) {
	page, size, offset := filter.PageQuery.Normalize()
	q := r.DB(ctx).Model(&model.ExamParticipant{}).Where("exam_id = ?", filter.ExamID)

	if dept := strings.TrimSpace(filter.DeptName); dept != "" {
		like := LikePattern(dept)
		q = q.Where("LOWER(dept_name) LIKE ? ESCAPE '!'", like)
	}
	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		like := LikePattern(kw)
		q = q.Where(
			"LOWER(user_name) LIKE ? ESCAPE '!' OR LOWER(identity_no) LIKE ? ESCAPE '!' OR LOWER(user_code) LIKE ? ESCAPE '!' OR LOWER(dept_name) LIKE ? ESCAPE '!'",
			like, like, like, like,
		)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, err
	}

	list := make([]model.ExamParticipant, 0)
	if total > 0 {
		if err := q.Order("create_at ASC, participant_id ASC").Offset(offset).Limit(size).Find(&list).Error; err != nil {
			return nil, err
		}
	}
	return &PageResult[model.ExamParticipant]{
		List:     list,
		Total:    total,
		Page:     page,
		PageSize: size,
	}, nil
}

// ListByIDs 查询指定考核场次中给定 participant_id 集合对应的记录。
func (r *ExamParticipantRepo) ListByIDs(ctx context.Context, examID string, participantIDs []string) ([]model.ExamParticipant, error) {
	list := make([]model.ExamParticipant, 0)
	if len(participantIDs) == 0 {
		return list, nil
	}
	if err := r.DB(ctx).
		Where("exam_id = ? AND participant_id IN ?", examID, participantIDs).
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// FindExistingUserIDs 查询本场考核名单中已存在的 user_id 集合。
func (r *ExamParticipantRepo) FindExistingUserIDs(ctx context.Context, examID string, userIDs []string) (map[string]struct{}, error) {
	result := make(map[string]struct{})
	if len(userIDs) == 0 {
		return result, nil
	}
	var existed []string
	if err := r.DB(ctx).Model(&model.ExamParticipant{}).
		Where("exam_id = ? AND user_id <> '' AND user_id IN ?", examID, userIDs).
		Pluck("user_id", &existed).Error; err != nil {
		return nil, err
	}
	for _, id := range existed {
		result[id] = struct{}{}
	}
	return result, nil
}

// FindExistingIdentityNos 查询本场考核名单中已存在的证件号集合（统一大写键）。
func (r *ExamParticipantRepo) FindExistingIdentityNos(ctx context.Context, examID string, identityNos []string) (map[string]struct{}, error) {
	result := make(map[string]struct{})
	if len(identityNos) == 0 {
		return result, nil
	}
	upperList := make([]string, 0, len(identityNos))
	for _, idNo := range identityNos {
		if u := strings.ToUpper(strings.TrimSpace(idNo)); u != "" {
			upperList = append(upperList, u)
		}
	}
	if len(upperList) == 0 {
		return result, nil
	}
	var existed []string
	if err := r.DB(ctx).Model(&model.ExamParticipant{}).
		Where("exam_id = ? AND identity_no <> '' AND identity_no IN ?", examID, upperList).
		Pluck("identity_no", &existed).Error; err != nil {
		return nil, err
	}
	for _, idNo := range existed {
		result[strings.ToUpper(strings.TrimSpace(idNo))] = struct{}{}
	}
	return result, nil
}

// CreateInBatches 批量写入考生名单快照记录，自动补全 UUID、时间戳并将证件号统一转大写。
func (r *ExamParticipantRepo) CreateInBatches(ctx context.Context, items []model.ExamParticipant, batchSize int) error {
	if len(items) == 0 {
		return nil
	}
	if batchSize <= 0 {
		batchSize = 100
	}
	now := time.Now()
	for i := range items {
		if items[i].ParticipantID == "" {
			items[i].ParticipantID = uuid.NewString()
		}
		items[i].IdentityNo = strings.ToUpper(strings.TrimSpace(items[i].IdentityNo))
		if items[i].CreateAt.IsZero() {
			items[i].CreateAt = now
		}
		items[i].UpdateAt = now
	}
	return r.DB(ctx).CreateInBatches(items, batchSize).Error
}

// LockParticipantsByIDs 在事务内按 participant_id 升序锁定指定考核场次的考生名单记录。
func (r *ExamParticipantRepo) LockParticipantsByIDs(ctx context.Context, examID string, participantIDs []string) ([]model.ExamParticipant, error) {
	list := make([]model.ExamParticipant, 0)
	if len(participantIDs) == 0 {
		return list, nil
	}
	if err := r.DB(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("exam_id = ? AND participant_id IN ?", examID, participantIDs).
		Order("participant_id ASC").
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// LockAttemptsByParticipants 在事务内按 attempt_id 升序锁定指定考生在本场考核中的全部答卷行（含进行中/已交卷/已作废）。
func (r *ExamParticipantRepo) LockAttemptsByParticipants(ctx context.Context, examID string, participantIDs []string) ([]model.Attempt, error) {
	list := make([]model.Attempt, 0)
	if len(participantIDs) == 0 {
		return list, nil
	}
	if err := r.DB(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("exam_id = ? AND participant_id IN ?", examID, participantIDs).
		Order("attempt_id ASC").
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// DeleteLockedRunningAttempts 清理已锁定的进行中答卷及其题目明细（附带 status=1 条件做二次保护），返回实际清理份数。
func (r *ExamParticipantRepo) DeleteLockedRunningAttempts(ctx context.Context, runningAttemptIDs []string) (int, error) {
	if len(runningAttemptIDs) == 0 {
		return 0, nil
	}
	if err := r.DB(ctx).Where("attempt_id IN ?", runningAttemptIDs).Delete(&model.AttemptQuestion{}).Error; err != nil {
		return 0, err
	}
	res := r.DB(ctx).
		Where("attempt_id IN ? AND status = ?", runningAttemptIDs, model.AttemptStatusRunning).
		Delete(&model.Attempt{})
	if res.Error != nil {
		return 0, res.Error
	}
	return int(res.RowsAffected), nil
}

// DeleteByIDs 批量删除指定考核场次的考生名单记录。
func (r *ExamParticipantRepo) DeleteByIDs(ctx context.Context, examID string, participantIDs []string) error {
	if len(participantIDs) == 0 {
		return nil
	}
	return r.DB(ctx).
		Where("exam_id = ? AND participant_id IN ?", examID, participantIDs).
		Delete(&model.ExamParticipant{}).Error
}

// CountSubmittedAttemptsByParticipants 统计指定考生在本场考核中已交卷（status=2）的答卷数量。
func (r *ExamParticipantRepo) CountSubmittedAttemptsByParticipants(ctx context.Context, examID string, participantIDs []string) (map[string]int, error) {
	counts := make(map[string]int)
	if len(participantIDs) == 0 {
		return counts, nil
	}
	var rows []struct {
		ParticipantID string `gorm:"column:participant_id"`
		Cnt           int    `gorm:"column:cnt"`
	}
	if err := r.DB(ctx).Model(&model.Attempt{}).
		Select("participant_id, COUNT(1) AS cnt").
		Where("exam_id = ? AND participant_id IN ? AND status = ?", examID, participantIDs, model.AttemptStatusSubmitted).
		Group("participant_id").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		counts[row.ParticipantID] = row.Cnt
	}
	return counts, nil
}

// DeleteRunningAttemptsByParticipants 清理指定考生在本场考核中尚未交卷的进行中答卷及答卷题目明细，返回清理的答卷数。
func (r *ExamParticipantRepo) DeleteRunningAttemptsByParticipants(ctx context.Context, examID string, participantIDs []string) (int, error) {
	if len(participantIDs) == 0 {
		return 0, nil
	}
	var attemptIDs []string
	if err := r.DB(ctx).Model(&model.Attempt{}).
		Where("exam_id = ? AND participant_id IN ? AND status = ?", examID, participantIDs, model.AttemptStatusRunning).
		Pluck("attempt_id", &attemptIDs).Error; err != nil {
		return 0, err
	}
	if len(attemptIDs) == 0 {
		return 0, nil
	}
	if err := r.DB(ctx).Where("attempt_id IN ?", attemptIDs).Delete(&model.AttemptQuestion{}).Error; err != nil {
		return 0, err
	}
	if err := r.DB(ctx).Where("attempt_id IN ?", attemptIDs).Delete(&model.Attempt{}).Error; err != nil {
		return 0, err
	}
	return len(attemptIDs), nil
}

// MapLatestAttemptStatusByParticipants 批量查询本场考核中各考生的最新答卷状态（按创建时间倒序取最新一条）。
func (r *ExamParticipantRepo) MapLatestAttemptStatusByParticipants(ctx context.Context, examID string, participantIDs []string) (map[string]ParticipantAttemptBrief, error) {
	result := make(map[string]ParticipantAttemptBrief, len(participantIDs))
	if len(participantIDs) == 0 {
		return result, nil
	}
	var attempts []model.Attempt
	if err := r.DB(ctx).
		Select("attempt_id, participant_id, status, score, level_code, create_at").
		Where("exam_id = ? AND participant_id IN ?", examID, participantIDs).
		Order("create_at DESC, attempt_id DESC").
		Find(&attempts).Error; err != nil {
		return nil, err
	}
	for _, a := range attempts {
		if _, exists := result[a.ParticipantID]; exists {
			continue
		}
		result[a.ParticipantID] = ParticipantAttemptBrief{
			ParticipantID: a.ParticipantID,
			AttemptID:     a.AttemptID,
			Status:        a.Status,
			Score:         a.Score,
			LevelCode:     a.LevelCode,
		}
	}
	return result, nil
}

// FindByExamAndPrincipal 按考核 ID 与用户身份（优先 user_id，兼容 identity_no）查询参试记录。
func (r *ExamParticipantRepo) FindByExamAndPrincipal(ctx context.Context, examID, userID, identityNo string) (*model.ExamParticipant, error) {
	return r.findByExamAndPrincipal(ctx, examID, userID, identityNo, false)
}

// FindByExamAndPrincipalForUpdate 加行锁查询当前登录人在指定考核中的参试记录。
func (r *ExamParticipantRepo) FindByExamAndPrincipalForUpdate(ctx context.Context, examID, userID, identityNo string) (*model.ExamParticipant, error) {
	return r.findByExamAndPrincipal(ctx, examID, userID, identityNo, true)
}

func (r *ExamParticipantRepo) findByExamAndPrincipal(ctx context.Context, examID, userID, identityNo string, forUpdate bool) (*model.ExamParticipant, error) {
	userID = strings.TrimSpace(userID)
	upperID := strings.ToUpper(strings.TrimSpace(identityNo))
	if userID == "" && upperID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	queryOne := func(cond string, arg string) (*model.ExamParticipant, error) {
		q := r.DB(ctx).Model(&model.ExamParticipant{}).Where("exam_id = ? AND "+cond, examID, arg)
		if forUpdate {
			q = q.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		var p model.ExamParticipant
		if err := q.Order("create_at ASC, participant_id ASC").First(&p).Error; err != nil {
			return nil, err
		}
		return &p, nil
	}

	if userID != "" {
		p, err := queryOne("user_id = ?", userID)
		if err == nil {
			return p, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}
	if upperID != "" {
		return queryOne("identity_no = ?", upperID)
	}
	return nil, gorm.ErrRecordNotFound
}

// CreateOne 新增单条参试记录（用于 open 准入模式扫码自动补录）。
func (r *ExamParticipantRepo) CreateOne(ctx context.Context, p *model.ExamParticipant) error {
	now := time.Now()
	if p.ParticipantID == "" {
		p.ParticipantID = uuid.NewString()
	}
	p.IdentityNo = strings.ToUpper(strings.TrimSpace(p.IdentityNo))
	if p.CreateAt.IsZero() {
		p.CreateAt = now
	}
	p.UpdateAt = now
	return r.DB(ctx).Create(p).Error
}

// BindUserID 将按证件号预导入的参试记录补绑到当前登录用户的 user_id。
func (r *ExamParticipantRepo) BindUserID(ctx context.Context, participantID, userID string) error {
	return r.DB(ctx).Model(&model.ExamParticipant{}).
		Where("participant_id = ?", participantID).
		Updates(map[string]any{
			"user_id":   strings.TrimSpace(userID),
			"update_at": time.Now(),
		}).Error
}

// ListByPrincipal 查询当前登录用户已加入名单的全部参试记录（匹配 user_id 或 identity_no）。
func (r *ExamParticipantRepo) ListByPrincipal(ctx context.Context, userID, identityNo string) ([]model.ExamParticipant, error) {
	userID = strings.TrimSpace(userID)
	upperID := strings.ToUpper(strings.TrimSpace(identityNo))
	list := make([]model.ExamParticipant, 0)
	if userID == "" && upperID == "" {
		return list, nil
	}
	q := r.DB(ctx).Model(&model.ExamParticipant{})
	switch {
	case userID != "" && upperID != "":
		q = q.Where("user_id = ? OR identity_no = ?", userID, upperID)
	case userID != "":
		q = q.Where("user_id = ?", userID)
	default:
		q = q.Where("identity_no = ?", upperID)
	}
	if err := q.Order("create_at ASC, participant_id ASC").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}
