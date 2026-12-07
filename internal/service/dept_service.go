package service

import (
	"context"
	"strings"
	"unicode/utf8"

	"exam-theory/internal/db"
	"exam-theory/internal/model"
	"exam-theory/internal/repo"

	"github.com/google/uuid"
)

// DeptService 精简版部门树管理业务服务。
type DeptService struct {
	tx    db.TxManager   // 事务管理器
	depts *repo.DeptRepo // 部门数据访问层
	users *repo.UserRepo // 人员数据访问层（删除保护与改名同步）
}

// NewDeptService 创建部门管理业务服务实例。
func NewDeptService(tx db.TxManager, depts *repo.DeptRepo, users *repo.UserRepo) *DeptService {
	return &DeptService{tx: tx, depts: depts, users: users}
}

// DeptDTO 对外返回的部门基础信息。
type DeptDTO struct {
	DeptID   string `json:"dept_id"`   // 部门主键 UUID
	ParentID string `json:"parent_id"` // 上级部门 ID（顶级为空）
	DeptName string `json:"dept_name"` // 部门名称
	DeptSort int    `json:"dept_sort"` // 同级排序号（升序）
	CreateAt string `json:"create_at"` // 创建时间
	UpdateAt string `json:"update_at"` // 更新时间
}

// DeptTreeNode 部门树形节点视图（附带全路径名称与子节点列表）。
type DeptTreeNode struct {
	DeptID      string          `json:"dept_id"`       // 部门主键 UUID
	ParentID    string          `json:"parent_id"`     // 上级部门 ID
	DeptName    string          `json:"dept_name"`     // 本级部门名称
	DeptNameAll string          `json:"dept_name_all"` // 完整层级路径名（如 总队/一大队/三中队）
	DeptSort    int             `json:"dept_sort"`     // 同级排序号（升序）
	Children    []*DeptTreeNode `json:"children"`      // 下级子部门列表
}

// CreateDeptInput 新增部门请求入参。
type CreateDeptInput struct {
	ParentID string `json:"parent_id"` // 上级部门 ID（不传或为空表示顶级部门）
	DeptName string `json:"dept_name"` // 部门名称（必填，同级唯一）
	DeptSort int    `json:"dept_sort"` // 同级排序号（升序，默认 0）
}

// UpdateDeptInput 编辑部门请求入参。
type UpdateDeptInput struct {
	DeptID   string `json:"dept_id"`   // 部门主键 UUID（必填）
	ParentID string `json:"parent_id"` // 上级部门 ID（为空表示调整为顶级部门）
	DeptName string `json:"dept_name"` // 部门名称（必填，同级唯一）
	DeptSort int    `json:"dept_sort"` // 同级排序号（升序）
}

// ToDeptDTO 将部门模型转换为对外视图对象。
func ToDeptDTO(d model.Dept) DeptDTO {
	return DeptDTO{
		DeptID:   d.DeptID,
		ParentID: d.ParentID,
		DeptName: d.DeptName,
		DeptSort: d.DeptSort,
		CreateAt: FormatTime(d.CreateAt),
		UpdateAt: FormatTime(d.UpdateAt),
	}
}

// Tree 查询全部未软删部门并组装为树形结构。
func (s *DeptService) Tree(ctx context.Context) ([]*DeptTreeNode, error) {
	all, err := s.depts.ListAll(ctx)
	if err != nil {
		return nil, WrapBizError("查询部门树失败", err)
	}
	return buildDeptTree(all), nil
}

// CollectSubtreeIDs 返回指定部门及其全部未软删子孙部门的 ID 集合（用于人员列表按部门树筛选）。
func (s *DeptService) CollectSubtreeIDs(ctx context.Context, rootDeptID string) ([]string, error) {
	rootDeptID = strings.TrimSpace(rootDeptID)
	if rootDeptID == "" {
		return nil, nil
	}
	all, err := s.depts.ListAll(ctx)
	if err != nil {
		return nil, WrapBizError("查询部门层级失败", err)
	}
	return collectSubtreeIDsFromList(all, rootDeptID), nil
}

