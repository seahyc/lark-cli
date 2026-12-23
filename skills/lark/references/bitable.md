# Lark Bitable Skill

Access and manage Lark Bitable (database) content via the `lark` CLI.

## 🤖 Capabilities and Use Cases

- List, inspect, and read rows (records) from Bitable tables
- Create entire Bitable apps, tables within them, and fields (columns)
- Update and delete tables, fields, and records
- Batch create and batch delete records for bulk edits
- Search records with filter/sort expressions (advanced query)
- Accept raw app tokens OR full Bitable URLs (`https://xxx.larksuite.com/base/<token>`)
- Fill and submit Base forms (form views): list a form's questions, validate answers, dry-run, submit

## 🚀 Quick Reference

**Browse / read:**
```bash
lark bitable tables <app_token>
lark bitable fields <app_token> <table_id>
lark bitable records <app_token> <table_id> --limit 100
lark bitable get <app_token>
```

**Create Bitable + tables + fields:**
```bash
lark bitable create --name "My Tracker"
lark bitable table create --app-token <t> --name "Tasks"
lark bitable field create --app-token <t> --table-id <tbl> --name "Status" --type 3 \
  --property '{"options":[{"name":"Open"},{"name":"Done"}]}'
```

**Write / delete records:**
```bash
lark bitable record create --app-token <t> --table-id <tbl> --fields '{"Name":"Alpha","Status":"Open"}'
lark bitable record update --app-token <t> --table-id <tbl> --record-id <r> --fields '{"Status":"Done"}'
lark bitable record delete --app-token <t> --table-id <tbl> --record-id <r>
```

**Batch:**
```bash
lark bitable record batch-create --app-token <t> --table-id <tbl> \
  --records '[{"Name":"A"},{"Name":"B"},{"Name":"C"}]'
lark bitable record batch-delete --app-token <t> --table-id <tbl> \
  --record-ids rec111,rec222,rec333
```

**Search (filter + sort):**
```bash
lark bitable record search --app-token <t> --table-id <tbl> \
  --filter '{"conjunction":"and","conditions":[{"field_name":"Status","operator":"is","value":["Open"]}]}' \
  --sort '[{"field_name":"Created","desc":true}]' \
  --limit 20
```

**Forms (fill a Base form, e.g. a request form a bot posts cards from):**
```bash
lark bitable form list <app_token_or_url>
lark bitable form fields <app_token_or_url> [--table tbl] [--form vew]
lark bitable form submit <app_token_or_url> --dry-run --field "Question=Value" ...
```

## Commands Reference

### Get records by ID

```bash
lark bitable record get <app-token-or-url> <table_id> <record_id>... [--field Item --field Status] [--as bot]
```

Returns `{"records":[{record_id, fields, record_url, shared_url}], "count", "identity"}`. Text fields come back as plain strings and people as `{id, name}`; `--raw` keeps Lark's shapes. Use this instead of `lark api GET .../records/<id>`. `lark base ...` works the same as `lark bitable ...`.

### Read

#### List Tables
```bash
lark bitable tables <app_token_or_url>
```
Output: `{ "app_token": "...", "tables": [...], "count": N }`

#### Get Bitable Metadata
```bash
lark bitable get <app_token_or_url>
```
Returns name, revision, icon, etc.

#### List Fields
```bash
lark bitable fields <app_token> <table_id>
```
Output: `{ "app_token": "...", "table_id": "...", "fields": [ {field_id, field_name, type, is_primary, property}, ...], "count": N }`

Field type numbers (from Lark):
| # | Type | # | Type |
|---|---|---|---|
| 1 | text | 18 | link (linked record) |
| 2 | number | 19 | lookup |
| 3 | single_select | 20 | formula |
| 4 | multi_select | 21 | duplex_link |
| 5 | date | 22 | location |
| 7 | checkbox | 23 | group |
| 11 | person | 1001 / 1002 | created_time / modified_time |
| 13 | phone | 1003 / 1004 | created_user / modified_user |
| 15 | url | 1005 | auto_number |
| 17 | attachment | 3001 | button |

Before v0.14.0 the CLI mislabelled 1001-1005 (for example `created_user` for a
created-time field) and printed 1005 as `unknown`.

#### List Records
```bash
lark bitable records <app_token> <table_id> [--limit N] [--view <view_id>] [--filter <expression>]
```
Basic read. Use `record search` for complex filter/sort.

