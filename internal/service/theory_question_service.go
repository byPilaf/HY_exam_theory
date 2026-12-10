package service

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"exam-theory/internal/idgen"
	"exam-theory/internal/model"
	"exam-theory/internal/repo"
	"exam-theory/pkg/theory"

	"github.com/google/uuid"
)

// theoryImageExts 试题配图允许的文件扩展名集合。
var theoryImageExts = map[string]bool{
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".gif":  true,
	".bmp":  true,
}

// ---------- 试题 DTO 与入参 ----------

// QuestionDTO 试题对外返回结构（已解码选项与答案）。
type QuestionDTO struct {
	QuestionID       string          `json:"question_id"`        // 试题主键 UUID
	BankID           string          `json:"bank_id"`            // 所属题库 ID
	QuestionType     int             `json:"question_type"`      // 题型：1 判断 / 2 单选 / 3 多选 / 4 填空
	QuestionTypeName string          `json:"question_type_name"` // 题型中文名
	KnowledgeID      *string         `json:"knowledge_id"`       // 所属知识点 ID（为空表示未分类）
	KnowledgeName    string          `json:"knowledge_name"`     // 所属知识点名称（未分类时为空串）
	DefaultScore     float64         `json:"default_score"`      // 默认分值
	Stem             string          `json:"stem"`               // 题干内容
	ImageFileID      *string         `json:"image_file_id"`      // 配图文件 ID
	ImagePath        string          `json:"image_path"`         // 配图相对访问路径
	Options          []theory.Option `json:"options"`            // 选项列表
	Answer           theory.Answer   `json:"answer"`             // 结构化标准答案
	AnswerText       string          `json:"answer_text"`        // 文本形式标准答案
	Analysis         string          `json:"analysis"`           // 题目解析
	CreateAt         string          `json:"create_at"`          // 创建时间
	UpdateAt         string          `json:"update_at"`          // 更新时间
}

// QuestionSaveInput 新增或编辑试题入参。
type QuestionSaveInput struct {
	QuestionID    string          `json:"question_id"`    // 试题 ID（编辑时必填）
	BankID        string          `json:"bank_id"`        // 所属题库 ID（新增时必填）
	QuestionType  int             `json:"question_type"`  // 题型：1 判断 / 2 单选 / 3 多选 / 4 填空
	KnowledgeID   *string         `json:"knowledge_id"`   // 知识点 ID（可选，空串或全零 UUID 视为未分类）
	KnowledgeName string          `json:"knowledge_name"` // 知识点名称（可选；当 knowledge_id 为空且非空时，同题库内自动查找或新建并关联）
	DefaultScore  float64         `json:"default_score"`  // 默认分值（>0，最多两位小数）
	Stem          string          `json:"stem"`           // 题干
	ImageFileID   *string         `json:"image_file_id"`  // 配图文件 ID（可选）
	Options       []theory.Option `json:"options"`        // 选项列表（单选/多选必填）
	Answer        theory.Answer   `json:"answer"`         // 标准答案
	Analysis      string          `json:"analysis"`       // 解析说明（可选，不超过 2000 字）
}

// QuestionListInput 试题分页查询入参。
type QuestionListInput struct {
	BankID        string    `json:"bank_id"`        // 所属题库 ID（必填）
	QuestionType  int       `json:"question_type"`  // 题型筛选（0 表示不限）
	DefaultScores []float64 `json:"default_scores"` // 默认分值筛选（需配合 question_type 使用）
	KnowledgeIDs  []string  `json:"knowledge_ids"`  // 知识点 ID 筛选（全零 UUID 表示未分类）
	Keyword       string    `json:"keyword"`        // 关键字（匹配题干与解析）
	Page          int       `json:"page"`           // 页码
	PageSize      int       `json:"page_size"`      // 每页条数
}

// QuestionDeleteInput 删除试题入参（支持单删与批量删）。
type QuestionDeleteInput struct {
	QuestionID  string   `json:"question_id"`  // 单个试题 ID
	QuestionIDs []string `json:"question_ids"` // 批量试题 ID 列表
}