// collectSubtreeIDsFromList 从全量未软删部门列表中计算指定节点及其全部子孙 ID 集合。
func collectSubtreeIDsFromList(all []model.Dept, rootDeptID string) []string {
	childrenMap := make(map[string][]string, len(all))
	exists := false
	for _, d := range all {
		if d.DeptID == rootDeptID {
			exists = true
		}
		if d.ParentID != "" {
			childrenMap[d.ParentID] = append(childrenMap[d.ParentID], d.DeptID)
		}
	}
	if !exists {
		return []string{rootDeptID}
	}
	result := make([]string, 0, 8)
	queue := []string{rootDeptID}
	visited := map[string]struct{}{rootDeptID: {}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		result = append(result, cur)
		for _, childID := range childrenMap[cur] {
			if _, seen := visited[childID]; !seen {
				visited[childID] = struct{}{}
				queue = append(queue, childID)
			}
		}
	}
	return result
}

// Create 新增部门节点。
func (s *DeptService) Create(ctx context.Context, input CreateDeptInput) (*DeptDTO, error) {
	parentID := strings.TrimSpace(input.ParentID)
	deptName := strings.TrimSpace(input.DeptName)
	if deptName == "" {
		return nil, NewBizError("部门名称不能为空")
	}
	if utf8.RuneCountInString(deptName) > 100 {
		return nil, NewBizError("部门名称不能超过 100 个字符")
	}

	dept := &model.Dept{
		DeptID:   uuid.NewString(),
		ParentID: parentID,
		DeptName: deptName,
		DeptSort: input.DeptSort,
	}

	err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		if parentID != "" {
			if _, err := s.depts.GetByIDForUpdate(txCtx, parentID); err != nil {
				if repo.IsNotFound(err) {
					return NewBizError("所选上级部门不存在")
				}
				return WrapBizError("查询上级部门失败", err)
			}
		}
		exists, err := s.depts.ExistsByName(txCtx, parentID, deptName, "")
		if err != nil {
			return WrapBizError("校验部门名称唯一性失败", err)
		}
		if exists {
			return NewBizError("同级部门下已存在相同名称")
		}
		if err := s.depts.Create(txCtx, dept); err != nil {
			return WrapBizError("保存部门失败", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	dto := ToDeptDTO(*dept)
	return &dto, nil
}

// Update 编辑部门信息；防止将自身或子孙部门设为上级成环，改名时同步刷新关联人员的冗余 dept_name。
func (s *DeptService) Update(ctx context.Context, input UpdateDeptInput) (*DeptDTO, error) {
	deptID := strings.TrimSpace(input.DeptID)
	parentID := strings.TrimSpace(input.ParentID)
	deptName := strings.TrimSpace(input.DeptName)

	if deptID == "" {
		return nil, NewBizError("部门 ID 不能为空")
	}
	if deptName == "" {
		return nil, NewBizError("部门名称不能为空")
	}
	if utf8.RuneCountInString(deptName) > 100 {
		return nil, NewBizError("部门名称不能超过 100 个字符")
	}
	if parentID == deptID {
		return nil, NewBizError("不能将自己设为上级部门")
	}

	var updated *model.Dept
	err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		all, err := s.depts.ListAllForUpdate(txCtx)
		if err != nil {
			return WrapBizError("锁定部门树失败", err)
		}
		byID := make(map[string]model.Dept, len(all))
		for _, d := range all {
			byID[d.DeptID] = d
		}
		existingVal, ok := byID[deptID]
		if !ok {
			return NewBizError("部门不存在")
		}
		existing := &existingVal

		if parentID != "" {
			if _, ok := byID[parentID]; !ok {
				return NewBizError("所选上级部门不存在")
			}
			if hasDeptCycle(byID, deptID, parentID) {
				return NewBizError("不能将当前部门的下级部门设为上级部门")
			}
		}

		exists, err := s.depts.ExistsByName(txCtx, parentID, deptName, deptID)
		if err != nil {
			return WrapBizError("校验部门名称唯一性失败", err)
		}
		if exists {
			return NewBizError("同级部门下已存在相同名称")
		}

		nameChanged := existing.DeptName != deptName
		existing.ParentID = parentID
		existing.DeptName = deptName
		existing.DeptSort = input.DeptSort
		if err := s.depts.Update(txCtx, existing); err != nil {
			return WrapBizError("更新部门失败", err)
		}
		if nameChanged && s.users != nil {
			if err := s.users.UpdateDeptNameByDeptID(txCtx, deptID, deptName); err != nil {
				return WrapBizError("同步更新部门人员名称失败", err)
			}
		}
		updated = existing
		return nil
	})
	if err != nil {
		return nil, err
	}
	dto := ToDeptDTO(*updated)
	return &dto, nil
}

