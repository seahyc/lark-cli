package cmd

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/yjwong/lark-cli/internal/api"
	"github.com/yjwong/lark-cli/internal/config"
	"github.com/yjwong/lark-cli/internal/output"
	timex "github.com/yjwong/lark-cli/internal/time"
)

// Lark Base (Bitable) forms.
//
// A Base form is a form view of a table: every submission becomes a record in
// that table, and Base automations ("when a record is added") act on it, such
// as posting a card to a chat. Lark has no "submit form" Open API, so a submit
// creates the record through the records API as the signed-in user, after
// checking the answers against the form's questions the way the form would:
// required questions answered, select answers among the options, people
// resolved to open_ids, and nothing written to fields the form does not show.

// formQuestion is one question of a form joined with its table field.
type formQuestion struct {
	FieldID     string   `json:"field_id"`
	Title       string   `json:"title"`
	FieldName   string   `json:"field_name"`
	Type        string   `json:"type"`
	TypeCode    int      `json:"type_code"`
	Required    bool     `json:"required"`
	Visible     bool     `json:"visible"`
	Multiple    bool     `json:"multiple,omitempty"`
	Description string   `json:"description,omitempty"`
	Options     []string `json:"options,omitempty"`
	Accepts     string   `json:"accepts"`
}

// formTarget identifies a form view.
type formTarget struct {
	AppToken string `json:"app_token"`
	TableID  string `json:"table_id"`
	FormID   string `json:"form_id"`
	FormName string `json:"form_name,omitempty"`
}

// formReader is the read-only Lark surface the form commands need.
type formReader interface {
	ListBitableTables(appToken string) ([]api.BitableTable, error)
	ListBitableViews(appToken, tableID string) ([]api.BitableView, error)
	ListBitableFields(appToken, tableID string) ([]api.BitableField, error)
	ListBitableFormFields(appToken, tableID, formID string) ([]api.BitableFormField, error)
}

// parseFormRef reads an app token, or a Base URL with optional table= and
// view= parameters, into a partial target.
func parseFormRef(ref string) (formTarget, error) {
	ref = strings.TrimSpace(ref)
	if strings.Contains(ref, "/share/base/") {
		return formTarget{}, fmt.Errorf("shared form links (/share/base/shrl...) do not name the Base; pass the Base URL or app token (the form view's own URL in the Base, or `lark bitable form list <app_token>`)")
	}
	t := formTarget{AppToken: extractBitableToken(ref)}
	if strings.HasPrefix(ref, "https://") || strings.HasPrefix(ref, "http://") {
		if u, err := url.Parse(ref); err == nil {
			t.TableID = u.Query().Get("table")
			t.FormID = u.Query().Get("view")
		}
	}
	if t.AppToken == "" || strings.Contains(t.AppToken, "/") {
		return formTarget{}, fmt.Errorf("cannot read a Base app token from %q", ref)
	}
	return t, nil
}

// findForms lists the form views of the Base (or of one table).
func findForms(r formReader, appToken, tableID string) ([]formTarget, error) {
	tables := []string{tableID}
	if tableID == "" {
		ts, err := r.ListBitableTables(appToken)
		if err != nil {
			return nil, err
		}
		tables = tables[:0]
		for _, t := range ts {
			tables = append(tables, t.TableID)
		}
	}
	var forms []formTarget
	for _, tbl := range tables {
		views, err := r.ListBitableViews(appToken, tbl)
		if err != nil {
			return nil, err
		}
		for _, v := range views {
			if v.ViewType == "form" {
				forms = append(forms, formTarget{AppToken: appToken, TableID: tbl, FormID: v.ViewID, FormName: v.ViewName})
			}
		}
	}
	return forms, nil
}