// ---------- 试题业务方法 ----------

// ListQuestions 按筛选条件分页查询试题列表并回填知识点名称与配图路径。
func (s *TheoryBankService) ListQuestions(ctx context.Context, in QuestionListInput) (*repo.PageResult[QuestionDTO], error) {
	bankID := strings.TrimSpace(in.BankID)
	if bankID == "" {
		return nil, NewBizError("请选择题库")
	}
	if _, err := s.banks.GetByID(ctx, bankID); err != nil {
		if repo.IsNotFound(err) {
			return nil, NewBizError("题库不存在或已删除")
		}
		return nil, WrapBizError("查询题库失败", err)
	}
	if len(in.DefaultScores) > 0 && in.QuestionType <= 0 {
		return nil, NewBizError("请先选择题型，再按默认分值筛选")
	}

	pageRes, err := s.questions.List(ctx, repo.QuestionListFilter{
		PageQuery:     repo.PageQuery{Page: in.Page, PageSize: in.PageSize},
		BankID:        bankID,
		QuestionType:  in.QuestionType,
		DefaultScores: in.DefaultScores,
		KnowledgeIDs:  in.KnowledgeIDs,
		Keyword:       in.Keyword,
	})
	if err != nil {
		return nil, WrapBizError("查询试题列表失败", err)
	}

	dtos, err := s.enrichQuestionDTOs(ctx, pageRes.List)
	if err != nil {
		return nil, err
	}
	return &repo.PageResult[QuestionDTO]{
		List:     dtos,
		Total:    pageRes.Total,
		Page:     pageRes.Page,
		PageSize: pageRes.PageSize,
	}, nil
}

// QuestionInfo 查询单道试题详情。
func (s *TheoryBankService) QuestionInfo(ctx context.Context, questionID string) (*QuestionDTO, error) {
	questionID = strings.TrimSpace(questionID)
	if questionID == "" {
		return nil, NewBizError("请传入试题 question_id")
	}
	q, err := s.questions.GetByID(ctx, questionID)
	if err != nil {
		if repo.IsNotFound(err) {
			return nil, NewBizError("试题不存在或已删除")
		}
		return nil, WrapBizError("查询试题详情失败", err)
	}
	dtos, err := s.enrichQuestionDTOs(ctx, []model.Question{*q})
	if err != nil {
		return nil, err
	}
	return &dtos[0], nil
}

// CreateQuestion 新增试题。
func (s *TheoryBankService) CreateQuestion(ctx context.Context, in QuestionSaveInput) (*QuestionDTO, error) {
	in.QuestionID = ""
	if strings.TrimSpace(in.BankID) == "" {
		return nil, NewBizError("请选择题库")
	}
	return s.saveQuestion(ctx, in)
}

// UpdateQuestion 编辑试题（不允许更换所属题库，修改不影响已生成的答卷快照）。
func (s *TheoryBankService) UpdateQuestion(ctx context.Context, in QuestionSaveInput) (*QuestionDTO, error) {
	if strings.TrimSpace(in.QuestionID) == "" {
		return nil, NewBizError("请传入试题 question_id")
	}
	return s.saveQuestion(ctx, in)
}