### Write

#### Create a Bitable
```bash
lark bitable create --name "Tracker" [--folder fldABC]
```
Creates a standalone Bitable app. `--folder` places it inside a specific Drive folder.

#### Create / Delete Table
```bash
lark bitable table create --app-token <t> --name "Tasks"
lark bitable table delete --app-token <t> --table-id <tbl>
```

#### Create / Update / Delete Field
```bash
lark bitable field create --app-token <t> --table-id <tbl> --name "Status" --type 3 \
  --property '{"options":[{"name":"Todo"},{"name":"Done"}]}'

lark bitable field update --app-token <t> --table-id <tbl> --field-id <f> \
  --name "State" --type 3 --property '{"options":[{"name":"New"},{"name":"Done"}]}'

lark bitable field delete --app-token <t> --table-id <tbl> --field-id <f>
```

### Records

#### Create / Update / Delete
```bash
lark bitable record create --app-token <t> --table-id <tbl> --fields '{"Name":"Alpha"}'
lark bitable record update --app-token <t> --table-id <tbl> --record-id <r> --fields '{"Status":"Done"}'
lark bitable record delete --app-token <t> --table-id <tbl> --record-id <r>
```

`--fields` is a JSON object keyed by **field name** (not field_id), matching what the Lark API expects. Use `bitable fields` first to see the exact names.

#### Batch

```bash
lark bitable record batch-create --app-token <t> --table-id <tbl> \
  --records '[{"Name":"A"},{"Name":"B"}]'

lark bitable record batch-delete --app-token <t> --table-id <tbl> \
  --record-ids rec111,rec222,rec333
```

#### Search (advanced filter/sort)

```bash
lark bitable record search --app-token <t> --table-id <tbl> \
  --filter '{"conjunction":"and","conditions":[{"field_name":"Status","operator":"is","value":["Open"]}]}' \
  --sort '[{"field_name":"Created","desc":true}]' \
  --field Name --field Status \
  --limit 100
```

Flags:
- `--filter`: JSON object in Lark filter format (`conjunction` + `conditions[]`)
- `--sort`: JSON array of sort specs
- `--field`: Field names to return (repeatable) — narrows the result payload
- `--view`: View ID
- `--limit`: Maximum records

## Forms

A Lark Base form is a **form view** of a table. Each submission becomes a
record, and Base automations act on it. A common one posts a card to a chat:
the card's footer reads "From Form" (Chinese clients show "来自 Form") and links
to `/base/<app_token>?ccm_open_type=im_card_automation_link`. That link names the
Base to pass to these commands. Other kinds of Lark form are handled elsewhere:
approval forms are in [approval.md](approval.md), and a form inside a message
card is answered through the card.

```bash
lark bitable form list <base>                       # form views: table_id, form_id, form_name
lark bitable form fields <base> [--table] [--form]  # questions + types, options, required, accepts
lark bitable form submit <base> [--table] [--form] \
  --field "Question=Value" ... [--values-json '{...}'] [--dry-run]
```

`<base>` is an app token or a Base URL. In a URL, `table=` and `view=` pick the
table and form. A Base with a single form view needs neither. A shared form
link (`/share/base/shrl...`) does not name the Base, so it is refused.

**Answers.** Use `--field "Question=Value"`, keyed by question title, field name
or field id; case, extra spaces and a trailing colon are ignored. Repeat a
question to give several values (multi-select, multi-person). `--values-json`
takes the same answers as a JSON object (arrays for several values, raw JSON
for attachment, link and location fields).

| Field type | Value |
|---|---|
| text, phone | string |
| number | `3.5` |
| single / multi select | an option name (case-insensitive); anything else fails and lists the options |
| person | `me`, an email, an `ou_` open_id, or an exact name that matches one person |
| date | ISO 8601 (`2026-12-21`, `2026-12-21T15:04`, local time zone) or Unix ms |
| checkbox | `true` / `false` |
| url | a URL (stored as `{link, text}`) |

The CLI checks answers the way the form does before it writes anything. Every
required visible question must be answered, select answers must be options,
people must resolve, and hidden or read-only (auto-filled) fields are refused.
All problems are reported together.

**Always dry-run first.** `--dry-run` makes only read calls (form, fields,
contact lookups). It prints the resolved answers, with each person's name, and
the exact request it would send:

