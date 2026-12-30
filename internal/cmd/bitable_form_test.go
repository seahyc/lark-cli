package cmd

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/yjwong/lark-cli/internal/api"
)

type fakeFormReader struct {
	tables     []api.BitableTable
	views      map[string][]api.BitableView
	fields     []api.BitableField
	formFields []api.BitableFormField
}

func (f fakeFormReader) ListBitableTables(string) ([]api.BitableTable, error) { return f.tables, nil }
func (f fakeFormReader) ListBitableViews(_, tbl string) ([]api.BitableView, error) {
	return f.views[tbl], nil
}
func (f fakeFormReader) ListBitableFields(string, string) ([]api.BitableField, error) {
	return f.fields, nil
}
func (f fakeFormReader) ListBitableFormFields(string, string, string) ([]api.BitableFormField, error) {
	return f.formFields, nil
}

type fakePeople map[string]string // input -> open_id

func (p fakePeople) ResolvePerson(v string) (string, string, error) {
	if id, ok := p[v]; ok {
		return id, "Name of " + v, nil
	}
	return "", "", fmt.Errorf("no Lark user matches %q", v)
}

func boolPtr(b bool) *bool { return &b }

// releaseForm mirrors the shape of the Platform-Engineering release form.
func releaseForm() fakeFormReader {
	desc := "Person who can help release"
	return fakeFormReader{
		tables: []api.BitableTable{{TableID: "tbl1", Name: "Form"}},
		views: map[string][]api.BitableView{"tbl1": {
			{ViewID: "vewForm", ViewName: "Release Request Form", ViewType: "form"},
			{ViewID: "vewGrid", ViewName: "Results", ViewType: "grid"},
		}},
		fields: []api.BitableField{
			{FieldID: "fP", FieldName: "Project", Type: 3, Property: &api.BitableFieldProperty{Options: []api.BitableFieldOption{{Name: "API"}, {Name: "DST"}, {Name: "API V2"}}}},
			{FieldID: "fSN", FieldName: "SN", Type: 1005},
			{FieldID: "fFrom", FieldName: "Release Request From", Type: 11, Property: &api.BitableFieldProperty{Multiple: boolPtr(true)}},
			{FieldID: "fTo", FieldName: "Assigned To:", Type: 11, Property: &api.BitableFieldProperty{Multiple: boolPtr(false)}},
			{FieldID: "fLink", FieldName: "Gitlab Diff Link", Type: 1},
			{FieldID: "fMig", FieldName: "Migration Type", Type: 3, Property: &api.BitableFieldProperty{Options: []api.BitableFieldOption{{Name: "No Migration Required"}, {Name: "Minor Migration (business hour)"}}}},
			{FieldID: "fHidden", FieldName: "Internal", Type: 1},
			{FieldID: "fWhen", FieldName: "When", Type: 5},
		},
		formFields: []api.BitableFormField{
			{FieldID: "fP", Title: "Project", Required: true, Visible: true},
			{FieldID: "fFrom", Title: "Release Request From", Required: true, Visible: true},
			{FieldID: "fTo", Title: "Assigned To:", Required: true, Visible: true, Description: &desc},
			{FieldID: "fLink", Title: "Gitlab Diff Link", Required: true, Visible: true},
			{FieldID: "fMig", Title: "Migration Type", Required: true, Visible: true},
			{FieldID: "fHidden", Title: "Internal", Visible: false},
			{FieldID: "fWhen", Title: "When", Visible: true},
		},
	}
}

func mustQuestions(t *testing.T) []formQuestion {
	t.Helper()
	r := releaseForm()
	target, err := resolveFormTarget(r, formTarget{AppToken: "app"})
	if err != nil {
		t.Fatal(err)
	}
	if target.TableID != "tbl1" || target.FormID != "vewForm" {
		t.Fatalf("resolved %+v", target)
	}
	qs, err := loadFormQuestions(r, target)
	if err != nil {
		t.Fatal(err)
	}
	return qs
}