func (s *TheoryBankService) saveQuestion(ctx context.Context, in QuestionSaveInput) (*QuestionDTO, error) {
	questionID := strings.TrimSpace(in.QuestionID)
	bankID := strings.TrimSpace(in.BankID)

	if questionID != "" {
		current, err := s.questions.GetByID(ctx, questionID)
		if err != nil {
			if repo.IsNotFound(err) {
				return nil, NewBizError("试题不存在或已删除")
			}
			return nil, WrapBizError("查询试题失败", err)
		}
		if bankID != "" && bankID != current.BankID {
			return nil, NewBizError("试题不能更换所属题库")
		}
		bankID = current.BankID
	}

	if theory.TypeName(in.QuestionType) == "" {
		return nil, NewBizError("请选择试题类型")
	}
	if !theory.ValidScore(in.DefaultScore) {
		return nil, NewBizError("默认分值需大于 0，最多两位小数")
	}
	stem, options, answer, err := theory.NormalizeQuestion(in.QuestionType, in.Stem, in.Options, in.Answer)
	if err != nil {
		return nil, NewBizError(err.Error())
	}
	analysis, err := validateText(in.Analysis, "题目解析", 2000, false)
	if err != nil {
		return nil, err
	}
	optionsJSON, err := json.Marshal(options)
	if err != nil {
		return nil, WrapBizError("序列化试题选项失败", err)
	}
	answerJSON, err := json.Marshal(answer)
	if err != nil {
		return nil, WrapBizError("序列化试题答案失败", err)
	}

	knowledgeID := normalizeOptionalUUID(in.KnowledgeID)
	knowledgeName := strings.TrimSpace(in.KnowledgeName)
	if knowledgeID == nil && knowledgeName != "" {
		if knowledgeName == "未分类" {
			knowledgeName = ""
		} else if utf8.RuneCountInString(knowledgeName) > 30 {
			return nil, NewBizError("知识点名称不能超过 30 字")
		}
	}
	imageFileID := normalizeOptionalUUID(in.ImageFileID)

	var savedID string
	err = s.tx.InTx(ctx, func(ctx context.Context) error {
		if _, e := s.banks.GetByIDForUpdate(ctx, bankID); e != nil {
			if repo.IsNotFound(e) {
				return NewBizError("题库不存在或已删除")
			}
			return WrapBizError("锁定题库失败", e)
		}
		if knowledgeID != nil {
			k, e := s.knowledges.GetByID(ctx, *knowledgeID)
			if e != nil {
				if repo.IsNotFound(e) {
					return NewBizError("知识点不存在或已删除")
				}
				return WrapBizError("校验知识点失败", e)
			}
			if k.BankID != bankID {
				return NewBizError("知识点不属于该题库")
			}
		} else if knowledgeName != "" {
			// 未传 knowledge_id 但传入了 knowledge_name：同题库内已存在则复用，否则原子新建并关联。
			existing, e := s.knowledges.GetByBankAndName(ctx, bankID, knowledgeName)
			if e == nil {
				id := existing.KnowledgeID
				knowledgeID = &id
			} else if repo.IsNotFound(e) {
				nextSort, sortErr := s.knowledges.NextSort(ctx, bankID)
				if sortErr != nil {
					return WrapBizError("计算知识点排序号失败", sortErr)
				}
				newK := &model.Knowledge{
					KnowledgeID:   idgen.New(),
					BankID:        bankID,
					KnowledgeName: knowledgeName,
					KnowledgeSort: nextSort,
				}
				if createErr := s.knowledges.Create(ctx, newK); createErr != nil {
					return WrapBizError("自动创建知识点失败", createErr)
				}
				id := newK.KnowledgeID
				knowledgeID = &id
			} else {
				return WrapBizError("查询知识点失败", e)
			}
		}
		if imageFileID != nil {
			f, e := s.files.GetByID(ctx, *imageFileID)
			if e != nil {
				if repo.IsNotFound(e) {
					return NewBizError("图片文件不存在，请重新上传")
				}
				return WrapBizError("校验图片文件失败", e)
			}
			ext := strings.ToLower(filepath.Ext(f.FilePath))
			if ext == "" && f.FileType != "" {
				ext = "." + strings.ToLower(strings.TrimPrefix(f.FileType, "."))
			}
			if !theoryImageExts[ext] {
				return NewBizError("题目图片只支持 png、jpg、gif、bmp 格式")
			}
		}

		row := &model.Question{
			QuestionID:      questionID,
			BankID:          bankID,
			QuestionType:    int16(in.QuestionType),
			KnowledgeID:     knowledgeID,
			DefaultScore:    theory.Round2(in.DefaultScore),
			Stem:            stem,
			ImageFileID:     imageFileID,
			QuestionOptions: string(optionsJSON),
			QuestionAnswer:  string(answerJSON),
			Analysis:        analysis,
		}
		if questionID == "" {
			row.QuestionID = idgen.New()
			if e := s.questions.Create(ctx, row); e != nil {
				return WrapBizError("新增试题失败", e)
			}
			savedID = row.QuestionID
			return nil
		}
		if e := s.questions.Update(ctx, row); e != nil {
			return WrapBizError("更新试题失败", e)
		}
		savedID = questionID
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.QuestionInfo(ctx, savedID)
}

// DeleteQuestions 删除单道或批量试题；被固定试卷引用时拒绝删除。
func (s *TheoryBankService) DeleteQuestions(ctx context.Context, in QuestionDeleteInput) error {
	idSet := make(map[string]bool)
	ids := make([]string, 0, len(in.QuestionIDs)+1)
	if id := strings.TrimSpace(in.QuestionID); id != "" {
		idSet[id] = true
		ids = append(ids, id)
	}
	for _, raw := range in.QuestionIDs {
		id := strings.TrimSpace(raw)
		if id != "" && !idSet[id] {
			idSet[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return NewBizError("请选择要删除的试题")
	}

	return s.tx.InTx(ctx, func(ctx context.Context) error {
		rows, err := s.questions.ListByIDs(ctx, ids)
		if err != nil {
			return WrapBizError("查询待删除试题失败", err)
		}
		if len(rows) == 0 {
			return NewBizError("试题不存在或已删除")
		}
		// 按 bank_id 升序固定顺序加行锁，防止跨题库并发删除死锁。
		bankSet := make(map[string]bool)
		bankIDs := make([]string, 0)
		for _, row := range rows {
			if !bankSet[row.BankID] {
				bankSet[row.BankID] = true
				bankIDs = append(bankIDs, row.BankID)
			}
		}
		sort.Strings(bankIDs)
		for _, bID := range bankIDs {
			if _, err := s.banks.GetByIDForUpdate(ctx, bID); err != nil && !repo.IsNotFound(err) {
				return WrapBizError("锁定所属题库失败", err)
			}
		}

		paperNames, err := s.questions.ListReferencingPaperNames(ctx, ids)
		if err != nil {
			return WrapBizError("检查试题试卷引用失败", err)
		}
		if len(paperNames) > 0 {
			return NewBizError(fmt.Sprintf("试题已被固定试卷%s选用，请先从试卷中移除", formatQuotedNames(paperNames)))
		}

		// 校验删除后是否会导致所属题库下已有随机试卷题量不足。
		delIDSet := make(map[string]struct{}, len(rows))
		for _, row := range rows {
			delIDSet[row.QuestionID] = struct{}{}
		}
		for _, bID := range bankIDs {
			if err := s.ensureRandomPapersFeasibleAfterQuestionDelete(ctx, bID, delIDSet); err != nil {
				return err
			}
		}

		if err := s.questions.SoftDeleteByIDs(ctx, ids); err != nil {
			return WrapBizError("删除试题失败", err)
		}
		return nil
	})
}

// ensureRandomPapersFeasibleAfterQuestionDelete 校验扣除待删试题后，该题库下所有未软删随机卷是否仍可满足抽题规则。
func (s *TheoryBankService) ensureRandomPapersFeasibleAfterQuestionDelete(ctx context.Context, bankID string, delIDSet map[string]struct{}) error {
	randomPapers, err := s.questions.ListRandomPapersWithRulesByBank(ctx, bankID)
	if err != nil {
		return WrapBizError("校验随机试卷规则引用失败", err)
	}
	if len(randomPapers) == 0 {
		return nil
	}
	poolRows, err := s.questions.ListPoolRowsByBank(ctx, bankID)
	if err != nil {
		return WrapBizError("加载题库题池失败", err)
	}
	remaining := make([]theory.PoolQuestion, 0, len(poolRows))
	for _, row := range poolRows {
		if _, removed := delIDSet[row.QuestionID]; removed {
			continue
		}
		qid, err := uuid.Parse(row.QuestionID)
		if err != nil {
			continue
		}
		var kid *uuid.UUID
		if row.KnowledgeID != nil && strings.TrimSpace(*row.KnowledgeID) != "" {
			if parsed, err := uuid.Parse(*row.KnowledgeID); err == nil {
				kid = &parsed
			}
		}
		remaining = append(remaining, theory.PoolQuestion{
			ID:           qid,
			Type:         int(row.QuestionType),
			KnowledgeID:  kid,
			DefaultScore: row.DefaultScore,
		})
	}
	brokenNames := make([]string, 0)
	for _, rp := range randomPapers {
		rules, err := decodeModelRules(rp.Rules)
		if err != nil {
			return WrapBizError("解析随机试卷抽题规则失败", err)
		}
		if _, err := theory.Draw(rules, remaining, nil); err != nil {
			brokenNames = append(brokenNames, rp.PaperName)
		}
	}
	if len(brokenNames) > 0 {
		return NewBizError(fmt.Sprintf("删除后会导致随机试卷%s题量不足，请先调整试卷抽题规则", formatQuotedNames(brokenNames)))
	}
	return nil
}

// ---------- 试题 DTO 转换辅助 ----------

func (s *TheoryBankService) enrichQuestionDTOs(ctx context.Context, list []model.Question) ([]QuestionDTO, error) {
	if len(list) == 0 {
		return []QuestionDTO{}, nil
	}
	kIDs := make([]string, 0)
	kSeen := make(map[string]bool)
	fIDs := make([]string, 0)
	fSeen := make(map[string]bool)
	for _, q := range list {
		if q.KnowledgeID != nil && *q.KnowledgeID != "" && !kSeen[*q.KnowledgeID] {
			kSeen[*q.KnowledgeID] = true
			kIDs = append(kIDs, *q.KnowledgeID)
		}
		if q.ImageFileID != nil && *q.ImageFileID != "" && !fSeen[*q.ImageFileID] {
			fSeen[*q.ImageFileID] = true
			fIDs = append(fIDs, *q.ImageFileID)
		}
	}

	kNames, err := s.knowledges.MapNamesByIDs(ctx, kIDs)
	if err != nil {
		return nil, WrapBizError("查询知识点名称失败", err)
	}
	fPaths, err := s.files.MapPathsByIDs(ctx, fIDs)
	if err != nil {
		return nil, WrapBizError("查询试题图片路径失败", err)
	}

	res := make([]QuestionDTO, 0, len(list))
	for _, q := range list {
		dto, err := toQuestionDTO(q, kNames, fPaths)
		if err != nil {
			return nil, WrapBizError("解析试题结构失败", err)
		}
		res = append(res, dto)
	}
	return res, nil
}

func toQuestionDTO(q model.Question, kNames, fPaths map[string]string) (QuestionDTO, error) {
	options := []theory.Option{}
	if strings.TrimSpace(q.QuestionOptions) != "" {
		if err := json.Unmarshal([]byte(q.QuestionOptions), &options); err != nil {
			return QuestionDTO{}, err
		}
	}
	var answer theory.Answer
	if strings.TrimSpace(q.QuestionAnswer) != "" {
		if err := json.Unmarshal([]byte(q.QuestionAnswer), &answer); err != nil {
			return QuestionDTO{}, err
		}
	}
	kName := ""
	if q.KnowledgeID != nil && *q.KnowledgeID != "" {
		kName = kNames[*q.KnowledgeID]
	}
	imgPath := ""
	if q.ImageFileID != nil && *q.ImageFileID != "" {
		imgPath = fPaths[*q.ImageFileID]
	}
	qType := int(q.QuestionType)
	return QuestionDTO{
		QuestionID:       q.QuestionID,
		BankID:           q.BankID,
		QuestionType:     qType,
		QuestionTypeName: theory.TypeName(qType),
		KnowledgeID:      q.KnowledgeID,
		KnowledgeName:    kName,
		DefaultScore:     q.DefaultScore,
		Stem:             q.Stem,
		ImageFileID:      q.ImageFileID,
		ImagePath:        imgPath,
		Options:          options,
		Answer:           answer,
		AnswerText:       theory.AnswerText(qType, answer),
		Analysis:         q.Analysis,
		CreateAt:         FormatTime(q.CreateAt),
		UpdateAt:         FormatTime(q.UpdateAt),
	}, nil
}