// resolveFormTarget fills in the table and form when the Base has exactly one
// candidate; otherwise it fails and lists the forms to choose from.
func resolveFormTarget(r formReader, t formTarget) (formTarget, error) {
	forms, err := findForms(r, t.AppToken, t.TableID)
	if err != nil {
		return t, err
	}
	var match []formTarget
	for _, f := range forms {
		if t.FormID == "" || f.FormID == t.FormID {
			match = append(match, f)
		}
	}
	switch {
	case len(match) == 1:
		return match[0], nil
	case t.FormID != "":
		return t, fmt.Errorf("view %s is not a form view of this Base", t.FormID)
	case len(match) == 0:
		return t, fmt.Errorf("this Base has no form views")
	}
	names := make([]string, 0, len(match))
	for _, f := range match {
		names = append(names, fmt.Sprintf("%s/%s (%s)", f.TableID, f.FormID, f.FormName))
	}
	return t, fmt.Errorf("several form views; pass --table and --form: %s", strings.Join(names, ", "))
}

// loadFormQuestions joins the form's questions with the table's fields.
func loadFormQuestions(r formReader, t formTarget) ([]formQuestion, error) {
	formFields, err := r.ListBitableFormFields(t.AppToken, t.TableID, t.FormID)
	if err != nil {
		return nil, err
	}
	fields, err := r.ListBitableFields(t.AppToken, t.TableID)
	if err != nil {
		return nil, err
	}
	byID := map[string]api.BitableField{}
	for _, f := range fields {
		byID[f.FieldID] = f
	}
	out := make([]formQuestion, 0, len(formFields))
	for _, ff := range formFields {
		f, ok := byID[ff.FieldID]
		if !ok {
			return nil, fmt.Errorf("form question %q points at field %s, which the table does not have", ff.Title, ff.FieldID)
		}
		q := formQuestion{
			FieldID: ff.FieldID, Title: ff.Title, FieldName: f.FieldName,
			Type: bitableFieldTypeToString(f.Type), TypeCode: f.Type,
			Required: ff.Required, Visible: ff.Visible,
		}
		if q.Title == "" {
			q.Title = f.FieldName
		}
		if ff.Description != nil {
			q.Description = *ff.Description
		}
		if f.Property != nil {
			for _, o := range f.Property.Options {
				q.Options = append(q.Options, o.Name)
			}
			q.Multiple = f.Property.Multiple != nil && *f.Property.Multiple
		}
		if f.Type == 4 {
			q.Multiple = true
		}
		q.Accepts = formAccepts(q)
		out = append(out, q)
	}
	return out, nil
}

// formAccepts describes, for an agent, what a --field value may be.
func formAccepts(q formQuestion) string {
	switch q.TypeCode {
	case 1, 13:
		return "text"
	case 2:
		return "number"
	case 3:
		return "one of the options"
	case 4:
		return "options (repeat --field for each)"
	case 5:
		return "date/time: ISO 8601 (2026-12-21, 2026-12-21T15:04) or Unix ms"
	case 7:
		return "true or false"
	case 11:
		if q.Multiple {
			return "people: me, email, ou_ open_id or exact name (repeat --field for each)"
		}
		return "one person: me, email, ou_ open_id or exact name"
	case 15:
		return "URL"
	}
	if formReadOnlyType(q.TypeCode) {
		return "read-only (filled by Lark)"
	}
	return "raw JSON value via --values-json"
}

func formReadOnlyType(code int) bool {
	switch code {
	case 19, 20, 1001, 1002, 1003, 1004, 1005, 3001:
		return true
	}
	return false
}

// findFormQuestion matches a key against question titles, field names and
// field ids: exact first, then ignoring case, spaces and a trailing colon.
func findFormQuestion(questions []formQuestion, key string) (*formQuestion, error) {
	for i, q := range questions {
		if key == q.FieldID || key == q.Title || key == q.FieldName {
			return &questions[i], nil
		}
	}
	norm := func(s string) string {
		return strings.TrimSuffix(strings.ToLower(strings.Join(strings.Fields(s), " ")), ":")
	}
	var hits []int
	for i, q := range questions {
		if norm(key) == norm(q.Title) || norm(key) == norm(q.FieldName) {
			hits = append(hits, i)
		}
	}
	if len(hits) == 1 {
		return &questions[hits[0]], nil
	}
	titles := make([]string, 0, len(questions))
	for _, q := range questions {
		if q.Visible {
			titles = append(titles, strconv.Quote(q.Title))
		}
	}
	return nil, fmt.Errorf("no form question matches %q; questions: %s", key, strings.Join(titles, ", "))
}