func TestParseFormRef(t *testing.T) {
	got, err := parseFormRef("https://x.sg.larksuite.com/base/APPtok?table=tblA&view=vewB")
	if err != nil || got.AppToken != "APPtok" || got.TableID != "tblA" || got.FormID != "vewB" {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err = parseFormRef("APPtok"); err != nil || got.AppToken != "APPtok" || got.TableID != "" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err = parseFormRef("https://x.sg.larksuite.com/share/base/shrlABC"); err == nil {
		t.Fatal("accepted a share link that does not name the Base")
	}
}

func TestResolveFormTargetChoices(t *testing.T) {
	r := releaseForm()
	if _, err := resolveFormTarget(r, formTarget{AppToken: "app", FormID: "vewGrid"}); err == nil {
		t.Fatal("accepted a grid view as a form")
	}
	r.views["tbl1"] = append(r.views["tbl1"], api.BitableView{ViewID: "vewForm2", ViewName: "Other", ViewType: "form"})
	if _, err := resolveFormTarget(r, formTarget{AppToken: "app"}); err == nil || !strings.Contains(err.Error(), "vewForm2") {
		t.Fatalf("want an ambiguity error listing forms, got %v", err)
	}
	got, err := resolveFormTarget(r, formTarget{AppToken: "app", FormID: "vewForm2"})
	if err != nil || got.FormName != "Other" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestLoadFormQuestions(t *testing.T) {
	qs := mustQuestions(t)
	if len(qs) != 7 {
		t.Fatalf("got %d questions", len(qs))
	}
	if qs[0].Type != "select" || len(qs[0].Options) != 3 || !qs[0].Required {
		t.Fatalf("project question: %+v", qs[0])
	}
	if !qs[1].Multiple || qs[2].Multiple || qs[2].Description != "Person who can help release" {
		t.Fatalf("person questions: %+v / %+v", qs[1], qs[2])
	}
}

func TestBuildFormSubmissionValid(t *testing.T) {
	qs := mustQuestions(t)
	in, err := parseFormInputs([]string{
		"project=dst",
		"Release Request From=me",
		"Release Request From=lee@example.com",
		"Assigned To=luis@example.com", // trailing colon and case ignored
		"fLink=https://gitlab.example.com/a/-/compare/x...y",
		"Migration Type=No Migration Required",
		"When=2026-12-21T10:00",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	people := fakePeople{"me": "ou_me", "lee@example.com": "ou_yj", "luis@example.com": "ou_luis"}
	fields, answers, err := buildFormSubmission(qs, in, people)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(fields)
	want := `{"Assigned To:":[{"id":"ou_luis"}],"Gitlab Diff Link":"https://gitlab.example.com/a/-/compare/x...y","Migration Type":"No Migration Required","Project":"DST","Release Request From":[{"id":"ou_me"},{"id":"ou_yj"}],"When":`
	if !strings.HasPrefix(string(got), want) {
		t.Fatalf("fields:\n got %s\nwant %s...", got, want)
	}
	if len(answers) != 6 || answers[1].Display != "Name of me, Name of lee@example.com" {
		t.Fatalf("answers: %+v", answers)
	}
}

func TestBuildFormSubmissionRejects(t *testing.T) {
	qs := mustQuestions(t)
	people := fakePeople{"me": "ou_me", "a@x": "ou_a", "b@x": "ou_b"}
	cases := map[string][]string{
		"not an option":                 {"Project=Web"},
		"is hidden":                     {"Internal=x"},
		"no form question matches":      {"Nope=x"},
		"takes one person":              {"Assigned To=a@x", "Assigned To=b@x"},
		"required question \"Project\"": {"Migration Type=No Migration Required"},
		"no Lark user matches":          {"Assigned To=stranger"},
		"unable to parse time":          {"When=next tuesday"},
		"answered twice":                {"Project=DST", "fP=API"},
	}
	for want, pairs := range cases {
		in, err := parseFormInputs(pairs, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := buildFormSubmission(qs, in, people); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: want error containing %q, got %v", pairs, want, err)
		}
	}
	// An invalid answer is reported once, not also as unanswered.
	in, _ := parseFormInputs([]string{"Project=Web"}, "")
	_, _, err := buildFormSubmission(qs, in, people)
	if err == nil || strings.Contains(err.Error(), `required question "Project"`) {
		t.Fatalf("invalid answer also reported as unanswered: %v", err)
	}
}

func TestParseFormInputsJSON(t *testing.T) {
	in, err := parseFormInputs([]string{"Project=DST"}, `{"Release Request From":["me","a@x"],"Gitlab Diff Link":"u"}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.values["Release Request From"]) != 2 || in.values["Project"][0] != "DST" {
		t.Fatalf("%+v", in.values)
	}
	if _, err := parseFormInputs([]string{"novalue"}, ""); err == nil {
		t.Fatal("accepted --field without =")
	}
	if _, err := parseFormInputs(nil, `[1]`); err == nil {
		t.Fatal("accepted a JSON array")
	}
}

func TestConvertFormValueTypes(t *testing.T) {
	cases := []struct {
		q    formQuestion
		in   []any
		want string
	}{
		{formQuestion{TypeCode: 2, Type: "number"}, []any{"3.5"}, `3.5`},
		{formQuestion{TypeCode: 7, Type: "checkbox"}, []any{"true"}, `true`},
		{formQuestion{TypeCode: 15, Type: "url"}, []any{"https://e.com/x"}, `{"link":"https://e.com/x","text":"https://e.com/x"}`},
		{formQuestion{TypeCode: 4, Type: "multi_select", Options: []string{"A", "B"}}, []any{"a", "B"}, `["A","B"]`},
		{formQuestion{TypeCode: 5, Type: "date"}, []any{"1797780262408"}, `1797780262408`},
		{formQuestion{TypeCode: 17, Type: "attachment"}, []any{map[string]any{"file_token": "x"}}, `{"file_token":"x"}`},
	}
	for _, c := range cases {
		v, _, err := convertFormValue(c.q, c.in, fakePeople{})
		got, _ := json.Marshal(v)
		if err != nil || string(got) != c.want {
			t.Errorf("%s %v: got %s %v, want %s", c.q.Type, c.in, got, err, c.want)
		}
	}
	if _, _, err := convertFormValue(formQuestion{TypeCode: 1005, Type: "auto_number"}, []any{"1"}, fakePeople{}); err == nil {
		t.Error("accepted an answer for a read-only field")
	}
	if v, _, err := convertFormValue(formQuestion{TypeCode: 1, Type: "text"}, []any{"  "}, fakePeople{}); v != nil || err != nil {
		t.Errorf("blank answer: %v %v", v, err)
	}
}

func TestBitableFieldTypeNames(t *testing.T) {
	for code, want := range map[int]string{1001: "created_time", 1003: "created_user", 1005: "auto_number", 19: "lookup", 20: "formula", 21: "duplex_link", 3001: "button"} {
		if got := bitableFieldTypeToString(code); got != want {
			t.Errorf("type %d: got %s want %s", code, got, want)
		}
	}
}