// Delete 软删除指定部门；若存在未删子部门或归属人员则拒绝删除。
func (s *DeptService) Delete(ctx context.Context, deptID string) error {
	deptID = strings.TrimSpace(deptID)
	if deptID == "" {
		return NewBizError("部门 ID 不能为空")
	}

	return s.tx.InTx(ctx, func(txCtx context.Context) error {
		if _, err := s.depts.GetByIDForUpdate(txCtx, deptID); err != nil {
			if repo.IsNotFound(err) {
				return NewBizError("部门不存在")
			}
			return WrapBizError("查询部门失败", err)
		}
		childCount, err := s.depts.CountChildren(txCtx, deptID)
		if err != nil {
			return WrapBizError("校验子部门失败", err)
		}
		if childCount > 0 {
			return NewBizError("该部门下存在子部门，请先删除或移走子部门")
		}
		if s.users != nil {
			userCount, err := s.users.CountByDeptID(txCtx, deptID)
			if err != nil {
				return WrapBizError("校验部门关联人员失败", err)
			}
			if userCount > 0 {
				return NewBizError("该部门下仍有人员，无法删除")
			}
		}
		if err := s.depts.SoftDelete(txCtx, deptID); err != nil {
			return WrapBizError("删除部门失败", err)
		}
		return nil
	})
}

// hasDeptCycle 检测将 deptID 挂载到 parentID 下是否会形成环（含对历史脏环的防死循环保护）。
func hasDeptCycle(byID map[string]model.Dept, deptID, parentID string) bool {
	visited := make(map[string]struct{}, len(byID))
	cur := parentID
	for cur != "" {
		if cur == deptID {
			return true
		}
		if _, seen := visited[cur]; seen {
			return true
		}
		visited[cur] = struct{}{}
		node, ok := byID[cur]
		if !ok {
			break
		}
		cur = node.ParentID
	}
	return false
}

// buildDeptTree 将扁平部门列表组装为多级树并生成全路径名 DeptNameAll。
func buildDeptTree(all []model.Dept) []*DeptTreeNode {
	nodeMap := make(map[string]*DeptTreeNode, len(all))
	for _, d := range all {
		nodeMap[d.DeptID] = &DeptTreeNode{
			DeptID:   d.DeptID,
			ParentID: d.ParentID,
			DeptName: d.DeptName,
			DeptSort: d.DeptSort,
			Children: make([]*DeptTreeNode, 0),
		}
	}

	roots := make([]*DeptTreeNode, 0)
	for _, d := range all {
		node := nodeMap[d.DeptID]
		if d.ParentID != "" {
			if parent, ok := nodeMap[d.ParentID]; ok {
				parent.Children = append(parent.Children, node)
				continue
			}
		}
		roots = append(roots, node)
	}

	var fillFullName func(nodes []*DeptTreeNode, prefix string)
	fillFullName = func(nodes []*DeptTreeNode, prefix string) {
		for _, n := range nodes {
			if prefix == "" {
				n.DeptNameAll = n.DeptName
			} else {
				n.DeptNameAll = prefix + "/" + n.DeptName
			}
			fillFullName(n.Children, n.DeptNameAll)
		}
	}
	fillFullName(roots, "")
	return roots
}
