package service

import (
	"context"
	crand "crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	mrand "math/rand"
	"sort"
	"strings"
	"time"

	"exam-theory/internal/model"
	"exam-theory/pkg/theory"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// samePaperWarningTip 随机卷所有规则均无题目余量时的统一提示文案。
const samePaperWarningTip = "当前随机卷所有抽题规则均无题量余量，每次抽题结果相同，考生将拿到同一套试题"

// PaperPreviewQuestionDTO 试卷预览中的单道完整试题（含标准答案与解析）。
type PaperPreviewQuestionDTO struct {
	Sort             int             `json:"sort"`               // 卷面序号（从 1 开始）
	QuestionID       string          `json:"question_id"`        // 试题主键 UUID
	QuestionType     int             `json:"question_type"`      // 题型代码
	QuestionTypeName string          `json:"question_type_name"` // 题型中文名称
	KnowledgeName    string          `json:"knowledge_name"`     // 知识点名称
	Stem             string          `json:"stem"`               // 题干内容
	ImageFileID      *string         `json:"image_file_id"`      // 配图文件 ID
	ImagePath        string          `json:"image_path"`         // 配图访问路径
	Options          []theory.Option `json:"options"`            // 选项列表
	BlankCount       int             `json:"blank_count"`        // 填空题空格数量（非填空题为 0）
	Answer           theory.Answer   `json:"answer"`             // 标准答案结构
	AnswerText       string          `json:"answer_text"`        // 标准答案易读文本
	Analysis         string          `json:"analysis"`           // 试题解析
	Score            float64         `json:"score"`              // 本题分值
}

// PaperPreviewDTO 试卷试抽预览返回结构（仅管理端查看，不落库答卷）。
type PaperPreviewDTO struct {
	Paper        PaperDTO                  `json:"paper"`          // 试卷基础信息
	HasSurplus   bool                      `json:"has_surplus"`    // 随机卷是否留有题量余量
	SamePaperTip string                    `json:"same_paper_tip"` // 随机卷无余量时的同卷风险提示（其余情况为空串）
	Questions    []PaperPreviewQuestionDTO `json:"questions"`      // 试抽得到的完整试题列表（含答案与解析）
}

// PreviewPaper 按试卷当前定义试抽一份完整预览卷（含标准答案与解析，不产生答卷）。
// 固定卷按序返回完整题目；随机卷按规则试抽一份，并在所有规则无余量时附带同卷提示。
func (s *TheoryPaperService) PreviewPaper(ctx context.Context, paperID string) (*PaperPreviewDTO, error) {
	paperID = strings.TrimSpace(paperID)
	if paperID == "" {
		return nil, NewBizError("请提供试卷 ID")
	}
	paper, err := s.papers.GetByID(ctx, paperID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NewBizError("试卷不存在或已删除")
		}
		return nil, WrapBizError("查询试卷失败", err)
	}
	paperDef, err := s.BuildPaperDefinition(ctx, *paper)
	if err != nil {
		return nil, err
	}
	bankNames, err := s.banks.MapNamesByIDs(ctx, []string{paper.BankID})
	if err != nil {
		return nil, WrapBizError("查询题库名称失败", err)
	}
	examCounts, err := s.papers.CountExamsByPapers(ctx, []string{paper.PaperID})
	if err != nil {
		return nil, WrapBizError("统计考核引用数失败", err)
	}

	type pickedItem struct {
		questionID string
		score      float64
	}
	picks := make([]pickedItem, 0, paperDef.QuestionCount())
	hasSurplus := false

	if paperDef.Mode == theory.ModeFixed {
		items := append([]theory.PaperQuestion(nil), paperDef.Questions...)
		sort.SliceStable(items, func(i, j int) bool { return items[i].Sort < items[j].Sort })
		for _, item := range items {
			picks = append(picks, pickedItem{
				questionID: item.QuestionID.String(),
				score:      item.Score,
			})
		}
	} else {
		pool, err := s.loadPoolQuestions(ctx, paper.BankID)
		if err != nil {
			return nil, err
		}
		hasSurplus = computePaperHasSurplus(paperDef.Mode, paperDef.Rules, pool)
		drawn, err := theory.Draw(paperDef.Rules, pool, newTheoryRand())
		if err != nil {
			return nil, NewBizError(fmt.Sprintf("题库题量已不足以按试卷规则抽题（%s）", err.Error()))
		}
		order := make([]int, len(paperDef.Rules))
		for i := range order {
			order[i] = i
		}
		sort.SliceStable(order, func(a, b int) bool { return paperDef.Rules[order[a]].Sort < paperDef.Rules[order[b]].Sort })
		for _, idx := range order {
			for _, qid := range drawn[idx] {
				picks = append(picks, pickedItem{
					questionID: qid.String(),
					score:      paperDef.Rules[idx].ScoreEach,
				})
			}
		}
	}

	qIDs := make([]string, 0, len(picks))
	for _, p := range picks {
		qIDs = append(qIDs, p.questionID)
	}
	qRows, err := s.questions.ListByIDs(ctx, qIDs)
	if err != nil {
		return nil, WrapBizError("查询预览试题失败", err)
	}
	qByID := make(map[string]model.Question, len(qRows))
	kIDs := make([]string, 0)
	fIDs := make([]string, 0)
	for _, q := range qRows {
		qByID[q.QuestionID] = q
		if q.KnowledgeID != nil && strings.TrimSpace(*q.KnowledgeID) != "" {
			kIDs = append(kIDs, *q.KnowledgeID)
		}
		if q.ImageFileID != nil && strings.TrimSpace(*q.ImageFileID) != "" {
			fIDs = append(fIDs, *q.ImageFileID)
		}
	}
	kNames, err := s.knowledges.MapNamesByIDs(ctx, kIDs)
	if err != nil {
		return nil, WrapBizError("查询知识点名称失败", err)
	}
	filePaths, err := s.files.MapPathsByIDs(ctx, fIDs)
	if err != nil {
		return nil, WrapBizError("查询试题配图失败", err)
	}

	previewQuestions := make([]PaperPreviewQuestionDTO, 0, len(picks))
	for i, item := range picks {
		q, ok := qByID[item.questionID]
		if !ok {
			return nil, NewBizError(fmt.Sprintf("试卷中的第 %d 道试题不存在或已删除，请调整试卷", i+1))
		}
		options := make([]theory.Option, 0)
		if strings.TrimSpace(q.QuestionOptions) != "" {
			if err := json.Unmarshal([]byte(q.QuestionOptions), &options); err != nil {
				return nil, WrapBizError("解析试题选项失败", err)
			}
		}
		var answer theory.Answer
		if strings.TrimSpace(q.QuestionAnswer) != "" {
			if err := json.Unmarshal([]byte(q.QuestionAnswer), &answer); err != nil {
				return nil, WrapBizError("解析试题答案失败", err)
			}
		}
		qType := int(q.QuestionType)
		blankCount := 0
		if qType == theory.TypeFill {
			blankCount, _ = theory.BlankCount(q.Stem)
		}
		kName := "未分类"
		if q.KnowledgeID != nil && strings.TrimSpace(*q.KnowledgeID) != "" {
			if name := kNames[*q.KnowledgeID]; name != "" {
				kName = name
			}
		}
		imgPath := ""
		if q.ImageFileID != nil && strings.TrimSpace(*q.ImageFileID) != "" {
			imgPath = filePaths[*q.ImageFileID]
		}
		previewQuestions = append(previewQuestions, PaperPreviewQuestionDTO{
			Sort:             i + 1,
			QuestionID:       q.QuestionID,
			QuestionType:     qType,
			QuestionTypeName: theory.TypeName(qType),
			KnowledgeName:    kName,
			Stem:             q.Stem,
			ImageFileID:      q.ImageFileID,
			ImagePath:        imgPath,
			Options:          options,
			BlankCount:       blankCount,
			Answer:           answer,
			AnswerText:       theory.AnswerText(qType, answer),
			Analysis:         q.Analysis,
			Score:            item.score,
		})
	}

	sameTip := ""
	if paperDef.Mode == theory.ModeRandom && !hasSurplus {
		sameTip = samePaperWarningTip
	}
	paperDTO := toPaperDTO(*paper, bankNames[paper.BankID], len(previewQuestions), hasSurplus, examCounts[paper.PaperID])
	return &PaperPreviewDTO{
		Paper:        paperDTO,
		HasSurplus:   hasSurplus,
		SamePaperTip: sameTip,
		Questions:    previewQuestions,
	}, nil
}

