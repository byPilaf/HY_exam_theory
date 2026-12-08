package repo

import (
	"context"
	"strings"
	"time"

	"exam-theory/internal/model"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ExamRepo 独立考核场次数据访问层（操作 exam_theory_exam 及答卷/名单关联统计）。
type ExamRepo struct {
	BaseRepo
}

// NewExamRepo 创建考核场次 Repository 实例。
func NewExamRepo(base *gorm.DB) *ExamRepo {
	return &ExamRepo{BaseRepo: NewBaseRepo(base)}
}

// ExamListFilter 考核场次列表筛选与分页条件。
type ExamListFilter struct {
	PageQuery
	Keyword    string // 关键字（匹配考核名称、说明、入口短码）
	PaperID    string // 绑定试卷 ID 筛选
	AccessMode string // 准入模式筛选：whitelist / open
	IsOpen     *bool  // 开放状态筛选（nil 表示不限）
}

// ExamAttemptStats 单个考核场次的答卷统计摘要。
type ExamAttemptStats struct {
	TotalCount     int // 全部答卷数（含已作废）
	RunningCount   int // 进行中答卷数（status=1）
	SubmittedCount int // 已交卷答卷数（status=2）
	VoidedCount    int // 已作废答卷数（status=3）
}

// GetByID 按主键查询未软删考核场次。
func (r *ExamRepo) GetByID(ctx context.Context, examID string) (*model.Exam, error) {
	var exam model.Exam
	if err := r.DB(ctx).Where("exam_id = ? AND delete_at IS NULL", examID).First(&exam).Error; err != nil {
		return nil, err
	}
	return &exam, nil
}

// ListByIDs 批量按主键查询未软删考核场次。
func (r *ExamRepo) ListByIDs(ctx context.Context, examIDs []string) ([]model.Exam, error) {
	list := make([]model.Exam, 0)
	if len(examIDs) == 0 {
		return list, nil
	}
	if err := r.DB(ctx).
		Where("exam_id IN ? AND delete_at IS NULL", examIDs).
		Order("create_at DESC, exam_id ASC").
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// GetByIDForUpdate 加行锁查询未软删考核场次（用于编辑、删除、刷新短码及名单变更互斥）。
func (r *ExamRepo) GetByIDForUpdate(ctx context.Context, examID string) (*model.Exam, error) {
	var exam model.Exam
	if err := r.DB(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("exam_id = ? AND delete_at IS NULL", examID).
		First(&exam).Error; err != nil {
		return nil, err
	}
	return &exam, nil
}

// GetByEntryCode 按扫码入口短码查询未软删考核场次。
func (r *ExamRepo) GetByEntryCode(ctx context.Context, entryCode string) (*model.Exam, error) {
	var exam model.Exam
	if err := r.DB(ctx).
		Where("entry_code = ? AND delete_at IS NULL", strings.ToUpper(strings.TrimSpace(entryCode))).
		First(&exam).Error; err != nil {
		return nil, err
	}
	return &exam, nil
}

// ExistsByTitle 检查未软删考核场次中是否存在同名记录（可排除指定 examID）。
func (r *ExamRepo) ExistsByTitle(ctx context.Context, title, excludeExamID string) (bool, error) {
	q := r.DB(ctx).Model(&model.Exam{}).Where("delete_at IS NULL AND title = ?", strings.TrimSpace(title))
	if excludeExamID != "" {
		q = q.Where("exam_id <> ?", excludeExamID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// ExistsByEntryCode 检查入口短码是否已被占用（含已软删记录，匹配全局唯一索引 uk_et_exam_entry_code）。
func (r *ExamRepo) ExistsByEntryCode(ctx context.Context, entryCode string) (bool, error) {
	var count int64
	if err := r.DB(ctx).Model(&model.Exam{}).
		Where("entry_code = ?", strings.ToUpper(strings.TrimSpace(entryCode))).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// List 按筛选条件分页查询未软删考核场次列表。
func (r *ExamRepo) List(ctx context.Context, filter ExamListFilter) (*PageResult[model.Exam], error) {
	page, size, offset := filter.PageQuery.Normalize()
	q := r.DB(ctx).Model(&model.Exam{}).Where("delete_at IS NULL")

	if paperID := strings.TrimSpace(filter.PaperID); paperID != "" {
		q = q.Where("paper_id = ?", paperID)
	}
	if mode := strings.TrimSpace(filter.AccessMode); mode != "" {
		q = q.Where("access_mode = ?", mode)
	}
	if filter.IsOpen != nil {
		q = q.Where("is_open = ?", *filter.IsOpen)
	}
	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		like := LikePattern(kw)
		q = q.Where(
			"LOWER(title) LIKE ? ESCAPE '!' OR LOWER(description) LIKE ? ESCAPE '!' OR LOWER(entry_code) LIKE ? ESCAPE '!'",
			like, like, like,
		)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, err
	}

	list := make([]model.Exam, 0)
	if total > 0 {
		if err := q.Order("create_at DESC, exam_id ASC").Offset(offset).Limit(size).Find(&list).Error; err != nil {
			return nil, err
		}
	}
	return &PageResult[model.Exam]{
		List:     list,
		Total:    total,
		Page:     page,
		PageSize: size,
	}, nil
}

// Create 新增考核场次，自动补全 UUID 与时间戳。
func (r *ExamRepo) Create(ctx context.Context, exam *model.Exam) error {
	now := time.Now()
	if exam.ExamID == "" {
		exam.ExamID = uuid.NewString()
	}
	if exam.CreateAt.IsZero() {
		exam.CreateAt = now
	}
	if exam.UpdateAt.IsZero() {
		exam.UpdateAt = now
	}
	return r.DB(ctx).Create(exam).Error
}

// Update 显式更新考核场次字段（使用 map 确保 is_open=false 与 nil 时间窗不会被忽略）。
func (r *ExamRepo) Update(ctx context.Context, exam *model.Exam) error {
	return r.DB(ctx).Model(&model.Exam{}).
		Where("exam_id = ? AND delete_at IS NULL", exam.ExamID).
		Updates(map[string]any{
			"title":            exam.Title,
			"description":      exam.Description,
			"paper_id":         exam.PaperID,
			"paper_snapshot":   exam.PaperSnapshot,
			"access_mode":      exam.AccessMode,
			"show_judge_mode":  exam.ShowJudgeMode,
			"show_answer_mode": exam.ShowAnswerMode,
			"start_at":         exam.StartAt,
			"end_at":           exam.EndAt,
			"is_open":          exam.IsOpen,
			"auto_open_done":   exam.AutoOpenDone,
			"update_at":        time.Now(),
		}).Error
}

// UpdateOpen 切换考核场次的开放答题开关，并标记 auto_open_done=true 防止定时任务覆盖考务手动操作。
func (r *ExamRepo) UpdateOpen(ctx context.Context, examID string, isOpen bool) error {
	return r.DB(ctx).Model(&model.Exam{}).
		Where("exam_id = ? AND delete_at IS NULL", examID).
		Updates(map[string]any{
			"is_open":        isOpen,
			"auto_open_done": true,
			"update_at":      time.Now(),
		}).Error
}

// AutoOpenDueExams 将已到达开始时间且未截止、未被手动干预过的待开放考核自动置为开放状态。
func (r *ExamRepo) AutoOpenDueExams(ctx context.Context) (int64, error) {
	res := r.DB(ctx).Model(&model.Exam{}).
		Where(
			"delete_at IS NULL AND is_open = ? AND auto_open_done = ? AND start_at IS NOT NULL AND start_at <= CURRENT_TIMESTAMP AND (end_at IS NULL OR end_at > CURRENT_TIMESTAMP)",
			false, false,
		).
		Updates(map[string]any{
			"is_open":        true,
			"auto_open_done": true,
			"update_at":      time.Now(),
		})
	return res.RowsAffected, res.Error
}

// UpdateEntryCode 刷新考核场次的扫码入口短码（旧二维码立即失效）。
func (r *ExamRepo) UpdateEntryCode(ctx context.Context, examID, entryCode string) error {
	return r.DB(ctx).Model(&model.Exam{}).
		Where("exam_id = ? AND delete_at IS NULL", examID).
		Updates(map[string]any{
			"entry_code": strings.ToUpper(strings.TrimSpace(entryCode)),
			"update_at":  time.Now(),
		}).Error
}

// SoftDelete 软删除指定考核场次。
func (r *ExamRepo) SoftDelete(ctx context.Context, examID string) error {
	now := time.Now()
	return r.DB(ctx).Model(&model.Exam{}).
		Where("exam_id = ? AND delete_at IS NULL", examID).
		Updates(map[string]any{
			"delete_at": now,
			"update_at": now,
		}).Error
}

// CountActiveAttempts 统计指定考核场次中“进行中”或“已交卷”的有效答卷数量。
func (r *ExamRepo) CountActiveAttempts(ctx context.Context, examID string) (int64, error) {
	var count int64
	if err := r.DB(ctx).Model(&model.Attempt{}).
		Where("exam_id = ? AND status IN ?", examID, []int16{model.AttemptStatusRunning, model.AttemptStatusSubmitted}).
		Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// CountParticipantsByExams 批量统计多场考核的考生名单人数。
func (r *ExamRepo) CountParticipantsByExams(ctx context.Context, examIDs []string) (map[string]int, error) {
	counts := make(map[string]int, len(examIDs))
	if len(examIDs) == 0 {
		return counts, nil
	}
	var rows []struct {
		ExamID string `gorm:"column:exam_id"`
		Cnt    int    `gorm:"column:cnt"`
	}
	if err := r.DB(ctx).Model(&model.ExamParticipant{}).
		Select("exam_id, COUNT(1) AS cnt").
		Where("exam_id IN ?", examIDs).
		Group("exam_id").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		counts[row.ExamID] = row.Cnt
	}
	return counts, nil
}

// CountAttemptsByExams 批量统计多场考核按答卷状态分组的数量。
func (r *ExamRepo) CountAttemptsByExams(ctx context.Context, examIDs []string) (map[string]ExamAttemptStats, error) {
	stats := make(map[string]ExamAttemptStats, len(examIDs))
	if len(examIDs) == 0 {
		return stats, nil
	}
	var rows []struct {
		ExamID string `gorm:"column:exam_id"`
		Status int16  `gorm:"column:status"`
		Cnt    int    `gorm:"column:cnt"`
	}
	if err := r.DB(ctx).Model(&model.Attempt{}).
		Select("exam_id, status, COUNT(1) AS cnt").
		Where("exam_id IN ?", examIDs).
		Group("exam_id, status").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		s := stats[row.ExamID]
		s.TotalCount += row.Cnt
		switch row.Status {
		case model.AttemptStatusRunning:
			s.RunningCount += row.Cnt
		case model.AttemptStatusSubmitted:
			s.SubmittedCount += row.Cnt
		case model.AttemptStatusVoided:
			s.VoidedCount += row.Cnt
		}
		stats[row.ExamID] = s
	}
	return stats, nil
}
