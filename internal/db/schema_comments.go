package db

import (
	"fmt"
	"strings"

	"gorm.io/gorm"
)

type tableCommentSpec struct {
	Table   string
	Comment string
	Columns map[string]string
}

// InitSchemaComments 同步 exam_theory_* 全部数据表及字段的数据库注释（PG 14 / OpenGauss 6.0.6 兼容）。
// 启动时调用，若个别权限不足等异常导致失败，调用方记录 warn 日志即可，不阻断服务启动。
func InitSchemaComments(gormDB *gorm.DB) error {
	specs := []tableCommentSpec{
		{
			Table:   "exam_theory_dept",
			Comment: "精简版部门/单位树表",
			Columns: map[string]string{
				"dept_id":   "部门主键 UUID",
				"parent_id": "上级部门 ID（为空表示顶级部门）",
				"dept_name": "部门名称（同级唯一）",
				"dept_sort": "同级排序号（升序）",
				"create_at": "创建时间",
				"update_at": "更新时间",
				"delete_at": "软删除时间（为空表示未删除）",
			},
		},
		{
			Table:   "exam_theory_user",
			Comment: "人员主表（独立模式）兼组件镜像表（组件模式）",
			Columns: map[string]string{
				"user_id":       "人员主键 UUID",
				"source":        "人员来源：local 本系统 / host 宿主同步",
				"external_id":   "外部宿主系统用户 ID（独立模式为空）",
				"identity_no":   "证件号/工号（跨系统唯一对齐键，统一大写）",
				"account":       "登录账号（独立模式使用）",
				"password_hash": "bcrypt 密码哈希（组件模式可为空）",
				"name":          "姓名",
				"dept_id":       "所属部门 ID（关联 exam_theory_dept.dept_id）",
				"dept_name":     "所属部门/单位名称（冗余快照）",
				"role":          "角色：admin 管理员 / manager 考务教员 / examinee 考生",
				"status":        "账号状态：1 正常 / 0 停用",
				"token_version": "登录凭证版本号（改密/改角色/停用/删除时递增以立即失效旧 JWT）",
				"create_at":     "创建时间",
				"update_at":     "更新时间",
				"delete_at":     "软删除时间（为空表示未删除）",
			},
		},
		{
			Table:   "exam_theory_user_register",
			Comment: "自助注册申请表（审核通过后写入 exam_theory_user）",
			Columns: map[string]string{
				"register_id":     "注册申请主键 UUID",
				"account":         "申请登录账号",
				"identity_no":     "申请证件号/工号（统一大写）",
				"password_hash":   "bcrypt 密码哈希",
				"name":            "申请人姓名",
				"dept_id":         "申请所属部门 ID（关联 exam_theory_dept.dept_id）",
				"dept_name":       "所属部门/单位名称",
				"role":            "申请角色：examinee 考生 / manager 考务教员",
				"audit_status":    "审核状态：0 待审核 / 1 已通过 / 2 已驳回",
				"audit_remark":    "审核备注/驳回原因",
				"audit_user_id":   "审核人 ID",
				"audit_user_name": "审核人姓名快照",
				"audit_at":        "审核时间",
				"created_user_id": "审核通过后生成的正式人员 ID",
				"create_at":       "提交申请时间",
				"update_at":       "更新时间",
			},
		},
		{
			Table:   "exam_theory_file",
			Comment: "上传文件元数据表（题图等附件）",
			Columns: map[string]string{
				"file_id":   "文件主键 UUID",
				"file_name": "原始文件名",
				"file_type": "文件扩展名（不含点）",
				"file_size": "文件大小（字节）",
				"file_path": "相对访问路径",
				"file_hash": "文件内容 SHA256 哈希（用于去重）",
				"create_at": "上传时间",
			},
		},
		{
			Table:   "exam_theory_bank",
			Comment: "理论题库表",
			Columns: map[string]string{
				"bank_id":     "题库主键 UUID",
				"bank_name":   "题库名称",
				"bank_detail": "题库说明",
				"create_at":   "创建时间",
				"update_at":   "更新时间",
				"delete_at":   "软删除时间",
			},
		},
		{
			Table:   "exam_theory_knowledge",
			Comment: "题库知识点分类表",
			Columns: map[string]string{
				"knowledge_id":   "知识点主键 UUID",
				"bank_id":        "所属题库 ID",
				"knowledge_name": "知识点名称",
				"knowledge_sort": "排序号（升序）",
				"create_at":      "创建时间",
				"update_at":      "更新时间",
				"delete_at":      "软删除时间",
			},
		},
		{
			Table:   "exam_theory_question",
			Comment: "理论试题表",
			Columns: map[string]string{
				"question_id":      "试题主键 UUID",
				"bank_id":          "所属题库 ID",
				"question_type":    "题型：1 判断题 / 2 单选题 / 3 多选题 / 4 填空题",
				"knowledge_id":     "所属知识点 ID（为空表示未分类）",
				"default_score":    "试题默认分值",
				"stem":             "题干内容（填空题用 {1}、{2} 标出空位）",
				"image_file_id":    "题干配图文件 ID（关联 exam_theory_file.file_id）",
				"question_options": "选项列表 JSON 文本",
				"question_answer":  "标准答案 JSON 文本",
				"analysis":         "题目解析说明",
				"create_at":        "创建时间",
				"update_at":        "更新时间",
				"delete_at":        "软删除时间",
			},
		},
		{
			Table:   "exam_theory_paper",
			Comment: "理论试卷模板表（支持固定卷与随机卷）",
			Columns: map[string]string{
				"paper_id":         "试卷主键 UUID",
				"bank_id":          "来源题库 ID",
				"paper_name":       "试卷名称",
				"paper_detail":     "试卷说明",
				"total_score":      "试卷满分",
				"grade_scale":      "评定制：4 四级制 / 2 两级制",
				"excellent_score":  "优秀分数线（四级制有效）",
				"good_score":       "良好分数线（四级制有效）",
				"pass_score":       "及格/合格分数线",
				"duration_seconds": "答题时长（秒，0 表示不限时）",
				"paper_mode":       "组卷模式：1 固定试题 / 2 随机抽题",
				"create_at":        "创建时间",
				"update_at":        "更新时间",
				"delete_at":        "软删除时间",
			},
		},
		{
			Table:   "exam_theory_paper_question",
			Comment: "固定试卷题目明细表",
			Columns: map[string]string{
				"id":            "明细主键 UUID",
				"paper_id":      "所属试卷 ID",
				"question_id":   "试题 ID",
				"score":         "该题在本试卷中的分值",
				"question_sort": "试卷内排序号（升序）",
				"create_at":     "创建时间",
			},
		},
		{
			Table:   "exam_theory_paper_rule",
			Comment: "随机试卷抽题规则表",
			Columns: map[string]string{
				"rule_id":        "规则主键 UUID",
				"paper_id":       "所属试卷 ID",
				"question_type":  "限定题型（为空表示不限题型）",
				"knowledge_ids":  "限定知识点 ID 列表 JSON（全零 UUID 表示未分类）",
				"default_scores": "限定试题默认分值列表 JSON",
				"pick_count":     "本规则抽取题量",
				"score_each":     "本规则每题分值",
				"rule_sort":      "规则排序号（升序）",
				"create_at":      "创建时间",
			},
		},
		{
			Table:   "exam_theory_exam",
			Comment: "独立考核场次表（直接绑定试卷并提供扫码入口）",
			Columns: map[string]string{
				"exam_id":          "考核场次主键 UUID",
				"title":            "考核名称",
				"description":      "考核说明/考场须知",
				"paper_id":         "绑定的源试卷 ID",
				"paper_snapshot":   "冻结的试卷与题目快照 JSON",
				"entry_code":       "扫码入口唯一短码（支持刷新作废旧码）",
				"access_mode":      "准入模式：whitelist 仅名单内 / open 扫码即考",
				"show_judge_mode":  "交卷后逐题对错与得分展示策略：never 不展示 / immediate 交卷后立即展示 / after_end 考核结束或关闭后展示",
				"show_answer_mode": "交卷后标准答案与解析展示策略：never 不展示 / immediate 交卷后立即展示 / after_end 考核结束或关闭后展示",
				"start_at":         "考核开始时间（为空表示不限）",
				"end_at":           "考核截止时间（为空表示不限）",
				"is_open":          "是否开放答题（考务手动开关）",
				"auto_open_done":   "是否已完成到点自动开放（防止手动关闭后被定时任务重复打开）",
				"external_exam_id": "外部宿主考核 ID（组件模式预留）",
				"callback_url":     "成绩回调 Webhook 地址（组件模式预留）",
				"create_at":        "创建时间",
				"update_at":        "更新时间",
				"delete_at":        "软删除时间",
			},
		},
		{
			Table:   "exam_theory_exam_participant",
			Comment: "考核场次考生名单快照表",
			Columns: map[string]string{
				"participant_id":   "参试记录主键 UUID",
				"exam_id":          "所属考核场次 ID",
				"user_id":          "关联本系统人员 ID",
				"identity_no":      "考生证件号/工号（扫码匹配键）",
				"user_name":        "考生姓名快照",
				"user_code":        "考生编号/考号快照",
				"dept_name":        "考生所属部门/单位快照",
				"external_user_id": "外部宿主考生记录 ID（组件模式预留）",
				"create_at":        "加入名单时间",
				"update_at":        "更新时间",
			},
		},
		{
			Table:   "exam_theory_attempt",
			Comment: "正式考试答卷主表",
			Columns: map[string]string{
				"attempt_id":     "答卷主键 UUID",
				"exam_id":        "所属考核场次 ID",
				"participant_id": "对应参试名单记录 ID",
				"user_id":        "答题人员 ID",
				"status":         "答卷状态：1 进行中 / 2 已交卷 / 3 已作废",
				"paper_snapshot": "开考时冻结的试卷配置快照 JSON",
				"total_score":    "本卷满分",
				"question_count": "本卷题目总数",
				"start_at":       "开考时间",
				"deadline_at":    "截止交卷时间（为空表示不限时）",
				"submit_at":      "实际交卷时间",
				"submit_type":    "交卷方式：0 未交卷 / 1 学员交卷 / 2 超时自动交卷 / 3 监考收卷",
				"score":          "最终得分",
				"level_code":     "评定等级代码",
				"void_reason":    "作废原因",
				"void_user":      "作废操作人",
				"void_at":        "作废时间",
				"create_at":      "创建时间",
				"update_at":      "更新时间",
			},
		},
		{
			Table:   "exam_theory_attempt_question",
			Comment: "正式考试答卷题目快照与作答明细表",
			Columns: map[string]string{
				"id":               "答卷题目主键 UUID",
				"attempt_id":       "所属答卷 ID",
				"question_id":      "来源试题 ID",
				"question_sort":    "答卷内题号顺序（升序）",
				"question_type":    "题型：1 判断 / 2 单选 / 3 多选 / 4 填空",
				"knowledge_name":   "知识点名称快照",
				"stem":             "题干快照",
				"image_file_id":    "题图文件 ID 快照",
				"image_path":       "题图访问路径快照",
				"question_options": "选项快照 JSON",
				"question_answer":  "标准答案快照 JSON",
				"analysis":         "解析快照",
				"score":            "本题满分",
				"user_answer":      "考生作答 JSON（为空表示未作答）",
				"answer_at":        "最后作答时间",
				"is_correct":       "是否答对",
				"got_score":        "本题实得分",
			},
		},
		{
			Table:   "exam_theory_practice",
			Comment: "理论练习主表（题库练习/模拟练习，不计入正式考核）",
			Columns: map[string]string{
				"practice_id":      "练习主键 UUID",
				"user_id":          "练习人员 ID",
				"practice_type":    "练习类型：1 题库练习 / 2 模拟练习",
				"status":           "练习状态：1 进行中 / 2 已结束",
				"bank_id":          "来源题库 ID",
				"bank_name":        "来源题库名称快照",
				"paper_id":         "来源试卷 ID（模拟练习有效）",
				"paper_name":       "来源试卷名称快照",
				"grade_scale":      "评定制：4 四级制 / 2 两级制",
				"pass_score":       "及格/合格分数线",
				"good_score":       "良好分数线",
				"excellent_score":  "优秀分数线",
				"total_score":      "本次练习满分",
				"duration_seconds": "练习限时（秒，0 表示不限时）",
				"question_count":   "实际抽取题目总数",
				"answered_count":   "已作答题数",
				"correct_count":    "答对题数",
				"requested_count":  "用户请求抽题数",
				"score":            "模拟练习最终得分",
				"level_code":       "模拟练习评定等级代码",
				"config":           "练习筛选条件配置 JSON",
				"start_at":         "开始时间",
				"deadline_at":      "截止时间（为空表示不限时）",
				"finish_at":        "结束时间",
				"create_at":        "创建时间",
				"update_at":        "更新时间",
				"delete_at":        "软删除时间",
			},
		},
		{
			Table:   "exam_theory_practice_question",
			Comment: "理论练习题目快照与作答明细表",
			Columns: map[string]string{
				"id":               "练习题目主键 UUID",
				"practice_id":      "所属练习 ID",
				"question_id":      "来源试题 ID",
				"question_sort":    "题号顺序（升序）",
				"question_type":    "题型：1 判断 / 2 单选 / 3 多选 / 4 填空",
				"knowledge_name":   "知识点名称快照",
				"stem":             "题干快照",
				"image_file_id":    "题图文件 ID 快照",
				"image_path":       "题图访问路径快照",
				"question_options": "选项快照 JSON",
				"question_answer":  "标准答案快照 JSON",
				"analysis":         "解析快照",
				"score":            "本题分值",
				"user_answer":      "用户作答 JSON",
				"answered":         "是否已作答",
				"is_correct":       "是否答对",
				"got_score":        "本题实得分",
				"answer_at":        "最后作答时间",
			},
		},
	}

	for _, spec := range specs {
		tableSQL := fmt.Sprintf(`COMMENT ON TABLE %s IS '%s'`, spec.Table, escapeSQLComment(spec.Comment))
		if err := gormDB.Exec(tableSQL).Error; err != nil {
			return fmt.Errorf("同步表注释 %s 失败: %w", spec.Table, err)
		}
		for col, comment := range spec.Columns {
			colSQL := fmt.Sprintf(`COMMENT ON COLUMN %s.%s IS '%s'`, spec.Table, col, escapeSQLComment(comment))
			if err := gormDB.Exec(colSQL).Error; err != nil {
				return fmt.Errorf("同步字段注释 %s.%s 失败: %w", spec.Table, col, err)
			}
		}
	}
	return nil
}

func escapeSQLComment(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}