// BuildPaperDefinition 读取试卷完整定义（供预览、考核冻结快照及模拟练习复用）。
func (s *TheoryPaperService) BuildPaperDefinition(ctx context.Context, row model.Paper) (theory.Paper, error) {
	paperID, err := uuid.Parse(row.PaperID)
	if err != nil {
		return theory.Paper{}, WrapBizError("试卷 ID 格式异常", err)
	}
	bankID, err := uuid.Parse(row.BankID)
	if err != nil {
		return theory.Paper{}, WrapBizError("题库 ID 格式异常", err)
	}
	def := theory.Paper{
		PaperID:         paperID,
		Name:            row.PaperName,
		Detail:          row.PaperDetail,
		BankID:          bankID,
		TotalScore:      row.TotalScore,
		GradeScale:      int(row.GradeScale),
		ExcellentScore:  row.ExcellentScore,
		GoodScore:       row.GoodScore,
		PassScore:       row.PassScore,
		DurationSeconds: row.DurationSeconds,
		Mode:            int(row.PaperMode),
		Questions:       []theory.PaperQuestion{},
		Rules:           []theory.Rule{},
	}
	if def.Mode == theory.ModeFixed {
		items, err := s.papers.ListQuestions(ctx, row.PaperID)
		if err != nil {
			return def, WrapBizError("读取固定卷试题失败", err)
		}
		for _, item := range items {
			qid, err := uuid.Parse(item.QuestionID)
			if err != nil {
				return def, WrapBizError("固定卷试题 ID 格式异常", err)
			}
			def.Questions = append(def.Questions, theory.PaperQuestion{
				QuestionID: qid,
				Score:      item.Score,
				Sort:       item.QuestionSort,
			})
		}
		return def, nil
	}
	ruleRows, err := s.papers.ListRules(ctx, row.PaperID)
	if err != nil {
		return def, WrapBizError("读取随机卷规则失败", err)
	}
	def.Rules, err = decodeModelRules(ruleRows)
	if err != nil {
		return def, WrapBizError("解析随机卷规则失败", err)
	}
	return def, nil
}