// personResolver turns a person answer into an open_id plus a display label.
type personResolver interface {
	ResolvePerson(value string) (openID, label string, err error)
}

type directoryPersonResolver struct{ dir recipientDirectory }

func (r directoryPersonResolver) ResolvePerson(value string) (string, string, error) {
	v := strings.TrimSpace(value)
	switch {
	case strings.EqualFold(v, "me"):
		u, err := r.dir.CurrentUser()
		if err != nil || u == nil || u.OpenID == "" {
			return "", "", fmt.Errorf("cannot resolve \"me\" (is `lark auth login` done?): %v", err)
		}
		return u.OpenID, u.Name, nil
	case strings.HasPrefix(v, "ou_"):
		p := describePerson(r.dir, v, "", nil)
		return v, p.Name, nil
	case strings.Contains(v, "@"):
		id, err := r.dir.OpenIDByEmail(v)
		if err != nil {
			return "", "", fmt.Errorf("email lookup for %s failed: %v", v, err)
		}
		if id == "" {
			return "", "", fmt.Errorf("no Lark user has email %s", v)
		}
		p := describePerson(r.dir, id, "", nil)
		return id, p.Name, nil
	}
	p, err := resolvePersonByName(r.dir, v)
	if err != nil {
		return "", "", err
	}
	return p.OpenID, p.Name, nil
}

// formAnswer is one validated answer, for the dry run.
type formAnswer struct {
	Question string `json:"question"`
	Field    string `json:"field"`
	Type     string `json:"type"`
	Input    any    `json:"input"`
	Value    any    `json:"value"`
	Display  string `json:"display,omitempty"`
}

// formInputs collects answers in the order given: key -> values. A repeated
// key adds values (for multi-select and people).
type formInputs struct {
	keys   []string
	values map[string][]any
}

func (in *formInputs) add(key string, value any) {
	if in.values == nil {
		in.values = map[string][]any{}
	}
	if _, ok := in.values[key]; !ok {
		in.keys = append(in.keys, key)
	}
	if list, ok := value.([]any); ok {
		in.values[key] = append(in.values[key], list...)
		return
	}
	in.values[key] = append(in.values[key], value)
}

// parseFormInputs reads --field Key=Value pairs and a --values-json object.
func parseFormInputs(pairs []string, valuesJSON string) (*formInputs, error) {
	in := &formInputs{}
	if strings.TrimSpace(valuesJSON) != "" {
		var obj map[string]any
		dec := json.NewDecoder(strings.NewReader(valuesJSON))
		dec.UseNumber()
		if err := dec.Decode(&obj); err != nil {
			return nil, fmt.Errorf("--values-json must be a JSON object: %v", err)
		}
		keys := make([]string, 0, len(obj))
		for k := range obj {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			in.add(k, obj[k])
		}
	}
	for _, p := range pairs {
		k, v, ok := strings.Cut(p, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("--field must be Question=Value, got %q", p)
		}
		in.add(strings.TrimSpace(k), v)
	}
	return in, nil
}

