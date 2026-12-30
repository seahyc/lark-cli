# lark

A CLI tool for interacting with Lark/Feishu APIs, designed for use with Claude Code and other AI assistants.

This is a fork of [yjwong/lark-cli](https://github.com/yjwong/lark-cli). You need a Lark or Feishu account and your own Lark app (app ID and secret). Some features also need the Lark desktop app or a Chromium browser with remote debugging turned on.

## Install

Download the archive for your system (Linux, macOS or Windows) from the [latest release](https://github.com/seahyc/lark-cli/releases/latest), check it against `checksums.txt`, and put `lark` on your `PATH`. A release build checks for updates once a day; set `auto_update: "false"` in `config.yaml` to turn that off. To build from source instead, see [Building](#building).

## Why This Tool?

The official Lark MCP server exists, but its tools are not token-efficient. Each tool call returns verbose responses that consume significant context window space when used with AI assistants.

This CLI addresses that by:

- **Returning compact JSON** - Structured output optimized for programmatic consumption
- **Providing markdown conversion** - Documents are converted to markdown (~2-3x smaller than raw block structures)
- **Supporting selective queries** - Fetch only what you need (e.g., just event IDs, just document titles)

The result: AI assistants can interact with Lark using fewer tokens, leaving more context for actual work.

## Features

- **Calendar** - List, create, update, delete events; check availability; find common free time; RSVP
- **Contacts** - Look up users by ID, search by name, list department members
- **Documents** - Read documents as markdown, list folders, resolve wiki nodes, get comments
- **Messages** - Retrieve chat history, download attachments, send messages (to a person by name or email, with `--dry-run` to confirm the recipient, chat, identity, and file size limit first), add/list/remove reactions
- **Mail** - Read and search emails via IMAP with local caching
- **Minutes** - Get meeting recording metadata, export transcripts, download media
- **Unified search** - Search messages, documents, people, and chats in one public-API command

## Quick Start

1. Create a Lark app at https://open.larksuite.com with appropriate permissions
2. Copy `config.example.yaml` to `.lark/config.yaml` and add your App ID
3. Set `LARK_APP_SECRET` environment variable
4. Run `./lark auth login` to authenticate
5. Start using: `./lark cal list --week`

See [USAGE.md](USAGE.md) for full documentation.

For native desktop-only operations, see the [experimental desktop bridge](docs/desktop-bridge.md) and its workflow verification limits.

```bash
# Public APIs only; Lark Desktop does not need to be running.
lark find "quarterly planning"
lark find "incident" --type messages,docs --limit 10
```

Each search surface reports its own error, so a missing scope for one surface
does not discard successful results from the others.

## Building

```bash
make build    # Build binary to ./lark
make test     # Run tests
make install  # Install to $GOPATH/bin
```

## Usage with Claude Code

This tool is designed to be invoked via Claude Code skills. Pre-built skill definitions are included in the `skills/` directory.

### Installing Skills

Copy the skill directories to your Claude Code skills location:

```bash
# Project-specific (recommended)
cp -r skills/lark /path/to/your/project/.claude/skills/

# Or user-wide
cp -r skills/lark ~/.claude/skills/
```

Available skills:
- `calendar` - Manage calendar events, check availability, RSVP
- `contacts` - Look up users and departments
- `documents` - Read documents, list folders, browse wikis
- `messages` - Retrieve chat history, download attachments, send messages to users and chats
- `email` - Read and search emails via IMAP with local caching
- `minutes` - Get meeting recordings, export transcripts, download media

### Configuration

The skills assume `lark` is in your PATH. If not, you can either:

1. Add the binary location to your PATH
2. Edit the skill files to use the full path
3. Set `LARK_CONFIG_DIR` environment variable to point to your `.lark/` config directory

The JSON output format makes it straightforward for AI assistants to parse responses and take action.

## License

MIT - see [LICENSE](LICENSE)
