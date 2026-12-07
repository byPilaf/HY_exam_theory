package repo

import (
	"context"
	"strings"
	"time"

	"exam-theory/internal/model"
	"exam-theory/pkg/theory"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AttemptRepo 正式考试答卷与题目作答数据访问层（操作 exam_theory_attempt / attempt_question）。
type AttemptRepo struct {
	BaseRepo
}

// NewAttemptRepo 创建答卷 Repository 实例。
func NewAttemptRepo(base *gorm.DB) *AttemptRepo {
	return &AttemptRepo{BaseRepo: NewBaseRepo(base)}
}

// RecordListFilter 管理端答卷记录筛选与分页条件。
type RecordListFilter struct {
	PageQuery
	ExamID     string // 考核场次 ID 筛选
	Status     int    // 答卷状态筛选（0 不限 / 1 进行中 / 2 已交卷 / 3 已作废）
	SubmitType int    // 交卷方式筛选（0 不限 / 1 学员交卷 / 2 超时自动 / 3 监考收卷）
	LevelCode  string // 评定等级代码筛选
	DeptName   string // 部门名称模糊筛选
	Keyword    string // 关键字（匹配考生姓名、证件号、考号、部门、考核名称）
}

// AttemptRecordRow 答卷记录联查视图（仅联查 exam_theory_* 自有表，完全解耦外部人员表）。
type AttemptRecordRow struct {
	AttemptID      string     `gorm:"column:attempt_id"`
	ExamID         string     `gorm:"column:exam_id"`
	ExamTitle      string     `gorm:"column:exam_title"`
	ParticipantID  string     `gorm:"column:participant_id"`
	UserID         string     `gorm:"column:user_id"`
	UserName       string     `gorm:"column:user_name"`
	IdentityNo     string     `gorm:"column:identity_no"`
	UserCode       string     `gorm:"column:user_code"`
	DeptName       string     `gorm:"column:dept_name"`
	Status         int16      `gorm:"column:status"`
	PaperSnapshot  string     `gorm:"column:paper_snapshot"`
	TotalScore     float64    `gorm:"column:total_score"`
	QuestionCount  int        `gorm:"column:question_count"`
	StartAt        time.Time  `gorm:"column:start_at"`
	DeadlineAt     *time.Time `gorm:"column:deadline_at"`
	SubmitAt       *time.Time `gorm:"column:submit_at"`
	SubmitType     int16      `gorm:"column:submit_type"`
	Score          *float64   `gorm:"column:score"`
	LevelCode      string     `gorm:"column:level_code"`
	VoidReason     string     `gorm:"column:void_reason"`
	VoidUser       string     `gorm:"column:void_user"`
	VoidAt         *time.Time `gorm:"column:void_at"`
	CreateAt       time.Time  `gorm:"column:create_at"`
	UpdateAt       time.Time  `gorm:"column:update_at"`
}

// QuestionGradePatch 单道答卷题目的判分结果（用于按分组批量更新）。
type QuestionGradePatch struct {
	ID        string  // 答卷题目记录 ID
	IsCorrect bool    // 是否答对
	GotScore  float64 // 实得分
}

// GetByID 按主键查询答卷。
func (r *AttemptRepo) GetByID(ctx context.Context, attemptID string) (*model.Attempt, error) {
	var a model.Attempt
	if err := r.DB(ctx).Where("attempt_id = ?", attemptID).First(&a).Error; err != nil {
		return nil, err
	}
	return &a, nil
}

// GetByIDForUpdate 加行锁查询答卷（用于单题保存、交卷判分、作废互斥）。
func (r *AttemptRepo) GetByIDForUpdate(ctx context.Context, attemptID string) (*model.Attempt, error) {
	var a model.Attempt
	if err := r.DB(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("attempt_id = ?", attemptID).
		First(&a).Error; err != nil {
		return nil, err
	}
	return &a, nil
}

// FindActiveByParticipant 查询考生在本场考核中的有效答卷（status=1 进行中 或 status=2 已交卷）。
func (r *AttemptRepo) FindActiveByParticipant(ctx context.Context, examID, participantID string) (*model.Attempt, error) {
	return r.findActiveByParticipant(ctx, examID, participantID, false)
}

// FindActiveByParticipantForUpdate 加行锁查询考生在本场考核中的有效答卷（防止并发重复开考）。
func (r *AttemptRepo) FindActiveByParticipantForUpdate(ctx context.Context, examID, participantID string) (*model.Attempt, error) {
	return r.findActiveByParticipant(ctx, examID, participantID, true)
}

func (r *AttemptRepo) findActiveByParticipant(ctx context.Context, examID, participantID string, forUpdate bool) (*model.Attempt, error) {
	q := r.DB(ctx).Model(&model.Attempt{}).
		Where("exam_id = ? AND participant_id = ? AND status IN ?", examID, participantID, []int16{model.AttemptStatusRunning, model.AttemptStatusSubmitted})
	if forUpdate {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var a model.Attempt
	if err := q.Order("create_at DESC, attempt_id DESC").First(&a).Error; err != nil {
		return nil, err
	}
	return &a, nil
}

// MapLatestByParticipants 批量查询多个 participant_id 的最新有效答卷（优先进行中/已交卷，其次最新一条）。
func (r *AttemptRepo) MapLatestByParticipants(ctx context.Context, participantIDs []string) (map[string]model.Attempt, error) {
	result := make(map[string]model.Attempt, len(participantIDs))
	if len(participantIDs) == 0 {
		return result, nil
	}
	var rows []model.Attempt
	if err := r.DB(ctx).
		Where("participant_id IN ?", participantIDs).
		Order("create_at DESC, attempt_id DESC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	// 优先保留有效答卷（进行中/已交卷）；若无有效答卷则保留最新作废记录以便提示。
	for _, a := range rows {
		cur, exists := result[a.ParticipantID]
		if !exists {
			result[a.ParticipantID] = a
			continue
		}
		curActive := cur.Status == model.AttemptStatusRunning || cur.Status == model.AttemptStatusSubmitted
		newActive := a.Status == model.AttemptStatusRunning || a.Status == model.AttemptStatusSubmitted
		if !curActive && newActive {
			result[a.ParticipantID] = a
		}
	}
	return result, nil
}

// Create 创建正式考试答卷主记录。
func (r *AttemptRepo) Create(ctx context.Context, attempt *model.Attempt) error {
	now := time.Now()
	if attempt.AttemptID == "" {
		attempt.AttemptID = uuid.NewString()
	}
	if attempt.StartAt.IsZero() {
		attempt.StartAt = now
	}
	if attempt.CreateAt.IsZero() {
		attempt.CreateAt = now
	}
	attempt.UpdateAt = now
	return r.DB(ctx).Create(attempt).Error
}

// CreateQuestionsBatch 批量写入答卷题目快照（每批 100 条）。
func (r *AttemptRepo) CreateQuestionsBatch(ctx context.Context, items []model.AttemptQuestion, batchSize int) error {
	if len(items) == 0 {
		return nil
	}
	if batchSize <= 0 {
		batchSize = 100
	}
	for i := range items {
		if items[i].ID == "" {
			items[i].ID = uuid.NewString()
		}
	}
	return r.DB(ctx).CreateInBatches(items, batchSize).Error
}

// ListQuestions 按题号升序查询整份答卷的全部题目快照与作答记录。
func (r *AttemptRepo) ListQuestions(ctx context.Context, attemptID string) ([]model.AttemptQuestion, error) {
	list := make([]model.AttemptQuestion, 0)
	if err := r.DB(ctx).
		Where("attempt_id = ?", attemptID).
		Order("question_sort ASC, id ASC").
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// GetQuestion 查询答卷中的指定题目（兼容传入 attempt_question.id 或原 question_id）。
func (r *AttemptRepo) GetQuestion(ctx context.Context, attemptID, idOrQuestionID string) (*model.AttemptQuestion, error) {
	var q model.AttemptQuestion
	if err := r.DB(ctx).
		Where("attempt_id = ? AND (id = ? OR question_id = ?)", attemptID, idOrQuestionID, idOrQuestionID).
		First(&q).Error; err != nil {
		return nil, err
	}
	return &q, nil
}

// UpdateQuestionAnswer 保存单题考生作答（使用 map 保证清空作答时 nil 也能正常写入）。
func (r *AttemptRepo) UpdateQuestionAnswer(ctx context.Context, id string, userAnswer *string, answerAt *time.Time) error {
	return r.DB(ctx).Model(&model.AttemptQuestion{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"user_answer": userAnswer,
			"answer_at":   answerAt,
		}).Error
}

// BatchUpdateQuestionGrades 按“错题一组 + 对题按分值分组”批量写回判分结果，避免事务内逐条 UPDATE。
func (r *AttemptRepo) BatchUpdateQuestionGrades(ctx context.Context, patches []QuestionGradePatch) error {
	if len(patches) == 0 {
		return nil
	}
	wrongIDs := make([]string, 0)
	correctByCents := make(map[int64][]string)
	scoreByCents := make(map[int64]float64)

	for _, p := range patches {
		if !p.IsCorrect {
			wrongIDs = append(wrongIDs, p.ID)
			continue
		}
		c := theory.Cents(p.GotScore)
		correctByCents[c] = append(correctByCents[c], p.ID)
		scoreByCents[c] = theory.Round2(p.GotScore)
	}

	if len(wrongIDs) > 0 {
		if err := r.DB(ctx).Model(&model.AttemptQuestion{}).
			Where("id IN ?", wrongIDs).
			Updates(map[string]any{
				"is_correct": false,
				"got_score":  0,
			}).Error; err != nil {
			return err
		}
	}
	for cents, ids := range correctByCents {
		if err := r.DB(ctx).Model(&model.AttemptQuestion{}).
			Where("id IN ?", ids).
			Updates(map[string]any{
				"is_correct": true,
				"got_score":  scoreByCents[cents],
			}).Error; err != nil {
			return err
		}
	}
	return nil
}

// DueTimeoutItem 描述一条待超时结算记录的游标项（用于后台分批排空并跳过异常毒丸项）。
type DueTimeoutItem struct {
	ID         string    `gorm:"column:id"`          // 主键 ID
	DeadlineAt time.Time `gorm:"column:deadline_at"` // 截止时间
}

// MarkSubmitted 将答卷更新为已交卷状态并写入总分与评定等级，返回实际受影响行数。
func (r *AttemptRepo) MarkSubmitted(ctx context.Context, attemptID string, submitAt time.Time, submitType int16, score float64, levelCode string) (int64, error) {
	res := r.DB(ctx).Model(&model.Attempt{}).
		Where("attempt_id = ? AND status = ?", attemptID, model.AttemptStatusRunning).
		Updates(map[string]any{
			"status":      model.AttemptStatusSubmitted,
			"submit_at":   submitAt,
			"submit_type": submitType,
			"score":       score,
			"level_code":  levelCode,
			"update_at":   time.Now(),
		})
	return res.RowsAffected, res.Error
}

// MarkVoided 将答卷标记为已作废并记录作废原因与操作人，返回实际受影响行数。
func (r *AttemptRepo) MarkVoided(ctx context.Context, attemptID, reason, voidUser string, voidAt time.Time) (int64, error) {
	res := r.DB(ctx).Model(&model.Attempt{}).
		Where("attempt_id = ? AND status <> ?", attemptID, model.AttemptStatusVoided).
		Updates(map[string]any{
			"status":      model.AttemptStatusVoided,
			"void_reason": reason,
			"void_user":   voidUser,
			"void_at":     voidAt,
			"update_at":   time.Now(),
		})
	return res.RowsAffected, res.Error
}

// ListDueTimeoutIDs 查询已到达或超过截止时间的进行中答卷 ID 列表（基于数据库 CURRENT_TIMESTAMP）。
func (r *AttemptRepo) ListDueTimeoutIDs(ctx context.Context, limit int) ([]string, error) {
	items, err := r.ListDueTimeoutItemsAfter(ctx, nil, "", limit)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	return ids, nil
}

// ListDueTimeoutItemsAfter 按 (deadline_at, attempt_id) 游标分批查询已超时进行中答卷，避免单条坏数据阻塞整条队列。
func (r *AttemptRepo) ListDueTimeoutItemsAfter(ctx context.Context, afterDeadline *time.Time, afterID string, limit int) ([]DueTimeoutItem, error) {
	if limit <= 0 {
		limit = 100
	}
	items := make([]DueTimeoutItem, 0)
	q := r.DB(ctx).Model(&model.Attempt{}).
		Select("attempt_id AS id, deadline_at").
		Where("status = ? AND deadline_at IS NOT NULL AND deadline_at <= CURRENT_TIMESTAMP", model.AttemptStatusRunning)
	if afterDeadline != nil && afterID != "" {
		q = q.Where("(deadline_at > ? OR (deadline_at = ? AND attempt_id > ?))", *afterDeadline, *afterDeadline, afterID)
	}
	if err := q.Order("deadline_at ASC, attempt_id ASC").Limit(limit).Scan(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// ListRunningIDsByExam 查询指定考核场次内所有进行中答卷 ID（用于监考一键收卷）。
func (r *AttemptRepo) ListRunningIDsByExam(ctx context.Context, examID string) ([]string, error) {
	ids := make([]string, 0)
	if err := r.DB(ctx).Model(&model.Attempt{}).
		Where("exam_id = ? AND status = ?", examID, model.AttemptStatusRunning).
		Order("start_at ASC, attempt_id ASC").
		Pluck("attempt_id", &ids).Error; err != nil {
		return nil, err
	}
	return ids, nil
}

// ListRecords 分页查询管理端答卷记录列表（联查考核与考生快照表）。
func (r *AttemptRepo) ListRecords(ctx context.Context, filter RecordListFilter) (*PageResult[AttemptRecordRow], error) {
	page, size, offset := filter.PageQuery.Normalize()
	q := r.buildRecordQuery(ctx, filter)

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, err
	}

	list := make([]AttemptRecordRow, 0)
	if total > 0 {
		if err := r.selectRecordColumns(q).
			Order("a.create_at DESC, a.attempt_id ASC").
			Offset(offset).Limit(size).
			Find(&list).Error; err != nil {
			return nil, err
		}
	}
	return &PageResult[AttemptRecordRow]{
		List:     list,
		Total:    total,
		Page:     page,
		PageSize: size,
	}, nil
}

// ListRecordsAll 查询符合筛选条件的答卷记录用于导出（按创建时间倒序，上限 maxRows 条）。
func (r *AttemptRepo) ListRecordsAll(ctx context.Context, filter RecordListFilter, maxRows int) ([]AttemptRecordRow, error) {
	if maxRows <= 0 {
		maxRows = 10000
	}
	list := make([]AttemptRecordRow, 0)
	if err := r.selectRecordColumns(r.buildRecordQuery(ctx, filter)).
		Order("a.create_at DESC, a.attempt_id ASC").
		Limit(maxRows).
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// GetRecordByID 查询单条答卷记录联查详情（含考核名称与考生快照信息）。
func (r *AttemptRepo) GetRecordByID(ctx context.Context, attemptID string) (*AttemptRecordRow, error) {
	var row AttemptRecordRow
	q := r.DB(ctx).Table("exam_theory_attempt a").
		Joins("LEFT JOIN exam_theory_exam e ON e.exam_id = a.exam_id").
		Joins("LEFT JOIN exam_theory_exam_participant p ON p.participant_id = a.participant_id").
		Where("a.attempt_id = ?", attemptID)
	if err := r.selectRecordColumns(q).First(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *AttemptRepo) buildRecordQuery(ctx context.Context, filter RecordListFilter) *gorm.DB {
	q := r.DB(ctx).Table("exam_theory_attempt a").
		Joins("LEFT JOIN exam_theory_exam e ON e.exam_id = a.exam_id").
		Joins("LEFT JOIN exam_theory_exam_participant p ON p.participant_id = a.participant_id")

	if examID := strings.TrimSpace(filter.ExamID); examID != "" {
		q = q.Where("a.exam_id = ?", examID)
	}
	if filter.Status > 0 {
		q = q.Where("a.status = ?", filter.Status)
	}
	if filter.SubmitType > 0 {
		q = q.Where("a.submit_type = ?", filter.SubmitType)
	}
	if level := strings.TrimSpace(filter.LevelCode); level != "" {
		q = q.Where("a.level_code = ?", level)
	}
	if dept := strings.TrimSpace(filter.DeptName); dept != "" {
		like := LikePattern(dept)
		q = q.Where("LOWER(COALESCE(p.dept_name, '')) LIKE ? ESCAPE '!'", like)
	}
	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		like := LikePattern(kw)
		q = q.Where(
			"LOWER(COALESCE(p.user_name, '')) LIKE ? ESCAPE '!' OR LOWER(COALESCE(p.identity_no, '')) LIKE ? ESCAPE '!' OR LOWER(COALESCE(p.user_code, '')) LIKE ? ESCAPE '!' OR LOWER(COALESCE(p.dept_name, '')) LIKE ? ESCAPE '!' OR LOWER(COALESCE(e.title, '')) LIKE ? ESCAPE '!'",
			like, like, like, like, like,
		)
	}
	return q
}

func (r *AttemptRepo) selectRecordColumns(q *gorm.DB) *gorm.DB {
	return q.Select(`
		a.attempt_id, a.exam_id, COALESCE(e.title, '') AS exam_title,
		a.participant_id, a.user_id,
		COALESCE(p.user_name, '') AS user_name,
		COALESCE(p.identity_no, '') AS identity_no,
		COALESCE(p.user_code, '') AS user_code,
		COALESCE(p.dept_name, '') AS dept_name,
		a.status, a.paper_snapshot, a.total_score, a.question_count,
		a.start_at, a.deadline_at, a.submit_at, a.submit_type,
		a.score, a.level_code, a.void_reason, a.void_user, a.void_at,
		a.create_at, a.update_at
	`)
}
