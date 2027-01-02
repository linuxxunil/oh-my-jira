package jql

import (
	"errors"
	"reflect"
	"testing"
)

func TestParse(t *testing.T) {
	q, err := Parse(`project = ABC AND (status in (Open, "In Progress") OR NOT assignee is EMPTY) and updated >= -1w ORDER BY priority DESC, key`)
	if err != nil {
		t.Fatal(err)
	}
	want := And{
		Clause{"project", Eq, []Value{{Text: "ABC"}}},
		Or{
			Clause{"status", In, []Value{{Text: "Open"}, {Text: "In Progress", Quoted: true}}},
			Not{Clause{Field: "assignee", Op: IsEmpty}},
		},
		Clause{"updated", Ge, []Value{{Text: "-1w"}}},
	}
	if !reflect.DeepEqual(q.Where, Expr(want)) {
		t.Fatalf("%#v", q.Where)
	}
	if !reflect.DeepEqual(q.Order, []Order{{"priority", true}, {"key", false}}) {
		t.Fatalf("%#v", q.Order)
	}
	for _, ok := range []string{"", "order by created", `assignee = currentUser()`, `assignee in membersOf("研發 部")`, `text ~ "中文"`, `"Epic Link" = ABC-1`, `due = empty`, `created > startOfDay(-1)`} {
		if _, err := Parse(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
}

func TestErrors(t *testing.T) {
	for in, code := range map[string]string{
		`status was Open`:        "jql_unsupported",
		`status changed`:         "jql_unsupported",
		`assignee is bob`:        "jql_unsupported",
		`project = `:             "jql_syntax",
		`project = A B`:          "jql_syntax",
		`(project = A`:           "jql_syntax",
		`summary ~ "x`:           "jql_syntax",
		`project in A`:           "jql_syntax",
		`project = A order up`:   "jql_syntax",
		`project = A ) or x = 1`: "jql_syntax",
	} {
		_, err := Parse(in)
		var e *Error
		if !errors.As(err, &e) || e.Code != code {
			t.Errorf("%q: %v，期望 %s", in, err, code)
		}
	}
}
