package service

import (
	"exam-theory/internal/model"
	"exam-theory/pkg/theory"
)

// TheoryMetaOption 理论考核固定字典项，供前端下拉框统一取值。
type TheoryMetaOption struct {
	Value int    `json:"value"` // 字典数值
	Label string `json:"label"` // 中文展示标签
}

// TheoryMetaStringOption 字符串枚举字典项（如准入模式）。
type TheoryMetaStringOption struct {
	Value string `json:"value"` // 枚举字符串值
	Label string `json:"label"` // 中文展示标签
}

// TheoryMeta 理论考核系统固定字典集合（题型、评定制、组卷模式、答卷状态、交卷方式、准入模式、练习类型与状态）。
type TheoryMeta struct {
	QuestionTypes  []TheoryMetaOption       `json:"question_types"`  // 试题类型字典
	GradeScales    []TheoryMetaOption       `json:"grade_scales"`    // 成绩评定制字典
	PaperModes     []TheoryMetaOption       `json:"paper_modes"`     // 组卷模式字典
	AttemptStatus  []TheoryMetaOption       `json:"attempt_status"`  // 正式答卷状态字典
	SubmitTypes    []TheoryMetaOption       `json:"submit_types"`    // 交卷方式字典
	AccessModes    []TheoryMetaStringOption `json:"access_modes"`    // 考核准入模式字典
	RevealModes    []TheoryMetaStringOption `json:"reveal_modes"`    // 交卷后对错/答案解析展示策略字典
	PracticeTypes  []TheoryMetaOption       `json:"practice_types"`  // 理论练习类型字典
	PracticeStatus []TheoryMetaOption       `json:"practice_status"` // 理论练习状态字典
}

// GetTheoryMeta 返回理论考核固定字典，不访问数据库。
func GetTheoryMeta() TheoryMeta {
	return TheoryMeta{
		QuestionTypes: []TheoryMetaOption{
			{Value: theory.TypeJudge, Label: theory.TypeName(theory.TypeJudge)},
			{Value: theory.TypeSingle, Label: theory.TypeName(theory.TypeSingle)},
			{Value: theory.TypeMulti, Label: theory.TypeName(theory.TypeMulti)},
			{Value: theory.TypeFill, Label: theory.TypeName(theory.TypeFill)},
		},
		GradeScales: []TheoryMetaOption{
			{Value: theory.ScaleFour, Label: "四级制"},
			{Value: theory.ScaleTwo, Label: "两级制"},
		},
		PaperModes: []TheoryMetaOption{
			{Value: theory.ModeFixed, Label: "固定试题"},
			{Value: theory.ModeRandom, Label: "随机试题"},
		},
		AttemptStatus: []TheoryMetaOption{
			{Value: int(model.AttemptStatusRunning), Label: "进行中"},
			{Value: int(model.AttemptStatusSubmitted), Label: "已交卷"},
			{Value: int(model.AttemptStatusVoided), Label: "已作废"},
		},
		SubmitTypes: []TheoryMetaOption{
			{Value: int(model.SubmitTypeSelf), Label: "学员交卷"},
			{Value: int(model.SubmitTypeTimeout), Label: "超时自动交卷"},
			{Value: int(model.SubmitTypeCollect), Label: "监考收卷"},
		},
		AccessModes: []TheoryMetaStringOption{
			{Value: model.AccessModeWhitelist, Label: "仅名单内考生"},
			{Value: model.AccessModeOpen, Label: "扫码即考"},
		},
		RevealModes: []TheoryMetaStringOption{
			{Value: model.RevealModeAfterEnd, Label: "考核结束后展示"},
			{Value: model.RevealModeImmediate, Label: "交卷后立即展示"},
			{Value: model.RevealModeNever, Label: "不展示"},
		},
		PracticeTypes: []TheoryMetaOption{
			{Value: int(model.PracticeTypeBank), Label: "题库练习"},
			{Value: int(model.PracticeTypeMock), Label: "模拟练习"},
		},
		PracticeStatus: []TheoryMetaOption{
			{Value: int(model.PracticeStatusRunning), Label: "进行中"},
			{Value: int(model.PracticeStatusFinished), Label: "已完成"},
		},
	}
}
