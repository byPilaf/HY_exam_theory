package service

import (
	"context"
	"fmt"
	"strings"

	"exam-theory/internal/model"
	"exam-theory/internal/repo"

	"github.com/google/uuid"
)

// ---------- 知识点 DTO 与入参 ----------

// KnowledgeDTO 知识点返回结构。
type KnowledgeDTO struct {
	KnowledgeID   string `json:"knowledge_id"`   // 知识点主键 UUID
	BankID        string `json:"bank_id"`        // 所属题库 ID
	KnowledgeName string `json:"knowledge_name"` // 知识点名称
	KnowledgeSort int    `json:"knowledge_sort"` // 排序号（升序）
	QuestionCount int    `json:"question_count"` // 该知识点下的试题数
	CreateAt      string `json:"create_at"`      // 创建时间
	UpdateAt      string `json:"update_at"`      // 更新时间
}

// KnowledgeSaveInput 新增或编辑知识点入参。
type KnowledgeSaveInput struct {
	KnowledgeID   string `json:"knowledge_id"`             // 知识点 ID（编辑时必填）
	BankID        string `json:"bank_id"`                  // 所属题库 ID（新增时必填）
	KnowledgeName string `json:"knowledge_name"`           // 知识点名称（必填，不超过 30 字，不可为“未分类”）
	KnowledgeSort *int   `json:"knowledge_sort,omitempty"` // 可选排序号
}

// ---------- 知识点业务方法 ----------

// ListKnowledges 查询指定题库下全部知识点（附带各知识点题量）。
func (s *TheoryBankService) ListKnowledges(ctx context.Context, bankID string) ([]KnowledgeDTO, error) {
	bankID = strings.TrimSpace(bankID)
	if bankID == "" {
		return nil, NewBizError("请选择题库")
	}
	if _, err := s.banks.GetByID(ctx, bankID); err != nil {
		if repo.IsNotFound(err) {
			return nil, NewBizError("题库不存在或已删除")
		}
		return nil, WrapBizError("查询题库失败", err)
	}
	list, err := s.knowledges.ListByBank(ctx, bankID)
	if err != nil {
		return nil, WrapBizError("查询知识点列表失败", err)
	}
	qCounts, err := s.knowledges.CountQuestionsByBank(ctx, bankID)
	if err != nil {
		return nil, WrapBizError("统计知识点题量失败", err)
	}
	res := make([]KnowledgeDTO, 0, len(list))
	for _, k := range list {
		res = append(res, toKnowledgeDTO(k, qCounts[k.KnowledgeID]))
	}
	return res, nil
}

