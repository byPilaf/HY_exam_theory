package repo

import (
	"context"
	"errors"
	"strings"
	"time"

	"exam-theory/internal/model"
	"exam-theory/pkg/theory"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PracticeRepo 理论练习与题目作答数据访问层（操作 exam_theory_practice / practice_question）。
type PracticeRepo struct {
	BaseRepo
}

// NewPracticeRepo 创建理论练习 Repository 实例。
func NewPracticeRepo(base *gorm.DB) *PracticeRepo {
	return &PracticeRepo{BaseRepo: NewBaseRepo(base)}
}

// PracticeListFilter 学员端理论练习历史列表筛选与分页条件。
type PracticeListFilter struct {
	PageQuery
	UserID       string // 练习所属用户 ID（必填）
	PracticeType int    // 练习类型筛选（0 不限 / 1 题库练习 / 2 模拟练习）
	Status       int    // 练习状态筛选（0 不限 / 1 进行中 / 2 已结束）
}

// PracticeQuestionCounts 练习已答题数与答对题数汇总。
type PracticeQuestionCounts struct {
	AnsweredCount int // 已作答题数
	CorrectCount  int // 答对题数
}

// ListAllBanks 查询全部未软删题库（按创建时间倒序，用于练习选项页）。
func (r *PracticeRepo) ListAllBanks(ctx context.Context) ([]model.Bank, error) {
	list := make([]model.Bank, 0)
	if err := r.DB(ctx).
		Where("delete_at IS NULL").
		Order("create_at DESC, bank_id ASC").
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// ListAllPapers 查询全部未软删试卷（按创建时间倒序，用于模拟练习选项页）。
func (r *PracticeRepo) ListAllPapers(ctx context.Context) ([]model.Paper, error) {
	list := make([]model.Paper, 0)
	if err := r.DB(ctx).
		Where("delete_at IS NULL").
		Order("create_at DESC, paper_id ASC").
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// CountUncategorizedQuestions 统计指定题库下未分类（knowledge_id 为空）的未软删试题数。
func (r *PracticeRepo) CountUncategorizedQuestions(ctx context.Context, bankID string) (int, error) {
	var cnt int64
	if err := r.DB(ctx).Model(&model.Question{}).
		Where("bank_id = ? AND delete_at IS NULL AND (knowledge_id IS NULL OR knowledge_id = '')", bankID).
		Count(&cnt).Error; err != nil {
		return 0, err
	}
	return int(cnt), nil
}

// ListBankQuestionsForPractice 按题库、题型与知识点筛选未软删试题（按创建时间升序，随机打乱交由 Go 侧完成以兼容三库）。
func (r *PracticeRepo) ListBankQuestionsForPractice(ctx context.Context, bankID string, questionTypes []int, knowledgeIDs []string) ([]model.Question, error) {
	q := r.DB(ctx).Model(&model.Question{}).
		Where("bank_id = ? AND delete_at IS NULL", bankID)

	if len(questionTypes) > 0 {
		q = q.Where("question_type IN ?", questionTypes)
	}
	if len(knowledgeIDs) > 0 {
		includeUnclassified := false
		normalIDs := make([]string, 0, len(knowledgeIDs))
		for _, id := range knowledgeIDs {
			trimmed := strings.TrimSpace(id)
			if trimmed == "" || trimmed == UnclassifiedKnowledgeID {
				includeUnclassified = true
			} else {
				normalIDs = append(normalIDs, trimmed)
			}
		}
		switch {
		case includeUnclassified && len(normalIDs) > 0:
			q = q.Where("(knowledge_id IS NULL OR knowledge_id = '' OR knowledge_id IN ?)", normalIDs)
		case includeUnclassified:
			q = q.Where("(knowledge_id IS NULL OR knowledge_id = '')")
		case len(normalIDs) > 0:
			q = q.Where("knowledge_id IN ?", normalIDs)
		}
	}

	list := make([]model.Question, 0)
	if err := q.Order("create_at ASC, question_id ASC").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// GetByID 按主键查询未软删理论练习主记录。
func (r *PracticeRepo) GetByID(ctx context.Context, practiceID string) (*model.Practice, error) {
	var p model.Practice
	if err := r.DB(ctx).Where("practice_id = ? AND delete_at IS NULL", practiceID).First(&p).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

// GetByIDForUpdate 加行锁查询未软删理论练习主记录（用于作答、交卷与超时结算互斥）。
func (r *PracticeRepo) GetByIDForUpdate(ctx context.Context, practiceID string) (*model.Practice, error) {
	var p model.Practice
	if err := r.DB(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("practice_id = ? AND delete_at IS NULL", practiceID).
		First(&p).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

// LockUserRow 在事务内对指定用户主表记录加行锁，防止同一用户并发发起多场同条件题库练习。
func (r *PracticeRepo) LockUserRow(ctx context.Context, userID string) error {
	var ids []string
	return r.DB(ctx).Model(&model.User{}).
		Select("user_id").
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ?", userID).
		Find(&ids).Error
}

// ListRunningBankPractices 查询指定用户在指定题库与请求题量下全部进行中的题库练习（按创建时间倒序）。
func (r *PracticeRepo) ListRunningBankPractices(ctx context.Context, userID, bankID string, requestedCount int, forUpdate bool) ([]model.Practice, error) {
	q := r.DB(ctx).Model(&model.Practice{}).
		Where(
			"user_id = ? AND bank_id = ? AND practice_type = ? AND status = ? AND requested_count = ? AND delete_at IS NULL",
			userID, bankID, model.PracticeTypeBank, model.PracticeStatusRunning, requestedCount,
		).
		Order("create_at DESC, practice_id DESC")
	if forUpdate {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	list := make([]model.Practice, 0)
	if err := q.Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// Create 新增理论练习主记录，自动补全 UUID 与时间戳。
func (r *PracticeRepo) Create(ctx context.Context, p *model.Practice) error {
	now := time.Now()
	if p.PracticeID == "" {
		p.PracticeID = uuid.NewString()
	}
	if p.StartAt.IsZero() {
		p.StartAt = now
	}
	if p.CreateAt.IsZero() {
		p.CreateAt = now
	}
	p.UpdateAt = now
	return r.DB(ctx).Create(p).Error
}

// CreateQuestionsBatch 批量写入理论练习题目快照（每批 100 条）。
func (r *PracticeRepo) CreateQuestionsBatch(ctx context.Context, items []model.PracticeQuestion, batchSize int) error {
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

// ListQuestions 按题号升序查询整场练习的全部题目快照与作答明细。
func (r *PracticeRepo) ListQuestions(ctx context.Context, practiceID string) ([]model.PracticeQuestion, error) {
	list := make([]model.PracticeQuestion, 0)
	if err := r.DB(ctx).
		Where("practice_id = ?", practiceID).
		Order("question_sort ASC, id ASC").
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// GetQuestion 查询练习中的指定题目（兼容传入 practice_question.id 或原 question_id）。
func (r *PracticeRepo) GetQuestion(ctx context.Context, practiceID, idOrQuestionID string) (*model.PracticeQuestion, error) {
	var q model.PracticeQuestion
	if err := r.DB(ctx).
		Where("practice_id = ? AND (id = ? OR question_id = ?)", practiceID, idOrQuestionID, idOrQuestionID).
		First(&q).Error; err != nil {
		return nil, err
	}
	return &q, nil
}

// UpdateBankQuestionAnswer 更新题库练习单题作答与即时判分结果（仅允许未作答题目写入一次）。
func (r *PracticeRepo) UpdateBankQuestionAnswer(ctx context.Context, id string, userAnswer string, isCorrect bool, gotScore float64, answerAt time.Time) (int64, error) {
	res := r.DB(ctx).Model(&model.PracticeQuestion{}).
		Where("id = ? AND answered = ?", id, false).
		Updates(map[string]any{
			"user_answer": userAnswer,
			"answered":    true,
			"is_correct":  isCorrect,
			"got_score":   theory.Round2(gotScore),
			"answer_at":   answerAt,
		})
	return res.RowsAffected, res.Error
}

// UpdateMockQuestionAnswer 更新模拟练习单题作答内容（支持修改与清空作答，暂不写判分字段）。
func (r *PracticeRepo) UpdateMockQuestionAnswer(ctx context.Context, id string, userAnswer *string, answered bool, answerAt *time.Time) error {
	return r.DB(ctx).Model(&model.PracticeQuestion{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"user_answer": userAnswer,
			"answered":    answered,
			"answer_at":   answerAt,
		}).Error
}

// FindFirstUnansweredID 轻量查询指定练习中按题号升序的第一道未作答题目 ID（避免每答一题全量加载整场大文本）。
func (r *PracticeRepo) FindFirstUnansweredID(ctx context.Context, practiceID string) (string, error) {
	var row struct {
		ID string `gorm:"column:id"`
	}
	err := r.DB(ctx).Model(&model.PracticeQuestion{}).
		Select("id").
		Where("practice_id = ? AND answered = ?", practiceID, false).
		Order("question_sort ASC, id ASC").
		Limit(1).
		Take(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil
		}
		return "", err
	}
	return row.ID, nil
}

// CountQuestionProgress 统计指定练习当前的已作答题数与答对题数。
func (r *PracticeRepo) CountQuestionProgress(ctx context.Context, practiceID string) (PracticeQuestionCounts, error) {
	var answered int64
	if err := r.DB(ctx).Model(&model.PracticeQuestion{}).
		Where("practice_id = ? AND answered = ?", practiceID, true).
		Count(&answered).Error; err != nil {
		return PracticeQuestionCounts{}, err
	}
	var correct int64
	if err := r.DB(ctx).Model(&model.PracticeQuestion{}).
		Where("practice_id = ? AND is_correct = ?", practiceID, true).
		Count(&correct).Error; err != nil {
		return PracticeQuestionCounts{}, err
	}
	return PracticeQuestionCounts{
		AnsweredCount: int(answered),
		CorrectCount:  int(correct),
	}, nil
}

// UpdateCounts 更新练习主表的已答题数与答对题数。
func (r *PracticeRepo) UpdateCounts(ctx context.Context, practiceID string, answeredCount, correctCount int) error {
	return r.DB(ctx).Model(&model.Practice{}).
		Where("practice_id = ? AND delete_at IS NULL", practiceID).
		Updates(map[string]any{
			"answered_count": answeredCount,
			"correct_count":  correctCount,
			"update_at":      time.Now(),
		}).Error
}

// BatchUpdateQuestionGrades 按“错题一组 + 对题按分值分桶”批量写回模拟练习判分结果，避免事务内逐条 UPDATE。
func (r *PracticeRepo) BatchUpdateQuestionGrades(ctx context.Context, patches []QuestionGradePatch) error {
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
		if err := r.DB(ctx).Model(&model.PracticeQuestion{}).
			Where("id IN ?", wrongIDs).
			Updates(map[string]any{
				"is_correct": false,
				"got_score":  0,
			}).Error; err != nil {
			return err
		}
	}
	for cents, ids := range correctByCents {
		if err := r.DB(ctx).Model(&model.PracticeQuestion{}).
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

// MarkFinished 将进行中的理论练习更新为已结束状态，并写入结算统计、得分与评定等级，返回实际受影响行数。
func (r *PracticeRepo) MarkFinished(ctx context.Context, practiceID string, finishAt time.Time, answeredCount, correctCount int, score *float64, levelCode string) (int64, error) {
	res := r.DB(ctx).Model(&model.Practice{}).
		Where("practice_id = ? AND status = ? AND delete_at IS NULL", practiceID, model.PracticeStatusRunning).
		Updates(map[string]any{
			"status":         model.PracticeStatusFinished,
			"answered_count": answeredCount,
			"correct_count":  correctCount,
			"score":          score,
			"level_code":     levelCode,
			"finish_at":      finishAt,
			"update_at":      time.Now(),
		})
	return res.RowsAffected, res.Error
}

// ListDueTimeoutIDs 查询全局已到达或超过截止时间的进行中练习 ID 列表（供后台超时自动结算协程使用）。
func (r *PracticeRepo) ListDueTimeoutIDs(ctx context.Context, limit int) ([]string, error) {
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

// ListDueTimeoutItemsAfter 按 (deadline_at, practice_id) 游标分批查询全局已超时练习，防止坏数据阻塞后续结算。
func (r *PracticeRepo) ListDueTimeoutItemsAfter(ctx context.Context, afterDeadline *time.Time, afterID string, limit int) ([]DueTimeoutItem, error) {
	if limit <= 0 {
		limit = 100
	}
	items := make([]DueTimeoutItem, 0)
	q := r.DB(ctx).Model(&model.Practice{}).
		Select("practice_id AS id, deadline_at").
		Where("delete_at IS NULL AND status = ? AND deadline_at IS NOT NULL AND deadline_at <= CURRENT_TIMESTAMP", model.PracticeStatusRunning)
	if afterDeadline != nil && afterID != "" {
		q = q.Where("(deadline_at > ? OR (deadline_at = ? AND practice_id > ?))", *afterDeadline, *afterDeadline, afterID)
	}
	if err := q.Order("deadline_at ASC, practice_id ASC").Limit(limit).Scan(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// ListDueTimeoutIDsByUser 查询指定用户已到达或超过截止时间的进行中练习 ID 列表（供列表接口惰性结算使用）。
func (r *PracticeRepo) ListDueTimeoutIDsByUser(ctx context.Context, userID string, limit int) ([]string, error) {
	if limit <= 0 {
		limit = 100
	}
	ids := make([]string, 0)
	if err := r.DB(ctx).Model(&model.Practice{}).
		Where("user_id = ? AND delete_at IS NULL AND status = ? AND deadline_at IS NOT NULL AND deadline_at <= CURRENT_TIMESTAMP", userID, model.PracticeStatusRunning).
		Order("deadline_at ASC, practice_id ASC").
		Limit(limit).
		Pluck("practice_id", &ids).Error; err != nil {
		return nil, err
	}
	return ids, nil
}

// ListByUser 分页查询指定用户的理论练习历史列表（按创建时间倒序）。
func (r *PracticeRepo) ListByUser(ctx context.Context, filter PracticeListFilter) (*PageResult[model.Practice], error) {
	page, size, offset := filter.PageQuery.Normalize()
	q := r.DB(ctx).Model(&model.Practice{}).
		Where("user_id = ? AND delete_at IS NULL", filter.UserID)

	if filter.PracticeType > 0 {
		q = q.Where("practice_type = ?", filter.PracticeType)
	}
	if filter.Status > 0 {
		q = q.Where("status = ?", filter.Status)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, err
	}

	list := make([]model.Practice, 0)
	if total > 0 {
		if err := q.Order("create_at DESC, practice_id DESC").
			Offset(offset).Limit(size).
			Find(&list).Error; err != nil {
			return nil, err
		}
	}
	return &PageResult[model.Practice]{
		List:     list,
		Total:    total,
		Page:     page,
		PageSize: size,
	}, nil
}