// buildFormSubmission validates the answers and returns the record fields
// (keyed by table field name) plus a per-question summary.
func buildFormSubmission(questions []formQuestion, in *formInputs, people personResolver) (map[string]any, []formAnswer, error) {
	fields := map[string]any{}
	var answers []formAnswer
	answered := map[string]bool{}
	attempted := map[string]bool{} // answered, validly or not
	var problems []string
	for _, key := range in.keys {
		q, err := findFormQuestion(questions, key)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		if attempted[q.FieldID] {
			problems = append(problems, fmt.Sprintf("question %q is answered twice (as %q and another key)", q.Title, key))
			continue
		}
		if !q.Visible {
			problems = append(problems, fmt.Sprintf("question %q is hidden in this form and cannot be answered", q.Title))
			continue
		}
		attempted[q.FieldID] = true
		raw := in.values[key]
		value, display, err := convertFormValue(*q, raw, people)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", q.Title, err))
			continue
		}
		if value == nil {
			attempted[q.FieldID] = false // blank answer: leave unanswered
			continue
		}
		answered[q.FieldID] = true
		fields[q.FieldName] = value
		var input any = raw
		if len(raw) == 1 {
			input = raw[0]
		}
		answers = append(answers, formAnswer{Question: q.Title, Field: q.FieldName, Type: q.Type, Input: input, Value: value, Display: display})
	}
	for _, q := range questions {
		if q.Visible && q.Required && !answered[q.FieldID] && !attempted[q.FieldID] {
			problems = append(problems, fmt.Sprintf("required question %q is not answered (%s)", q.Title, q.Accepts))
		}
	}
	if len(problems) > 0 {
		return nil, nil, fmt.Errorf("%s", strings.Join(problems, "; "))
	}
	return fields, answers, nil
}

// convertFormValue turns one question's raw answers into the records API
// value. A nil value with no error means the answer was blank.
func convertFormValue(q formQuestion, raw []any, people personResolver) (any, string, error) {
	if formReadOnlyType(q.TypeCode) {
		return nil, "", fmt.Errorf("%s fields are filled by Lark and cannot be answered", q.Type)
	}
	var strs []string
	allStrings := true
	for _, r := range raw {
		switch v := r.(type) {
		case string:
			if s := strings.TrimSpace(v); s != "" {
				strs = append(strs, s)
			}
		case json.Number:
			strs = append(strs, v.String())
		case bool:
			strs = append(strs, strconv.FormatBool(v))
		case nil:
		default:
			allStrings = false
		}
	}
	if !allStrings {
		// Structured JSON (attachments, links, locations...) passes through as given.
		if len(raw) != 1 {
			return nil, "", fmt.Errorf("give one JSON value")
		}
		return raw[0], "", nil
	}
	if len(strs) == 0 {
		return nil, "", nil
	}
	single := func() (string, error) {
		if len(strs) > 1 {
			return "", fmt.Errorf("takes one value, got %d", len(strs))
		}
		return strs[0], nil
	}
	switch q.TypeCode {
	case 1, 13: // text, phone
		s, err := single()
		return s, "", err
	case 2:
		s, err := single()
		if err != nil {
			return nil, "", err
		}
		n, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil, "", fmt.Errorf("%q is not a number", s)
		}
		return n, "", nil
	case 3, 4:
		var picked []string
		for _, s := range strs {
			opt, err := matchFormOption(q.Options, s)
			if err != nil {
				return nil, "", err
			}
			picked = append(picked, opt)
		}
		if q.TypeCode == 3 {
			if len(picked) > 1 {
				return nil, "", fmt.Errorf("takes one option, got %d", len(picked))
			}
			return picked[0], "", nil
		}
		return picked, "", nil
	case 5:
		s, err := single()
		if err != nil {
			return nil, "", err
		}
		if ms, err := strconv.ParseInt(s, 10, 64); err == nil {
			return ms, "", nil
		}
		t, err := timex.Parse(s, nil)
		if err != nil {
			return nil, "", err
		}
		return t.UnixMilli(), t.Format("2006-01-02 15:04 MST"), nil
	case 7:
		s, err := single()
		if err != nil {
			return nil, "", err
		}
		b, err := strconv.ParseBool(s)
		if err != nil {
			return nil, "", fmt.Errorf("%q is not true or false", s)
		}
		return b, "", nil
	case 11:
		if !q.Multiple && len(strs) > 1 {
			return nil, "", fmt.Errorf("takes one person, got %d", len(strs))
		}
		var ids []map[string]string
		var labels []string
		for _, s := range strs {
			id, label, err := people.ResolvePerson(s)
			if err != nil {
				return nil, "", err
			}
			ids = append(ids, map[string]string{"id": id})
			labels = append(labels, label)
		}
		return ids, strings.Join(labels, ", "), nil
	case 15:
		s, err := single()
		if err != nil {
			return nil, "", err
		}
		u, err := url.Parse(s)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return nil, "", fmt.Errorf("%q is not a URL", s)
		}
		return map[string]string{"link": s, "text": s}, "", nil
	}
	return nil, "", fmt.Errorf("%s fields take a JSON value via --values-json", q.Type)
}