// CreateKnowledge 新增知识点（同题库内名称唯一，禁止使用保留词“未分类”）。
func (s *TheoryBankService) CreateKnowledge(ctx context.Context, in KnowledgeSaveInput) (*KnowledgeDTO, error) {
	bankID := strings.TrimSpace(in.BankID)
	if bankID == "" {
		return nil, NewBizError("请传入题库 bank_id")
	}
	name, err := validateKnowledgeName(in.KnowledgeName)
	if err != nil {
		return nil, err
	}

	var created model.Knowledge
	err = s.tx.InTx(ctx, func(ctx context.Context) error {
		if _, e := s.banks.GetByIDForUpdate(ctx, bankID); e != nil {
			if repo.IsNotFound(e) {
				return NewBizError("题库不存在或已删除")
			}
			return WrapBizError("锁定题库失败", e)
		}
		exists, e := s.knowledges.ExistsByName(ctx, bankID, name, "")
		if e != nil {
			return WrapBizError("校验知识点名称失败", e)
		}
		if exists {
			return NewBizError("知识点名称已存在")
		}
		sortVal := 0
		if in.KnowledgeSort != nil && *in.KnowledgeSort > 0 {
			sortVal = *in.KnowledgeSort
		} else {
			sortVal, e = s.knowledges.NextSort(ctx, bankID)
			if e != nil {
				return WrapBizError("计算知识点排序号失败", e)
			}
		}
		created = model.Knowledge{
			KnowledgeID:   uuid.NewString(),
			BankID:        bankID,
			KnowledgeName: name,
			KnowledgeSort: sortVal,
		}
		if e := s.knowledges.Create(ctx, &created); e != nil {
			return WrapBizError("创建知识点失败", e)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	dto := toKnowledgeDTO(created, 0)
	return &dto, nil
}

// UpdateKnowledge 编辑知识点名称（及可选排序号）。
func (s *TheoryBankService) UpdateKnowledge(ctx context.Context, in KnowledgeSaveInput) (*KnowledgeDTO, error) {
	knowledgeID := strings.TrimSpace(in.KnowledgeID)
	if knowledgeID == "" {
		return nil, NewBizError("请传入知识点 knowledge_id")
	}
	name, err := validateKnowledgeName(in.KnowledgeName)
	if err != nil {
		return nil, err
	}

	current, err := s.knowledges.GetByID(ctx, knowledgeID)
	if err != nil {
		if repo.IsNotFound(err) {
			return nil, NewBizError("知识点不存在或已删除")
		}
		return nil, WrapBizError("查询知识点失败", err)
	}

	var updated *model.Knowledge
	err = s.tx.InTx(ctx, func(ctx context.Context) error {
		if _, e := s.banks.GetByIDForUpdate(ctx, current.BankID); e != nil {
			if repo.IsNotFound(e) {
				return NewBizError("所属题库不存在或已删除")
			}
			return WrapBizError("锁定题库失败", e)
		}
		exists, e := s.knowledges.ExistsByName(ctx, current.BankID, name, knowledgeID)
		if e != nil {
			return WrapBizError("校验知识点名称失败", e)
		}
		if exists {
			return NewBizError("知识点名称已存在")
		}
		if e := s.knowledges.Update(ctx, knowledgeID, name, in.KnowledgeSort); e != nil {
			return WrapBizError("更新知识点失败", e)
		}
		updated, e = s.knowledges.GetByID(ctx, knowledgeID)
		if e != nil {
			return WrapBizError("读取更新后的知识点失败", e)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	qCounts, _ := s.knowledges.CountQuestionsByBank(ctx, updated.BankID)
	dto := toKnowledgeDTO(*updated, qCounts[updated.KnowledgeID])
	return &dto, nil
}

// DeleteKnowledge 软删除知识点并将归属试题重置为未分类；被随机卷抽题规则引用时拒绝删除。
func (s *TheoryBankService) DeleteKnowledge(ctx context.Context, knowledgeID string) error {
	knowledgeID = strings.TrimSpace(knowledgeID)
	if knowledgeID == "" {
		return NewBizError("请传入知识点 knowledge_id")
	}
	current, err := s.knowledges.GetByID(ctx, knowledgeID)
	if err != nil {
		if repo.IsNotFound(err) {
			return NewBizError("知识点不存在或已删除")
		}
		return WrapBizError("查询知识点失败", err)
	}

	return s.tx.InTx(ctx, func(ctx context.Context) error {
		if _, e := s.banks.GetByIDForUpdate(ctx, current.BankID); e != nil {
			if repo.IsNotFound(e) {
				return NewBizError("所属题库不存在或已删除")
			}
			return WrapBizError("锁定题库失败", e)
		}
		paperNames, e := s.knowledges.ListReferencingPaperNames(ctx, current.BankID, knowledgeID)
		if e != nil {
			return WrapBizError("检查知识点引用关系失败", e)
		}
		if len(paperNames) > 0 {
			return NewBizError(fmt.Sprintf("知识点正被试卷%s的抽题规则使用，请先修改这些试卷", formatQuotedNames(paperNames)))
		}
		if e := s.questions.ClearKnowledge(ctx, knowledgeID); e != nil {
			return WrapBizError("清理试题知识点引用失败", e)
		}
		if e := s.knowledges.SoftDelete(ctx, knowledgeID); e != nil {
			return WrapBizError("删除知识点失败", e)
		}
		return nil
	})
}

func toKnowledgeDTO(k model.Knowledge, questionCount int) KnowledgeDTO {
	return KnowledgeDTO{
		KnowledgeID:   k.KnowledgeID,
		BankID:        k.BankID,
		KnowledgeName: k.KnowledgeName,
		KnowledgeSort: k.KnowledgeSort,
		QuestionCount: questionCount,
		CreateAt:      FormatTime(k.CreateAt),
		UpdateAt:      FormatTime(k.UpdateAt),
	}
}

func validateKnowledgeName(value string) (string, error) {
	name, err := validateText(value, "知识点名称", 30, true)
	if err != nil {
		return "", err
	}
	if name == "未分类" {
		return "", NewBizError("“未分类”是系统保留名称，请更换知识点名称")
	}
	return name, nil
}
