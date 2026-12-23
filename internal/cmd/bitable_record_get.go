package cmd

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/yjwong/lark-cli/internal/api"
	"github.com/yjwong/lark-cli/internal/output"
)

var (
	recordGetAppToken string
	recordGetTableID  string
	recordGetIDs      []string
	recordGetAs       string
	recordGetFields   []string
	recordGetRaw      bool
)

var bitableRecordGetCmd = &cobra.Command{
	Use:   "get <app-token-or-url> <table_id> <record_id>...",
	Short: "Get one or more records, with their links",
	Long: `Get records by ID. Fields come back flattened (text as a string, people as
name and id) with the link that opens each record.

Examples:
  lark bitable record get BASE tblXXX recAAA recBBB
  lark bitable record get --app-token BASE --table-id tblXXX --record-id recAAA
  lark bitable record get BASE tblXXX recAAA --field Item --field Status`,
	Run: func(cmd *cobra.Command, args []string) {
		appToken, tableID, ids := recordGetAppToken, recordGetTableID, recordGetIDs
		if appToken == "" && len(args) > 0 {
			appToken, args = args[0], args[1:]
		}
		if tableID == "" && len(args) > 0 {
			tableID, args = args[0], args[1:]
		}
		ids = append(ids, args...)
		if appToken == "" || tableID == "" || len(ids) == 0 {
			output.Fatalf("VALIDATION_ERROR", "usage: lark bitable record get <app-token-or-url> <table_id> <record_id>...")
		}
		if recordGetAs != "bot" && recordGetAs != "user" {
			output.Fatalf("VALIDATION_ERROR", "--as must be 'bot' or 'user'")
		}
		appToken = extractBitableToken(appToken)

		client := api.NewClient()
		records := make([]*api.SharedBitableRecord, 0, len(ids))
		for _, id := range ids {
			record, err := client.GetRecord(appToken, tableID, strings.TrimSpace(id), recordGetAs == "user")
			if err != nil {
				output.Fatal("API_ERROR", err)
			}
			record.Fields = selectFields(record.Fields, recordGetFields)
			if !recordGetRaw {
				for name, value := range record.Fields {
					record.Fields[name] = flattenField(value)
				}
			}
			records = append(records, record)
		}
		output.JSON(map[string]any{"records": records, "count": len(records), "identity": recordGetAs})
	},
}

func selectFields(fields map[string]any, names []string) map[string]any {
	if len(names) == 0 {
		return fields
	}
	out := make(map[string]any, len(names))
	for _, name := range names {
		if value, ok := fields[name]; ok {
			out[name] = value
		}
	}
	return out
}

// flattenField drops the styling Lark wraps around field values: rich text
// becomes one string, people keep only name and id.
func flattenField(value any) any {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return value
	}
	var text strings.Builder
	people := make([]any, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			return value
		}
		id, hasID := object["id"].(string)
		name, hasName := object["name"].(string)
		part, hasText := object["text"].(string)
		switch {
		case hasID && hasName:
			people = append(people, map[string]any{"id": id, "name": name})
		case hasText:
			text.WriteString(part)
			if link, ok := object["link"].(string); ok && link != part {
				text.WriteString(" (" + link + ")")
			}
		default:
			return value
		}
	}
	switch {
	case len(people) == len(items):
		return people
	case len(people) == 0:
		return text.String()
	}
	return value
}

func init() {
	f := bitableRecordGetCmd.Flags()
	f.StringVar(&recordGetAppToken, "app-token", "", "Bitable app token or URL")
	f.StringVar(&recordGetTableID, "table-id", "", "Table ID")
	f.StringSliceVar(&recordGetIDs, "record-id", nil, "Record ID (repeatable or comma-separated)")
	f.StringVar(&recordGetAs, "as", "user", "Read as 'user' (default) or 'bot'")
	f.StringSliceVar(&recordGetFields, "field", nil, "Field names to return (repeatable)")
	f.BoolVar(&recordGetRaw, "raw", false, "Keep field values exactly as Lark returns them")
	bitableRecordCmd.AddCommand(bitableRecordGetCmd)
}
