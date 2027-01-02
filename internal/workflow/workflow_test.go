package workflow

import "testing"

func TestConditionNesting(t *testing.T) {
	c := &Condition{All: []Condition{
		{Type: "permission", Permission: "transition"},
		{Any: []Condition{{Type: "assignee"}, {Type: "role", RoleID: 1}}},
	}}
	base := Facts{Permissions: []string{"transition"}}
	if c.Met(base) {
		t.Fatal("非指派人也非管理者不應通過")
	}
	base.IsAssignee = true
	if !c.Met(base) {
		t.Fatal("指派人應通過")
	}
	if (&Condition{Type: "script"}).Met(base) {
		t.Fatal("未知條件應不成立")
	}
}

func TestDefinition(t *testing.T) {
	d := Definition{Statuses: []int64{1, 2}, Initial: 1, Transitions: []Transition{
		{ID: "a", Name: "走", From: []int64{1}, To: 2},
		{ID: "g", Name: "全域退回", To: 1, Unverified: true},
	}}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := d.From(1); len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("單向且全域轉換不指回自己：%+v", got)
	}
	if got := d.From(2); len(got) != 1 || got[0].ID != "g" {
		t.Fatalf("%+v", got)
	}
	if u := d.Unresolved(); len(u) != 1 || u[0] != "transition:g" {
		t.Fatal(u)
	}
	for name, bad := range map[string]Definition{
		"起始不在流程": {Statuses: []int64{1}, Initial: 2},
		"轉換到外部":  {Statuses: []int64{1}, Initial: 1, Transitions: []Transition{{ID: "x", Name: "x", To: 9}}},
		"重複 ID":  {Statuses: []int64{1}, Initial: 1, Transitions: []Transition{{ID: "x", Name: "x", To: 1}, {ID: "x", Name: "y", To: 1}}},
		"空條件":    {Statuses: []int64{1}, Initial: 1, Transitions: []Transition{{ID: "x", Name: "x", To: 1, Condition: &Condition{}}}},
		"缺參數":    {Statuses: []int64{1}, Initial: 1, Transitions: []Transition{{ID: "x", Name: "x", To: 1, PostFunctions: []PostFunction{{Type: "set_resolution"}}}}},
	} {
		if bad.Validate() == nil {
			t.Error(name, "應被拒絕")
		}
	}
}