func matchFormOption(options []string, value string) (string, error) {
	for _, o := range options {
		if o == value {
			return o, nil
		}
	}
	var hits []string
	for _, o := range options {
		if strings.EqualFold(strings.TrimSpace(o), strings.TrimSpace(value)) {
			hits = append(hits, o)
		}
	}
	if len(hits) == 1 {
		return hits[0], nil
	}
	quoted := make([]string, len(options))
	for i, o := range options {
		quoted[i] = strconv.Quote(o)
	}
	return "", fmt.Errorf("%q is not an option; options: %s", value, strings.Join(quoted, ", "))
}

// --- commands ---

var (
	bitableFormTable      string
	bitableFormID         string
	bitableFormFields     []string
	bitableFormValuesJSON string
	bitableFormDryRun     bool
)

var bitableFormCmd = &cobra.Command{
	Use:   "form",
	Short: "List, inspect and submit Base forms",
	Long: `Work with Lark Base (Bitable) forms: a form is a form view of a table, and
each submission becomes a record in it. Base automations then act on the
record (for example, posting a card to a chat).

<base> is an app token or a Base URL. With a URL, table= and view= in it pick
the table and form; otherwise --table/--form do, and a Base with a single form
view needs neither.`,
}

var bitableFormListCmd = &cobra.Command{
	Use:   "list <base>",
	Short: "List the form views of a Base",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		t, err := parseFormRef(args[0])
		if err != nil {
			output.Fatal("VALIDATION_ERROR", err)
		}
		if bitableFormTable != "" {
			t.TableID = bitableFormTable
		}
		forms, err := findForms(api.NewClient(), t.AppToken, t.TableID)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}
		output.JSON(map[string]any{"app_token": t.AppToken, "forms": forms, "count": len(forms)})
	},
}

func resolveFormFromArgs(client *api.Client, ref string) formTarget {
	t, err := parseFormRef(ref)
	if err != nil {
		output.Fatal("VALIDATION_ERROR", err)
	}
	if bitableFormTable != "" {
		t.TableID = bitableFormTable
	}
	if bitableFormID != "" {
		t.FormID = bitableFormID
	}
	t, err = resolveFormTarget(client, t)
	if err != nil {
		output.Fatal("FORM_NOT_FOUND", err)
	}
	return t
}

var bitableFormFieldsCmd = &cobra.Command{
	Use:   "fields <base>",
	Short: "Show a form's questions, types, options and what each answer accepts",
	Long: `Show a form's questions joined with their table fields: title, field name,
type, required, visible, select options, and what a --field value may be.

Examples:
  lark bitable form fields EuqDbHsh4aCb2cs0082lX6L9g6g
  lark bitable form fields "https://x.larksuite.com/base/APP?table=tblX&view=vewY"
  lark bitable form fields APP --table tblX --form vewY`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		client := api.NewClient()
		t := resolveFormFromArgs(client, args[0])
		form, err := client.GetBitableForm(t.AppToken, t.TableID, t.FormID)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}
		questions, err := loadFormQuestions(client, t)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}
		t.FormName = form.Name
		output.JSON(map[string]any{"form": t, "shared_url": form.SharedURL, "questions": questions, "count": len(questions)})
	},
}