// loadPoolQuestions 加载指定题库的轻量化抽题题池。
func (s *TheoryPaperService) loadPoolQuestions(ctx context.Context, bankID string) ([]theory.PoolQuestion, error) {
	rows, err := s.questions.ListPoolByBank(ctx, bankID)
	if err != nil {
		return nil, WrapBizError("查询题库题池失败", err)
	}
	pool := make([]theory.PoolQuestion, 0, len(rows))
	for _, row := range rows {
		qid, err := uuid.Parse(row.QuestionID)
		if err != nil {
			continue
		}
		var kid *uuid.UUID
		if row.KnowledgeID != nil && strings.TrimSpace(*row.KnowledgeID) != "" {
			if parsed, err := uuid.Parse(strings.TrimSpace(*row.KnowledgeID)); err == nil && parsed != uuid.Nil {
				kid = &parsed
			}
		}
		pool = append(pool, theory.PoolQuestion{
			ID:           qid,
			Type:         int(row.QuestionType),
			KnowledgeID:  kid,
			DefaultScore: row.DefaultScore,
		})
	}
	return pool, nil
}

// decodeModelRules 将数据库 PaperRule 行解码为 pkg/theory.Rule 切片。
func decodeModelRules(rows []model.PaperRule) ([]theory.Rule, error) {
	rules := make([]theory.Rule, 0, len(rows))
	for _, row := range rows {
		kIDs := make([]uuid.UUID, 0)
		if strings.TrimSpace(row.KnowledgeIDs) != "" {
			if err := json.Unmarshal([]byte(row.KnowledgeIDs), &kIDs); err != nil {
				return nil, err
			}
		}
		scores := make([]float64, 0)
		if strings.TrimSpace(row.DefaultScores) != "" {
			if err := json.Unmarshal([]byte(row.DefaultScores), &scores); err != nil {
				return nil, err
			}
		}
		var qType *int
		if row.QuestionType != nil {
			v := int(*row.QuestionType)
			qType = &v
		}
		rules = append(rules, theory.Rule{
			QuestionType:  qType,
			KnowledgeIDs:  kIDs,
			DefaultScores: scores,
			PickCount:     row.PickCount,
			ScoreEach:     row.ScoreEach,
			Sort:          row.RuleSort,
		})
	}
	return rules, nil
}

// computePaperHasSurplus 判断随机卷是否真正存在题目余量：
// 必须同时满足：全部规则命中题目的去重并集数量 > 总抽取题数，且至少有一条规则自身候选数 > 抽取数。
// 避免规则候选池重叠（例如总池 10 题、规则 1 任选 5 题 + 规则 2 限定知识点 5 题）时误判存在余量。
func computePaperHasSurplus(mode int, rules []theory.Rule, pool []theory.PoolQuestion) bool {
	if mode != theory.ModeRandom || len(rules) == 0 {
		return false
	}
	totalPick := 0
	anyRuleHasExtra := false
	matchedUnion := make(map[uuid.UUID]struct{})
	for _, rule := range rules {
		totalPick += rule.PickCount
		cnt := 0
		for _, q := range pool {
			if rule.Match(q) {
				cnt++
				matchedUnion[q.ID] = struct{}{}
			}
		}
		if cnt > rule.PickCount {
			anyRuleHasExtra = true
		}
	}
	return anyRuleHasExtra && len(matchedUnion) > totalPick
}

// newTheoryRand 使用加密随机源生成独立随机数生成器，避免高并发下同纳秒撞种子。
func newTheoryRand() *mrand.Rand {
	var b [8]byte
	if _, err := crand.Read(b[:]); err == nil {
		return mrand.New(mrand.NewSource(int64(binary.LittleEndian.Uint64(b[:]))))
	}
	return mrand.New(mrand.NewSource(time.Now().UnixNano()))
}
