package db

import (
	"fmt"

	"gorm.io/gorm"
)

// InitSchema 执行受控 DDL 建表（不使用 GORM AutoMigrate，确保兼容 PG 14 与 OpenGauss 6.0.6）。
// 所有表均以 exam_theory_ 开头，主键为应用层生成的 UUID（varchar(36)），JSON 内容以 text 存储。
func InitSchema(gormDB *gorm.DB) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS exam_theory_dept (
			dept_id varchar(36) PRIMARY KEY,
			parent_id varchar(36) NOT NULL DEFAULT '',
			dept_name varchar(100) NOT NULL,
			dept_sort integer NOT NULL DEFAULT 0,
			create_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			update_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			delete_at timestamptz
		)`,
		`CREATE TABLE IF NOT EXISTS exam_theory_user (
			user_id varchar(36) PRIMARY KEY,
			source varchar(32) NOT NULL DEFAULT 'local',
			external_id varchar(64) NOT NULL DEFAULT '',
			identity_no varchar(64) NOT NULL DEFAULT '',
			account varchar(64) NOT NULL DEFAULT '',
			password_hash varchar(128) NOT NULL DEFAULT '',
			name varchar(64) NOT NULL,
			dept_id varchar(36) NOT NULL DEFAULT '',
			dept_name varchar(200) NOT NULL DEFAULT '',
			role varchar(20) NOT NULL DEFAULT 'examinee',
			status smallint NOT NULL DEFAULT 1,
			token_version integer NOT NULL DEFAULT 1,
			create_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			update_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			delete_at timestamptz
		)`,
		`CREATE TABLE IF NOT EXISTS exam_theory_user_register (
			register_id varchar(36) PRIMARY KEY,
			account varchar(64) NOT NULL DEFAULT '',
			identity_no varchar(64) NOT NULL DEFAULT '',
			password_hash varchar(128) NOT NULL,
			name varchar(64) NOT NULL,
			dept_id varchar(36) NOT NULL DEFAULT '',
			dept_name varchar(200) NOT NULL DEFAULT '',
			role varchar(20) NOT NULL DEFAULT 'examinee',
			audit_status smallint NOT NULL DEFAULT 0,
			audit_remark varchar(500) NOT NULL DEFAULT '',
			audit_user_id varchar(36) NOT NULL DEFAULT '',
			audit_user_name varchar(64) NOT NULL DEFAULT '',
			audit_at timestamptz,
			created_user_id varchar(36) NOT NULL DEFAULT '',
			create_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			update_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS exam_theory_file (
			file_id varchar(36) PRIMARY KEY,
			file_name varchar(255) NOT NULL,
			file_type varchar(64) NOT NULL DEFAULT '',
			file_size bigint NOT NULL DEFAULT 0,
			file_path varchar(500) NOT NULL,
			file_hash varchar(128) NOT NULL DEFAULT '',
			create_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS exam_theory_bank (
			bank_id varchar(36) PRIMARY KEY,
			bank_name varchar(100) NOT NULL,
			bank_detail text NOT NULL DEFAULT '',
			create_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			update_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			delete_at timestamptz
		)`,
		`CREATE TABLE IF NOT EXISTS exam_theory_knowledge (
			knowledge_id varchar(36) PRIMARY KEY,
			bank_id varchar(36) NOT NULL,
			knowledge_name varchar(100) NOT NULL,
			knowledge_sort integer NOT NULL DEFAULT 0,
			create_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			update_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			delete_at timestamptz
		)`,
		`CREATE TABLE IF NOT EXISTS exam_theory_question (
			question_id varchar(36) PRIMARY KEY,
			bank_id varchar(36) NOT NULL,
			question_type smallint NOT NULL,
			knowledge_id varchar(36),
			default_score numeric(6,2) NOT NULL,
			stem text NOT NULL,
			image_file_id varchar(36),
			question_options text NOT NULL DEFAULT '[]',
			question_answer text NOT NULL DEFAULT '{}',
			analysis text NOT NULL DEFAULT '',
			create_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			update_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			delete_at timestamptz
		)`,
		`CREATE TABLE IF NOT EXISTS exam_theory_paper (
			paper_id varchar(36) PRIMARY KEY,
			bank_id varchar(36) NOT NULL,
			paper_name varchar(100) NOT NULL,
			paper_detail text NOT NULL DEFAULT '',
			total_score numeric(7,2) NOT NULL,
			grade_scale smallint NOT NULL,
			excellent_score numeric(7,2) NOT NULL DEFAULT 0,
			good_score numeric(7,2) NOT NULL DEFAULT 0,
			pass_score numeric(7,2) NOT NULL DEFAULT 0,
			duration_seconds integer NOT NULL DEFAULT 0,
			paper_mode smallint NOT NULL,
			create_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			update_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			delete_at timestamptz
		)`,
		`CREATE TABLE IF NOT EXISTS exam_theory_paper_question (
			id varchar(36) PRIMARY KEY,
			paper_id varchar(36) NOT NULL,
			question_id varchar(36) NOT NULL,
			score numeric(6,2) NOT NULL,
			question_sort integer NOT NULL DEFAULT 0,
			create_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS exam_theory_paper_rule (
			rule_id varchar(36) PRIMARY KEY,
			paper_id varchar(36) NOT NULL,
			question_type smallint,
			knowledge_ids text NOT NULL DEFAULT '[]',
			default_scores text NOT NULL DEFAULT '[]',
			pick_count integer NOT NULL,
			score_each numeric(6,2) NOT NULL,
			rule_sort integer NOT NULL DEFAULT 0,
			create_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS exam_theory_exam (
			exam_id varchar(36) PRIMARY KEY,
			title varchar(120) NOT NULL,
			description text NOT NULL DEFAULT '',
			paper_id varchar(36) NOT NULL,
			paper_snapshot text NOT NULL,
			entry_code varchar(32) NOT NULL,
			access_mode varchar(16) NOT NULL DEFAULT 'whitelist',
			show_judge_mode varchar(16) NOT NULL DEFAULT 'after_end',
			show_answer_mode varchar(16) NOT NULL DEFAULT 'after_end',
			start_at timestamptz,
			end_at timestamptz,
			is_open boolean NOT NULL DEFAULT true,
			auto_open_done boolean NOT NULL DEFAULT false,
			external_exam_id varchar(64) NOT NULL DEFAULT '',
			callback_url varchar(255) NOT NULL DEFAULT '',
			create_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			update_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			delete_at timestamptz
		)`,
		`CREATE TABLE IF NOT EXISTS exam_theory_exam_participant (
			participant_id varchar(36) PRIMARY KEY,
			exam_id varchar(36) NOT NULL,
			user_id varchar(36) NOT NULL DEFAULT '',
			identity_no varchar(64) NOT NULL DEFAULT '',
			user_name varchar(64) NOT NULL DEFAULT '',
			user_code varchar(64) NOT NULL DEFAULT '',
			dept_name varchar(200) NOT NULL DEFAULT '',
			external_user_id varchar(64) NOT NULL DEFAULT '',
			create_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			update_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS exam_theory_attempt (
			attempt_id varchar(36) PRIMARY KEY,
			exam_id varchar(36) NOT NULL,
			participant_id varchar(36) NOT NULL,
			user_id varchar(36) NOT NULL,
			status smallint NOT NULL DEFAULT 1,
			paper_snapshot text NOT NULL,
			total_score numeric(7,2) NOT NULL,
			question_count integer NOT NULL DEFAULT 0,
			start_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			deadline_at timestamptz,
			submit_at timestamptz,
			submit_type smallint NOT NULL DEFAULT 0,
			score numeric(7,2),
			level_code varchar(20) NOT NULL DEFAULT '',
			void_reason text NOT NULL DEFAULT '',
			void_user varchar(64) NOT NULL DEFAULT '',
			void_at timestamptz,
			create_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			update_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS exam_theory_attempt_question (
			id varchar(36) PRIMARY KEY,
			attempt_id varchar(36) NOT NULL,
			question_id varchar(36) NOT NULL,
			question_sort integer NOT NULL DEFAULT 0,
			question_type smallint NOT NULL,
			knowledge_name varchar(100) NOT NULL DEFAULT '',
			stem text NOT NULL,
			image_file_id varchar(36),
			image_path varchar(500) NOT NULL DEFAULT '',
			question_options text NOT NULL DEFAULT '[]',
			question_answer text NOT NULL DEFAULT '{}',
			analysis text NOT NULL DEFAULT '',
			score numeric(6,2) NOT NULL,
			user_answer text,
			answer_at timestamptz,
			is_correct boolean,
			got_score numeric(6,2)
		)`,
		`CREATE TABLE IF NOT EXISTS exam_theory_practice (
			practice_id varchar(36) PRIMARY KEY,
			user_id varchar(36) NOT NULL,
			practice_type smallint NOT NULL,
			status smallint NOT NULL DEFAULT 1,
			bank_id varchar(36) NOT NULL,
			bank_name varchar(100) NOT NULL DEFAULT '',
			paper_id varchar(36),
			paper_name varchar(100) NOT NULL DEFAULT '',
			grade_scale smallint NOT NULL DEFAULT 0,
			pass_score numeric(7,2) NOT NULL DEFAULT 0,
			good_score numeric(7,2) NOT NULL DEFAULT 0,
			excellent_score numeric(7,2) NOT NULL DEFAULT 0,
			total_score numeric(7,2) NOT NULL DEFAULT 0,
			duration_seconds integer NOT NULL DEFAULT 0,
			question_count integer NOT NULL DEFAULT 0,
			answered_count integer NOT NULL DEFAULT 0,
			correct_count integer NOT NULL DEFAULT 0,
			requested_count integer NOT NULL DEFAULT 0,
			score numeric(7,2),
			level_code varchar(20) NOT NULL DEFAULT '',
			config text NOT NULL DEFAULT '{}',
			start_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			deadline_at timestamptz,
			finish_at timestamptz,
			create_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			update_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
			delete_at timestamptz
		)`,
		`CREATE TABLE IF NOT EXISTS exam_theory_practice_question (
			id varchar(36) PRIMARY KEY,
			practice_id varchar(36) NOT NULL,
			question_id varchar(36) NOT NULL,
			question_sort integer NOT NULL DEFAULT 0,
			question_type smallint NOT NULL,
			knowledge_name varchar(100) NOT NULL DEFAULT '',
			stem text NOT NULL,
			image_file_id varchar(36),
			image_path varchar(500) NOT NULL DEFAULT '',
			question_options text NOT NULL DEFAULT '[]',
			question_answer text NOT NULL DEFAULT '{}',
			analysis text NOT NULL DEFAULT '',
			score numeric(6,2) NOT NULL DEFAULT 0,
			user_answer text,
			answered boolean NOT NULL DEFAULT false,
			is_correct boolean,
			got_score numeric(6,2),
			answer_at timestamptz
		)`,
		// 索引
		`CREATE INDEX IF NOT EXISTS idx_et_dept_parent ON exam_theory_dept(parent_id, dept_sort)`,
		`CREATE INDEX IF NOT EXISTS idx_et_user_account ON exam_theory_user(account)`,
		`CREATE INDEX IF NOT EXISTS idx_et_user_reg_status ON exam_theory_user_register(audit_status, create_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_et_user_reg_account ON exam_theory_user_register(account)`,
		`CREATE INDEX IF NOT EXISTS idx_et_user_reg_identity ON exam_theory_user_register(identity_no)`,
		`CREATE INDEX IF NOT EXISTS idx_et_user_identity ON exam_theory_user(identity_no)`,
		`CREATE INDEX IF NOT EXISTS idx_et_user_source_ext ON exam_theory_user(source, external_id)`,
		`CREATE INDEX IF NOT EXISTS idx_et_file_hash ON exam_theory_file(file_hash)`,
		`CREATE INDEX IF NOT EXISTS idx_et_knowledge_bank ON exam_theory_knowledge(bank_id)`,
		`CREATE INDEX IF NOT EXISTS idx_et_question_bank ON exam_theory_question(bank_id, question_type)`,
		`CREATE INDEX IF NOT EXISTS idx_et_question_knowledge ON exam_theory_question(knowledge_id)`,
		`CREATE INDEX IF NOT EXISTS idx_et_paper_bank ON exam_theory_paper(bank_id)`,
		`CREATE INDEX IF NOT EXISTS idx_et_paper_q_paper ON exam_theory_paper_question(paper_id)`,
		`CREATE INDEX IF NOT EXISTS idx_et_paper_q_question ON exam_theory_paper_question(question_id)`,
		`CREATE INDEX IF NOT EXISTS idx_et_paper_rule_paper ON exam_theory_paper_rule(paper_id)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uk_et_exam_entry_code ON exam_theory_exam(entry_code)`,
		`CREATE INDEX IF NOT EXISTS idx_et_exam_paper ON exam_theory_exam(paper_id)`,
		`CREATE INDEX IF NOT EXISTS idx_et_exam_external ON exam_theory_exam(external_exam_id)`,
		`CREATE INDEX IF NOT EXISTS idx_et_participant_exam ON exam_theory_exam_participant(exam_id)`,
		`CREATE INDEX IF NOT EXISTS idx_et_participant_identity ON exam_theory_exam_participant(exam_id, identity_no)`,
		`CREATE INDEX IF NOT EXISTS idx_et_participant_user ON exam_theory_exam_participant(exam_id, user_id)`,
		`CREATE INDEX IF NOT EXISTS idx_et_participant_user_only ON exam_theory_exam_participant(user_id)`,
		`CREATE INDEX IF NOT EXISTS idx_et_participant_identity_only ON exam_theory_exam_participant(identity_no)`,
		`CREATE INDEX IF NOT EXISTS idx_et_attempt_exam ON exam_theory_attempt(exam_id)`,
		`CREATE INDEX IF NOT EXISTS idx_et_attempt_participant ON exam_theory_attempt(participant_id)`,
		`CREATE INDEX IF NOT EXISTS idx_et_attempt_status_deadline ON exam_theory_attempt(status, deadline_at)`,
		`CREATE INDEX IF NOT EXISTS idx_et_attempt_q_attempt ON exam_theory_attempt_question(attempt_id, question_sort)`,
		`CREATE INDEX IF NOT EXISTS idx_et_practice_user ON exam_theory_practice(user_id, status, create_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_et_practice_status_deadline ON exam_theory_practice(status, deadline_at)`,
		`CREATE INDEX IF NOT EXISTS idx_et_practice_q_practice ON exam_theory_practice_question(practice_id, question_sort)`,
	}

	for _, stmt := range statements {
		if err := gormDB.Exec(stmt).Error; err != nil {
			return fmt.Errorf("初始化数据表失败: %w", err)
		}
	}

	// 历史表增量补列入口：后续为已有表新增字段时，除同步更新上方 CREATE TABLE、Model 与 schema_comments.go 外，
	// 只需在此处追加一条 ColumnMigration，启动时会自动按库内实际列状态幂等补齐。
	columnMigrations := []ColumnMigration{
		{Table: "exam_theory_user", Column: "dept_id", Definition: "varchar(36) NOT NULL DEFAULT ''"},
		{Table: "exam_theory_user", Column: "token_version", Definition: "integer NOT NULL DEFAULT 1"},
		{Table: "exam_theory_user_register", Column: "dept_id", Definition: "varchar(36) NOT NULL DEFAULT ''"},
		{Table: "exam_theory_exam", Column: "auto_open_done", Definition: "boolean NOT NULL DEFAULT false"},
		{Table: "exam_theory_exam", Column: "show_judge_mode", Definition: "varchar(16) NOT NULL DEFAULT 'after_end'"},
		{Table: "exam_theory_exam", Column: "show_answer_mode", Definition: "varchar(16) NOT NULL DEFAULT 'after_end'"},
	}
	for _, m := range columnMigrations {
		if err := AddColumnIfMissing(gormDB, m.Table, m.Column, m.Definition); err != nil {
			return err
		}
	}

	// 依赖增量列的索引在补列之后创建，确保老库升级不报错。
	postMigrationStatements := []string{
		`CREATE INDEX IF NOT EXISTS idx_et_user_dept ON exam_theory_user(dept_id)`,
		`CREATE INDEX IF NOT EXISTS idx_et_exam_auto_open ON exam_theory_exam(is_open, auto_open_done, start_at)`,
	}
	for _, stmt := range postMigrationStatements {
		if err := gormDB.Exec(stmt).Error; err != nil {
			return fmt.Errorf("初始化增量索引失败: %w", err)
		}
	}
	return nil
}

// ColumnMigration 描述一次针对已有表的增量补列项。
type ColumnMigration struct {
	Table      string // 目标表名（小写）
	Column     string // 新增列名（小写）
	Definition string // 列类型与约束定义（如 "varchar(32) NOT NULL DEFAULT ''"）
}

// AddColumnIfMissing 兼容 PG 14 / OpenGauss 6.0.6 / MySQL 8 的安全补列辅助函数（禁止使用 ADD COLUMN IF NOT EXISTS）。
func AddColumnIfMissing(gormDB *gorm.DB, tableName, columnName, columnDef string) error {
	var count int64
	query := `SELECT count(*) FROM information_schema.columns WHERE table_schema = CURRENT_SCHEMA() AND table_name = ? AND column_name = ?`
	if gormDB.Dialector.Name() == "mysql" {
		query = `SELECT count(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?`
	}
	if err := gormDB.Raw(query, tableName, columnName).Scan(&count).Error; err != nil {
		return fmt.Errorf("检查列 %s.%s 是否存在失败: %w", tableName, columnName, err)
	}
	if count > 0 {
		return nil
	}
	ddl := fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s`, tableName, columnName, columnDef)
	if err := gormDB.Exec(ddl).Error; err != nil {
		return fmt.Errorf("补列 %s.%s 失败: %w", tableName, columnName, err)
	}
	return nil
}