```bash
lark bitable form submit EuqDbHsh4aCb2cs0082lX6L9g6g --dry-run \
  --field Project=DST --field "Release Request From=me" \
  --field "Assigned To=yayo@glints.com" \
  --field "Gitlab Diff Link=https://gitlab.glints.com/glints/glints-dst/-/compare/A...B" \
  --field "Migration Type=No Migration Required"
# -> {"dry_run": true, "form": {...}, "answers": [...],
#     "request": {"method": "POST", "path": "/open-apis/bitable/v1/apps/<app>/tables/<tbl>/records",
#                 "body": {"fields": {...}}}, "note": "nothing was sent; ..."}
```

**Submitting.** Run the same command without `--dry-run`. It creates the record as
the signed-in user (that user shows as the creator) and prints
`{"submitted": true, "record_id": ...}`. Lark has no "submit form" Open API, so the
CLI writes the record directly. Automations that run when a record is added (such
as the release-request card) behave as they do for a form submission. A submission
is a real request to people: show the dry run to the requester and get a yes first.
To find the card the automation posted, read the chat (`lark msg history --chat-id
oc_...`), then `lark msg link om_...` to share it.

Known form: Platform-Engineering "Please Make a New Release" = Base
`EuqDbHsh4aCb2cs0082lX6L9g6g`, table `tbl7hPIXM5amBhcW`, form `vewvZKZA2o`; the card
lands in chat `oc_dd317279db74d215249cc82b29843759`.

## Extracting IDs from URLs

| URL | Extracted |
|---|---|
| `https://xxx.larksuite.com/base/ABC123xyz` | app_token = `ABC123xyz` |
| `https://xxx.larksuite.com/base/ABC123xyz?table=tblXYZ789` | app_token = `ABC123xyz`, table_id = `tblXYZ789` |

The `--app-token` flag accepts either the raw token or the full URL; the CLI extracts the token via regex.

## Workflow Example: Build a Tracker from Scratch

```bash
# 1. Create the Bitable
lark bitable create --name "Q2 Roadmap"
# → { "app_token": "ABC123xyz", ... }

# 2. Add a table
lark bitable table create --app-token ABC123xyz --name "Items"
# → { "table_id": "tblXYZ789" }

# 3. Add fields
lark bitable field create --app-token ABC123xyz --table-id tblXYZ789 --name "Title" --type 1
lark bitable field create --app-token ABC123xyz --table-id tblXYZ789 --name "Status" --type 3 \
  --property '{"options":[{"name":"Todo"},{"name":"Doing"},{"name":"Done"}]}'

# 4. Bulk insert
lark bitable record batch-create --app-token ABC123xyz --table-id tblXYZ789 \
  --records '[{"Title":"Ship auth v2","Status":"Todo"},{"Title":"Write docs","Status":"Doing"}]'

# 5. Query
lark bitable record search --app-token ABC123xyz --table-id tblXYZ789 \
  --filter '{"conjunction":"and","conditions":[{"field_name":"Status","operator":"is","value":["Todo"]}]}'
```

## Error Handling

Errors return JSON:
```json
{
  "error": true,
  "code": "ERROR_CODE",
  "message": "Description"
}
```

Common error codes:
- `AUTH_ERROR` — Need to run `lark auth login`
- `SCOPE_ERROR` — Missing bitable permissions. Run `lark auth login --add --scopes bitable`
- `API_ERROR` — Lark API issue (permissions on the specific Bitable, invalid field type, etc.)
- `VALIDATION_ERROR` — Bad `--fields` / `--records` / `--filter` JSON

## Required Permissions

Read-only uses `bitable:app:readonly`. Write commands require full `bitable:app` scope.

```bash
lark auth login --add --scopes bitable
```

To check current permissions:
```bash
lark auth status
```

## Tips

- **Field names, not IDs**, in `--fields` / `--records` / filter conditions.
- Date fields are returned and accepted as **Unix timestamps in milliseconds**.
- Select fields are passed by **option text**, not option ID.
- Person fields accept `[{"id":"ou_xxx"}]`; resolve names later via `lark contact get`.
- `--property` on `field create/update` is the raw Lark `property` object — select options go inside `options[]`, number formats go in `formatter`, etc. See Lark field type docs.
- Batch operations are per-request limited — very large datasets should be chunked (Lark limit is typically 500 records per call).
- Always use `--limit` when you're exploring unfamiliar tables; some tables have hundreds of thousands of rows.

## Output Format

All commands output JSON.