var bitableFormSubmitCmd = &cobra.Command{
	Use:   "submit <base>",
	Short: "Submit a Base form (creates the record as you); --dry-run validates only",
	Long: `Submit a Base form with answers, as the signed-in user. Lark has no submit-form
API, so this creates the record in the form's table, after checking the
answers as the form would: required questions answered, select answers among
the options, people resolved to open_ids, hidden questions refused. Base
automations that run when a record is added (such as posting a card to a
chat) then run as they do for a form submission.

Answers:
  --field "Question=Value"   by question title, field name or field id
                             (case, spaces and a trailing colon ignored).
                             Repeat a question for multi-select or several people.
  --values-json '{...}'      the same as a JSON object; arrays for several values,
                             and raw JSON for attachment/link/location fields.
People: me, an email, an ou_ open_id, or an exact name (must match one person).
Dates: ISO 8601 (2026-12-21, 2026-12-21T15:04) or Unix milliseconds.

--dry-run resolves and validates everything (read-only calls only) and prints
the exact records API request without sending it. Run it first.

Examples:
  lark bitable form submit EuqDbHsh4aCb2cs0082lX6L9g6g --dry-run \
    --field Project=DST --field "Release Request From=me" \
    --field "Assigned To=yayo@example.com" \
    --field "Gitlab Diff Link=https://gitlab.example.com/x/-/compare/a...b" \
    --field "Migration Type=No Migration Required"`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		in, err := parseFormInputs(bitableFormFields, bitableFormValuesJSON)
		if err != nil {
			output.Fatal("VALIDATION_ERROR", err)
		}
		if len(in.keys) == 0 {
			output.Fatalf("VALIDATION_ERROR", "give answers with --field Question=Value or --values-json")
		}
		client := api.NewClient()
		t := resolveFormFromArgs(client, args[0])
		form, err := client.GetBitableForm(t.AppToken, t.TableID, t.FormID)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}
		t.FormName = form.Name
		questions, err := loadFormQuestions(client, t)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}
		people := directoryPersonResolver{dir: newAPIRecipientDirectory(client, config.GetAppID())}
		fields, answers, err := buildFormSubmission(questions, in, people)
		if err != nil {
			output.Fatal("VALIDATION_ERROR", err)
		}
		path := fmt.Sprintf("/open-apis/bitable/v1/apps/%s/tables/%s/records", t.AppToken, t.TableID)
		if bitableFormDryRun {
			output.JSON(map[string]any{
				"dry_run":  true,
				"form":     t,
				"identity": "user",
				"answers":  answers,
				"request":  map[string]any{"method": "POST", "path": path, "body": map[string]any{"fields": fields}},
				"note":     "nothing was sent; re-run without --dry-run to submit",
			})
			return
		}
		rec, err := client.CreateRecord(t.AppToken, t.TableID, fields)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}
		output.JSON(map[string]any{"submitted": true, "form": t, "record_id": rec.RecordID, "answers": answers})
	},
}

func init() {
	for _, c := range []*cobra.Command{bitableFormFieldsCmd, bitableFormSubmitCmd} {
		c.Flags().StringVar(&bitableFormTable, "table", "", "Table ID (tbl...) holding the form")
		c.Flags().StringVar(&bitableFormID, "form", "", "Form view ID (vew...)")
	}
	bitableFormListCmd.Flags().StringVar(&bitableFormTable, "table", "", "Only this table (tbl...)")
	bitableFormSubmitCmd.Flags().StringArrayVar(&bitableFormFields, "field", nil, "Answer as Question=Value (repeatable)")
	bitableFormSubmitCmd.Flags().StringVar(&bitableFormValuesJSON, "values-json", "", "Answers as a JSON object {question: value}")
	bitableFormSubmitCmd.Flags().BoolVar(&bitableFormDryRun, "dry-run", false, "Validate and print the request without submitting")

	bitableFormCmd.AddCommand(bitableFormListCmd, bitableFormFieldsCmd, bitableFormSubmitCmd)
	bitableCmd.AddCommand(bitableFormCmd)
}
