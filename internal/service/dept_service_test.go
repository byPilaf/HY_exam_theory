package service

import (
	"testing"

	"exam-theory/internal/model"
)

func TestBuildDeptTreeAndSubtreeIDs(t *testing.T) {
	all := []model.Dept{
		{DeptID: "d1", ParentID: "", DeptName: "总队", DeptSort: 1},
		{DeptID: "d2", ParentID: "d1", DeptName: "一大队", DeptSort: 1},
		{DeptID: "d3", ParentID: "d2", DeptName: "一中队", DeptSort: 1},
		{DeptID: "d4", ParentID: "d1", DeptName: "二大队", DeptSort: 2},
	}

	tree := buildDeptTree(all)
	if len(tree) != 1 || tree[0].DeptID != "d1" || tree[0].DeptNameAll != "总队" {
		t.Fatalf("根节点构建异常: %+v", tree)
	}
	if len(tree[0].Children) != 2 {
		t.Fatalf("预期 2 个子节点，实际 %d", len(tree[0].Children))
	}
	child1 := tree[0].Children[0]
	if child1.DeptNameAll != "总队/一大队" || len(child1.Children) != 1 || child1.Children[0].DeptNameAll != "总队/一大队/一中队" {
		t.Fatalf("多层全路径名构建异常: %+v", child1)
	}

	subIDs := collectSubtreeIDsFromList(all, "d2")
	if len(subIDs) != 2 || subIDs[0] != "d2" || subIDs[1] != "d3" {
		t.Errorf("子树 ID 集合异常: %+v", subIDs)
	}
	allIDs := collectSubtreeIDsFromList(all, "d1")
	if len(allIDs) != 4 {
		t.Errorf("根节点子树应包含 4 个部门，实际 %d", len(allIDs))
	}
}

func TestHasDeptCycle_NormalAndDirtyCycleSafe(t *testing.T) {
	byID := map[string]model.Dept{
		"d1": {DeptID: "d1", ParentID: ""},
		"d2": {DeptID: "d2", ParentID: "d1"},
		"d3": {DeptID: "d3", ParentID: "d2"},
	}
	if !hasDeptCycle(byID, "d1", "d3") {
		t.Fatalf("将 d1 挂到子孙 d3 下必须检测出成环")
	}
	if hasDeptCycle(byID, "d3", "d1") {
		t.Fatalf("将 d3 挂到祖先 d1 下不应判为成环")
	}

	// 即使历史数据存在脏环 a <-> b，溯源函数必须快速终止并返 true，不可死循环。
	dirty := map[string]model.Dept{
		"a": {DeptID: "a", ParentID: "b"},
		"b": {DeptID: "b", ParentID: "a"},
		"c": {DeptID: "c", ParentID: ""},
	}
	if !hasDeptCycle(dirty, "c", "a") {
		t.Fatalf("遇到历史脏环必须安全终止并返回 true")
	}
}
