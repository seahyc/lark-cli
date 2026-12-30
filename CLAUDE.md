# Claude Code Instructions for lark

A Go CLI tool for interacting with Lark APIs, designed for use by Claude Code.

## Project Structure

```
cmd/lark/         # Main entry point
internal/
  api/            # Lark API client
  auth/           # OAuth authentication
  cmd/            # Cobra command implementations
  config/         # Configuration handling
  drafts/         # Messages waiting for approval: store, passkey check, web page, agent API
  conflicts/      # Conflict detection
  mail/           # IMAP mail client with caching
  output/         # JSON/human-readable output formatting
  time/           # Date/time parsing
```

## Build & Test

```bash
make build        # Build binary to ./lark
make test         # Run tests
make deps         # Tidy and download dependencies
make install      # Install to $GOPATH/bin
```

## Development Workflow

When adding or updating lark-cli capabilities:

1. **Check Lark API** - Read the official docs to understand the endpoint, request/response format, and required scopes
2. **Update CLI code** - Implement in the CLI following existing patterns (api layer -> cmd layer -> scopes)
3. **Test** - Build with `go build ./cmd/lark`, then test the command against the live Lark API
4. **Update skill docs** - Once verified, update the relevant skill in `skills/lark/references/<module>.md` so Claude agents know about the capability
5. **Release** - Merge to `origin/main` (seahyc/lark-cli), then push a `vX.Y.Z` tag; the Release workflow publishes the archives and `checksums.txt` that `lark update` installs
6. **PR to upstream** - Open a PR to `origin/main` (yjwong/lark-cli) when there are enough cohesive changes

### Git Remotes

- `origin` = `git@github.com:yjwong/lark-cli.git` (upstream)
- `fork` = `git@github.com:seahyc/lark-cli.git` (our fork)

## Public repository

This repository is public. Use made-up names, ids and addresses. People, groups and ids are looked up
in Lark when needed, never listed here; settings that are one owner's go in `config.yaml`.
`scripts/leak-check.py` runs in CI and before each push (`git config core.hooksPath .githooks`).

## Code Conventions

- JSON output by default
- Error responses use structured format: `{"error": true, "code": "...", "message": "..."}`
- Date parsing supports ISO 8601 formats
- Config in `.lark/config.yaml`, secrets via `LARK_APP_SECRET` env var
- Use Cobra for commands, Viper for config

## Commands

See `USAGE.md` for full CLI documentation. Main commands:

### Auth
- `auth login|status|logout` - Authentication

### Updates
- `update [--check|--status|--rollback|--version X]` - Self-update from the latest GitHub release
  (checksum-verified, atomic swap, previous binary kept as `<binary>.prev`). A daily background
  check updates release builds automatically (`internal/selfupdate`); `LARK_NO_AUTO_UPDATE=1` or
  `auto_update: false` in config.yaml turns it off. Hosts update themselves from releases, so a
  release reaches each installed machine within a day of its next `lark` run: never install by hand.

### Calendar (`cal`)
- `cal list` - List events (supports `--week`, `--from`, `--to`)
- `cal show <id>` - Show event details
- `cal create` - Create event
- `cal update <id>` - Update event
- `cal delete <id>` - Delete event
- `cal search <query>` - Search events
- `cal freebusy` - Query availability
- `cal lookup-user` - Get user ID from email
- `cal common-freetime` - Find mutual availability
- `cal rsvp <id>` - Accept/decline invitation

### Contacts (`contact`)
- `contact get <user_id>` - Get user info by ID
- `contact search <name>` - Search users by name
- `contact list-dept [dept_id]` - List users in department
- `contact search-dept <query>` - Search departments by name

### Messages (`msg`)
- `msg history` - Get chat message history
- `msg resource` - Download message attachments
- `msg send` - Send messages to users or chats
- `msg recall` - Recall/delete a message
- `msg link <om_id>` - Shareable applink (`--method auto|copy|position`; position needs no browser)
- `msg react` - Add/list/remove reactions
- `chat search` - Find chats and groups
- `chat picture <chat-id>|--all [--apply]` - Set the two-face picture of a private group of three (dry run by default)

**Message Sending Features:**
- Send text messages with line breaks (`\n` creates newlines)
- Send images with `--image` and place `{{image}}` in text to control placement
- Send files with `--file` (pdf, docx, xlsx, pptx, mp4, etc.)
- Mention users with `@{ou_xxx}` placeholders
- Include links with markdown `[text](url)`
- Send to emails, user IDs, or chat IDs
- Auto-detect recipient types
- Support escape sequences (\n, \t, \", \\)

### Documents (`doc`)
- `doc search <query>` - Search Drive documents
- `doc list [folder_token]` - List items in a Drive folder
- `doc get <document_id>` - Get document content as markdown
- `doc blocks <document_id>` - Get document block structure (JSON)
- `doc comments <document_id>` - Get document comments
- `doc comment add <document_id> --text "..." [--block <id> | --at "<text>"] [--as bot|user] [--dry-run]` - Comment on a paragraph or the whole document
- `doc comment reply <document_id> <comment_id> --text "..."` - Reply in a comment thread
- `doc wiki <node_token>` - Resolve wiki node to document token
- `doc wiki-search <query>` - Search wiki nodes

### Sheets (`sheet`)
- `sheet list <token>` - List tabs in a spreadsheet
- `sheet read <token>` - Read cell data
- `sheet write <token>` - Write cell values
- `sheet create` - Create a new spreadsheet
- `sheet add-tab <token>` - Add a sheet tab
- `sheet style <token>` - Apply bold/number formatting
- `sheet resize <token>` - Resize column widths
- `sheet download <file_token>` - Download cell attachment

### Bitable (`bitable`)
- `bitable tables <app_token>` - List tables in a Bitable
- `bitable fields <app_token> <table_id>` - List fields in a table
- `bitable records <app_token> <table_id>` - List records
- `bitable form list|fields|submit <base>` - Base forms: list form views, show questions, submit answers (`--dry-run` validates and prints the request)

### Tasks (`task`)
- `task list` - List your tasks (incomplete by default)
- `task get <guid>` - Get task details

### Mail (`mail`)
- `mail setup` - Configure IMAP credentials (interactive)
- `mail status` - Show connection and cache status
- `mail list` - List mailboxes/folders
- `mail sync` - Fetch new emails into local cache (supports `--workers` for parallel sync)
- `mail search` - Search cached emails (fast, local)
- `mail show --uid <uid>` - Show email content
- `mail fetch --uid <uid>` - Download as .eml file

**Mail Architecture:**
- Uses IMAP (not REST API) for better search capability
- Local SQLite cache for O(1) search performance
- Credentials stored in `$LARK_CONFIG_DIR/mail.json`
- Cache stored in `$LARK_CONFIG_DIR/mail_cache.db`
- Search results include `freshness` field for cache staleness
- Sync supports parallel connections (`--workers`) for faster initial sync
- Sync is resumable - only fetches messages not already cached
