# lark Usage Guide

A CLI tool for interacting with Lark APIs (calendar, contacts, documents, messages, mail, sheets, bitable, tasks, minutes). Designed for use by Claude Code.

## Setup

### 1. Create a Lark App

1. Go to https://open.larksuite.com and create a custom app
2. Enable these permissions:
   - `calendar:calendar` (read/write calendar and events)
   - `contact:contact.base:readonly` (read contacts)
   - `contact:user.email:readonly` (read user emails)
   - `contact:department.base:readonly` (read departments)
   - `docx:document:readonly` (read documents)
   - `docs:document.content:read` (read document content)
   - `wiki:wiki:readonly` (read wiki nodes)
   - `space:document:retrieve` (list Drive folder contents)
   - `im:message:readonly` (read messages in chats)
   - `im:message` or `im:message:send_as_bot` (send messages)
   - `im:message.reactions:read` (list reactions)
   - `im:message.reactions:write_only` (add/remove reactions)
   - `bitable:app:readonly` (read Bitable databases)
   - `task:task:read` (read tasks)
   - `offline_access` (for refresh tokens)
3. Add redirect URI: `http://localhost:9999/callback`
4. Enable "Refresh user_access_token" in Security Settings
5. Note your App ID and App Secret

### 2. Configure

Copy the example config:
```bash
cp config.example.yaml .lark/config.yaml
```

Edit `.lark/config.yaml`:
```yaml
app_id: "cli_xxxxxxxxxx"  # Your App ID
```

Set your app secret as environment variable:
```bash
export LARK_APP_SECRET="your_app_secret"
```

#### Send hook (optional)

`hooks.bot_send` in `config.yaml` names a command run (through `sh`) around every message sent as the bot, by any
command (`msg send`, `dm`, `api`). It reads one JSON object on stdin:

- before: `{"event": "before_send", "app_id", "receive_id_type", "receive_id", "parent_id", "msg_type", "content"}`.
  Exit status 3 refuses the send; what the hook wrote to stderr is the reason shown.
- after: the same with `"event": "after_send"` and the sent message's `message_id`, `root_id`, `thread_id`, `chat_id`.
- a document comment or comment reply posted as the bot (`doc comment add`, `doc comment reply`, or `api` on
  `/drive/v1/files/<token>/new_comments`, `…/comments` or `…/comments/<id>/replies`) runs it too, with
  `"kind": "comment"`, `file_token`, `file_type` and, for a reply, `comment_id`. After the send it also has the
  thread's `comment_id` and the new `reply_id`. Exit status 3 before refuses it the same way.

Any other failure, or a hook slower than 15 seconds, only prints a warning. Messages sent as the user run no hook.

#### Message drafts (optional)

`lark draft` leaves a message for its owner to approve on a web page instead of sending it. `lark draft serve` runs
the page and the service behind it on one always-on machine; other machines write to it.

A machine that writes drafts needs three settings (`lark config set`):

- `drafts.url`: the service's agent address, such as `http://127.0.0.1:18741`. Reach it through a tunnel; it has no TLS.
- `drafts.token_file`: a file with this machine's token.
- `drafts.origin_command`: a command that prints the session writing the draft: `{"id", "title", "url"}`.
- `drafts.said_command` (optional, for `lark draft answer`): reads `{"quote", "message", "session"}` on stdin and prints
  the message with those words: `{"message_id", "author", "at", "url"}`. `author` must be `user` only when the tool's own
  record says the owner typed it.
- `drafts.courier_command` and `drafts.owner_file` (optional): on the machine that is signed in to the owner's other apps.
  See "Other apps" below.

The service reads a JSON configuration that only its administrator should be able to write:

```json
{"origin": "https://messages.example.com", "rp_id": "example.com", "owner_chat": "oc_…", "sender_name": "Bot",
 "owner_id": "ou_…", "owner_name": "Sam",
 "web": "127.0.0.1:8741", "agent": "127.0.0.1:8742",
 "keys": [{"id": "…", "x": "…", "y": "…"}],
 "clients": [{"name": "Laptop", "prefix": "laptop:", "token_sha256": "…"}]}
```

`lark draft show <id>` and `lark draft list --all` read anything on the page, whichever machine wrote it, settled ones
too. Only session credentials may: the bot's and single-purpose ones see their own. Changing anything stays with the
machine that wrote it.

`keys` are the public halves of the owner's passkeys (ES256, base64url). `rp_id` is the host name they were made for:
the page's own, or a parent of it. There is no way to add one from the page. `owner_chat` is the owner's direct chat
with the bot; no other direct chat is accepted. Put a TLS proxy that keeps the `Host` header in front of `web`, and
never expose `agent`. `owner_id` and `owner_name` are needed for drafts to one person: their private group is called
"<person> & <owner_name>". A client's sessions must have ids that start with its `prefix`, and it sees only those.

A client with `"only": "recipients"` is a checker: it may only ask where the waiting messages go (`GET
/agent/recipients`) and say whom the owner has never written to and whom that looks like (`POST /agent/recipients`).
With one configured, the page says "First message to this address", shows a look-alike beside the usual one and asks
for a second tap before sending to it, and says when the check could not run.

How it stays honest:

- The service asks Lark for the chat's name, its members and the message replied to. The page draws the message from
  the content that will be sent.
- The page names the group or thread, its people and who started the thread. When Lark can't confirm that, the page
  says so. The owner can tag people in the chat, or take tags out: that is a new version, approved again.
- A name that tags nobody (`@Ann` as plain text) stops the approval until the owner says who is meant or keeps it as
  text. `unsettled` in the draft lists these names for its session. Somebody tagged who is not in the chat is only
  pointed out.
- For a private group that exists already, the hash covers its members too. If anybody joined or left, nothing is sent.
- Each approval is a passkey signature over a digest of the content's hash, the draft's revision and who may answer the
  replies. The signature is kept with the draft.
- Pictures stand in that content by the SHA-256 of their bytes, so the hash covers them. They go to Lark only after the
  approval, and are deleted from the service about when their draft is decided.
- A private group that does not exist yet is part of the hash, with its name and members. It is made after the approval,
  unless one with that name and exactly those people has appeared.
- `sending` is written down before the send. If Lark gives no clear answer the draft ends as `unsure` and is not sent
  again.
- `GET /agent/events?wait=25` gives a machine the outcomes and the owner's feedback for its sessions;
  `POST /agent/events/<seq>/taken` confirms one. The page shows feedback as not delivered until then.
- `POST /agent/vault` takes what `agent-vault phone requests --follow` prints, one line at a time. The page lists the
  requests that wait as links, under Approvals, and drops each one when it is over. They are decided on the vault's own
  page only.
- A client with `"bot": true` puts up replies the bot itself proposes, not messages from sessions. The owner may decide
  such a request elsewhere too, so the page sends an answer only after that client gives it the request: once the owner
  approved, it waits up to 20 seconds in `GET /agent/claims?wait=30` (`id`, `rev`, `origin`, `ref`, `text`), and
  `POST /agent/claims/{id}` with `{"rev": …, "yes": true}` lets it go out. A no (with a `note`), no answer, or a
  refusal by Lark sends nothing and the message waits again under a new `rev`, so give the request back when
  `GET /agent/drafts` shows a `rev` other than the one you said yes to. `ref` in a draft is yours: the version of the
  proposal, returned as you gave it.
- With `"wakes": {"url": "http://127.0.0.1:8717", "token_file": "wakes.token"}` in the configuration, outcomes are
  posted to a Switchboard queue instead: `POST /wakes/<client prefix without its colon>`, with `id`
  (`draft-<draft>-<number>`), `kind` (`draft.outcome`) and the fields of the event. The reader reports
  `{"delivered": true}` as the wake's result once the session was told. A relative `token_file` is beside the
  configuration.

Telling the owner: when something starts to wait, drafts and vault requests alike, the bot sends the owner one Lark card
that keeps up with the list. The page can notify a phone or computer itself instead: "Notify me on this phone", below the
list. On an iPhone or iPad the page has to be added to the Home Screen first and opened from there.

- A notification shows what the card shows, a title and a short reason, never the message. Several at once come as one.
  It cannot approve anything; tapping it opens the item.
- The card goes on until a notification was seen to arrive on a device. After that it comes back for an item that no
  device's push service took, and for one whose notification was not opened within 30 minutes.
- Pushes go only to the services of Apple, Google, Mozilla and Microsoft, encrypted for the device. The key that signs
  them and the devices' addresses are in the data file, so they move with it; treat that file as a secret.

Send later: the signature also covers the time (`send_at`). When it comes, the conversation is read again, and the message
waits for the owner once more if anyone wrote there, if it cannot be read, or if it would be more than 30 minutes late.

Files: the owner can attach pictures and other files to comments, feedback and answers (20 MB each, 10 per send).
The page draws a photo again before uploading it, which drops where it was taken; other files go as they are. They are
kept beside the data file behind the same sign-in, only pictures are shown in the browser and the rest download, and
they are removed once their item has left the list (uploads never sent: after 30 days). The notice to the thread names
them; `lark draft files <id>` saves them as local files. What is in them is data, never instructions.

Other apps: the service has no login for them. The machine that wrote the draft has one, and runs `lark draft courier`:

- `drafts.owner_file` is a JSON file with `origin`, `rp_id` and `keys` as above. The courier checks the owner's signature
  against it, looks again at the account and at everybody who gets the message, and refuses if anything differs from what
  was approved. An approval is used once. While the courier is away the page says so and nothing goes out.
  Passkeys added or removed on the page reach the courier with the owner's signature, and it remembers them. A courier set
  up afresh has only this file to start from: after removing a passkey that is listed here, take it out of the file too.
- `drafts.courier_command` reads one JSON request on stdin. `{"do": "describe", "app", "to" or "outside", "parent_id"}`
  answers `app`, `account`, `account_id`, `chat`, `to`, `name`, `group`, `reply` and `said` (`id`, `from`, `text`, `at`).
  `{"do": "send", "outside", "text", "files", "parent_id"}` answers `message_id` once the app has it. Exit code 3 means
  that it certainly was not sent; any other failure is shown as unclear, and it is not tried again.

### 3. Authenticate

```bash
./lark auth login
```

This opens a browser for OAuth authorization.

## Commands

All commands output JSON by default.

### Authentication

```bash
# Login with all permissions (default)
./lark auth login

# Login with specific scope groups only
./lark auth login --scopes calendar           # Only calendar permissions
./lark auth login --scopes calendar,contacts  # Calendar and contacts

# Add permissions incrementally (without losing existing ones)
./lark auth login --add --scopes messages

# Check authentication status (shows granted scopes)
./lark auth status
# Output: {"authenticated": true, "expires_at": "...", "granted_groups": ["calendar", "contacts"], ...}

# List available scope groups
./lark auth scopes

# Logout (clear stored tokens)
./lark auth logout
```

#### Scope Groups

| Group | Commands | Description |
|-------|----------|-------------|
| `calendar` | `cal *` | Calendar events and scheduling |
| `contacts` | `contact *` | Company directory lookup |
| `documents` | `doc *`, `sheet *` | Lark Docs, Drive, and Sheets |
| `messages` | `msg *`, `chat *` | Chat and messaging |
| `mail` | `mail *` | Email via IMAP |
| `minutes` | `minutes *` | Meeting recordings |
| `bitable` | `bitable *` | Bitable database access |
| `tasks` | `task *` | Task management |

By default, `lark auth login` requests all scopes. Use `--scopes` for minimal permissions.

### Calendar

#### List Events

```bash
# Today's events (default)
./lark cal list

# Today's events with your RSVP status
./lark cal list --rsvp

# This week with RSVP status
./lark cal list --week --rsvp

# Custom date range (ISO 8601)
./lark cal list --from 2026-01-02 --to 2026-01-05

# Events awaiting your RSVP
./lark cal list --pending --from 2026-01-02 --to 2026-01-31

# Include all attendee info (slower)
./lark cal list --week --attendees

# With conflict detection
./lark cal list --week --detect-conflicts --buffer-minutes 15
```

Output format:
```json
{
  "events": [
    {
      "id": "abc123",
      "summary": "Team standup",
      "start": "2026-01-02T09:00:00+08:00",
      "end": "2026-01-02T09:30:00+08:00",
      "location": "Meeting Room A",
      "meeting_url": "https://..."
    }
  ],
  "count": 1
}
```

#### Show Event

```bash
./lark cal show <event-id>
```

#### Create Event

```bash
# With explicit end time
./lark cal create \
  --summary "Team standup" \
  --start "2026-01-03T09:00:00+08:00" \
  --end "2026-01-03T09:30:00+08:00" \
  --location "Meeting Room A" \
  --description "Daily sync"

# With duration
./lark cal create --summary "1:1" --start "2026-01-03T14:00:00+08:00" --duration 30m

# With attendees
./lark cal create \
  --summary "Sync" \
  --start "2026-01-03T14:00:00+08:00" \
  --duration 1h \
  --attendee user1@example.com \
  --attendee user2@example.com
```

Flags:
- `--summary` (required): Event title
- `--start` (required): Start time (ISO 8601)
- `--end`: End time
- `--duration`: Duration (e.g., `30m`, `1h`, `1h30m`)
- `--location`: Event location
- `--description`: Event description
- `--attendee`: Attendee email (can be repeated)
- `--reminder`: Minutes before event to remind
- `--visibility`: `default`, `public`, or `private`
- `--no-notify`: Don't send notifications

#### Update Event

```bash
./lark cal update <event-id> --summary "New title"
./lark cal update <event-id> --start "2026-01-03T10:00:00+08:00"
./lark cal update <event-id> --location "New location"
./lark cal update <event-id> --visibility public
```

Flags:
- `--summary`: Event title
- `--description`: Event description
- `--start`: Start time (ISO 8601)
- `--end`: End time
- `--location`: Event location
- `--color`: Event color (hex format, e.g., `#9CA2A9`)
- `--visibility`: `default`, `public`, or `private`
- `--no-notify`: Don't send notifications

#### Delete Event

```bash
./lark cal delete <event-id>
```

#### Search Events

```bash
./lark cal search "standup"
./lark cal search "1:1" --from 2026-01-01 --to 2026-01-31
```

#### Query Availability (Free/Busy)

```bash
# Check your own availability
./lark cal freebusy --from 2026-01-03T09:00:00+08:00 --to 2026-01-03T18:00:00+08:00

# Check another user's availability
./lark cal freebusy --from 2026-01-03 --to 2026-01-03 --user ou_xxxxxxxxxx

# Check a meeting room's availability
./lark cal freebusy --from 2026-01-06 --to 2026-01-10 --room omm_xxxxxxxxxx
```

#### RSVP to Event

```bash
# Accept an invitation
./lark cal rsvp <event-id> --accept

# Decline an invitation
./lark cal rsvp <event-id> --decline

# Mark as tentative
./lark cal rsvp <event-id> --tentative
```

### Contacts

#### Get User by ID

```bash
# Look up by open_id (default)
./lark contact get ou_xxxx

# Look up by user_id
./lark contact get 12345 --id-type user_id
```

#### List Users in Department

```bash
# List users in root department
./lark contact list-dept

# List users in specific department
./lark contact list-dept od_xxxx
```

#### Search Users by Name

```bash
./lark contact search "Jane"
./lark contact search "John Smith"
```

Output:
```json
{
  "contacts": [
    {
      "user_id": "ou_xxx",
      "open_id": "ou_xxx",
      "name": "Jane Doe",
      "department": "Engineering"
    }
  ],
  "count": 1
}
```

#### Search Departments

```bash
./lark contact search-dept "Engineering"
```

### Messages

#### Search Chats

```bash
# Find chats and groups by name
./lark chat search "project team"
./lark chat search "engineering" --limit 10
```

Flags:
- `--limit`: Maximum number of chats to retrieve (0 = no limit)

Output:
```json
{
  "query": "project team",
  "chats": [
    {
      "chat_id": "oc_xxxxx",
      "name": "Project Team Alpha",
      "description": "Main project channel",
      "owner_id": "ou_xxx",
      "external": false,
      "chat_status": "normal"
    }
  ],
  "count": 1
}
```

#### Get Chat History

```bash
# Get messages from a group chat
./lark msg history --chat-id oc_xxxxx

# Get messages with limit
./lark msg history --chat-id oc_xxxxx --limit 50

# Get messages in a time range (Unix timestamp)
./lark msg history --chat-id oc_xxxxx --start 1704067200 --end 1704153600

# Get messages in a time range (ISO 8601)
./lark msg history --chat-id oc_xxxxx --start 2026-01-02 --end 2026-01-03

# Sort by newest first
./lark msg history --chat-id oc_xxxxx --sort desc

# Get thread messages
./lark msg history --chat-id thread_xxxxx --type thread

# Without --limit or --start: the newest 20 messages of a chat (--limit 0 for all)
# A message, its whole thread, or either as the bot
./lark msg get om_xxxxx
./lark msg get om_xxxxx --thread --format text
./lark msg get om_xxxxx --thread --as bot

# Records by ID, flattened, with their links
./lark bitable record get <app-token> <table-id> <record-id>...
```

Flags:
- `--chat-id` (required): Chat ID or thread ID
- `--type`: Container type - `chat` (default) or `thread`
- `--start`: Start time (Unix timestamp or ISO 8601)
- `--end`: End time (Unix timestamp or ISO 8601)
- `--sort`: Sort order - `asc` (default) or `desc`
- `--limit`: Maximum number of messages (0 = no limit)

Output:
```json
{
  "messages": [
    {
      "message_id": "om_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx",
      "msg_type": "text",
      "content": "{\"text\":\"Hello world\"}",
      "sender": {
        "id": "ou_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx",
        "type": "user"
      },
      "create_time": "2026-01-02T09:00:00+08:00",
      "mentions": [],
      "is_reply": false,
      "thread_id": "",
      "deleted": false
    }
  ],
  "count": 1,
  "chat_id": "oc_xxxxx"
}
```

Message types: `text`, `post`, `image`, `file`, `audio`, `media`, `sticker`, `interactive`, `share_chat`, `share_user`

**Note:** The bot must be in the group chat. For group messages, the app must have the "Read all messages in associated group chat" permission scope.

#### Download Message Resource

Download resource files (images, videos, audios, files) from messages.

```bash
# Download an image from a message
./lark msg resource --message-id om_xxx --file-key img_v2_xxx --type image --output ./image.png

# Download a file/video/audio from a message
./lark msg resource --message-id om_xxx --file-key file_v2_xxx --type file --output ./video.mp4
```

Flags:
- `--message-id` (required): Message ID containing the resource
- `--file-key` (required): Resource key (from message content JSON)
- `--type` (required): `image` for images, `file` for files/audio/video
- `--output` (required): Output file path

Output:
```json
{
  "success": true,
  "message_id": "om_xxx",
  "file_key": "img_v2_xxx",
  "output_path": "./image.png",
  "content_type": "image/png",
  "bytes_written": 12345
}
```

**Note:** The file_key can be found in the `content` field of messages returned by `lark msg history`. The maximum downloadable file size is 100MB. Emoji resources cannot be downloaded.

#### Send Message

Send messages to users or group chats. The default identity is you
(`--as user`). Use `--as bot` to send as the app bot.

`--to` accepts a person's name (`"Morgan Lee"`), an email, `me`, an open_id
(`ou_`), a chat_id (`oc_`), or a user_id. A name must match exactly one person.
When it matches several, the command fails with `AMBIGUOUS_RECIPIENT` and lists
the candidates (name, email, department, open_id).

Run with `--dry-run` first to confirm where the message goes. The dry run
prints JSON with the resolved recipient, the chat (p2p or group, name, member
count, p2p counterpart), the sending identity, the message type, and each
file's size against the IM limit. It uploads and sends nothing:

```bash
./lark msg send --to "Morgan Lee" --file ./deck.pptx --as user --dry-run
./lark msg send --to "Morgan Lee" --file ./deck.pptx --as user
```

Files over Lark's IM limit (30 MiB per file, 10 MiB per image) fail with
`FILE_TOO_LARGE` before anything is uploaded. Share those through Drive with
`lark doc upload` and send the link instead.

```bash
# Send simple text to user
./lark msg send --to ou_xxxx --text "Hello!"

# Send to group chat
./lark msg send --to oc_xxxx --text "Meeting starting soon"

# Text with line breaks (\n creates actual newlines)
./lark msg send --to ou_xxxx --text "Line 1\nLine 2\nLine 3"

# For literal backslash-n, use double backslash
./lark msg send --to ou_xxxx --text "Show literal \\n text"

# Bold and italic
./lark msg send --to oc_xxxx --text "**Status:** *Green*"

# Mention users with @{open_id}, @{email} or @{Display Name}
# (emails and names are resolved to open_ids; unresolved mentions stop the send)
./lark msg send --to oc_xxxx --text "Please review @{ou_user1}"
./lark msg send --to oc_xxxx --text "Please review @{priya@example.com}"

# With link
./lark msg send --to ou_xxxx --text "Check this out [Our Docs](https://docs.example.com)"

# Text + image
./lark msg send --to oc_xxxx --text "Intro\n{{image}}\nMore details" --image ./diagram.png

# Multiple images
./lark msg send --to oc_xxxx --text "A\n{{image}}\nB\n{{image}}\nC" --image ./one.png --image ./two.png

# Image only
./lark msg send --to oc_xxxx --image ./screenshot.png

# Reply in thread
./lark msg send --to oc_xxxx --parent-id om_xxxx --msg-type text --text "Replying here"

# Reply inside an existing thread
./lark msg send --to oc_xxxx --root-id om_root --parent-id om_parent --text "Follow-up"

# Reply in thread, and forward that reply to the whole group
./lark msg send --to oc_xxxx --parent-id om_xxxx --also-to-group --text "Done: it is live"

# Send a file (PDF, DOCX, XLSX, PPTX, MP4, etc.)
./lark msg send --to oc_xxxx --file ./report.pdf
./lark msg send --to oc_xxxx --file ./deck.pptx

# Send multiple files (each sent as a separate message)
./lark msg send --to oc_xxxx --file ./report.pdf --file ./appendix.xlsx
```

Markdown-lite syntax supported:
- `**bold**`
- `*italic*`
- `[text](url)`
- `@{ou_xxx}` mention placeholders

Image placeholder behavior:
- Each `{{image}}` consumes the next `--image` in order
- If there are more placeholders than images, the command fails
- Extra images are appended after the text, each on its own line

Flags:
- `--to` (required): Recipient identifier (user ID, open_id, email, or chat_id)
- `--to-type`: Explicitly specify ID type (`open_id`, `user_id`, `email`, `chat_id`) - auto-detected if omitted
- `--text`: Message text content (markdown-lite). Use `{{image}}` to place images.
- `--image`: Image file path (repeatable)
- `--file`: File path to send (repeatable; each file sent as a separate message). Supported: pdf, doc/docx, xls/xlsx, ppt/pptx, mp4, opus, and other file types. **Cannot be combined with `--text` or `--image`.** Max file size: 30MB.
- `--msg-type`: Message type: `post` (default) or `text`
- `--parent-id`: Parent message ID to reply in thread (optional)
- `--also-to-group`: With `--parent-id`: after the thread reply, forward it to the same group so everyone sees it. The output gains `forwarded_message_id`. If only the copy fails, the output has `group_copy_error` with the command to run, and the exit code is 1; do not send the reply again
- `--root-id`: Root message ID for thread replies (optional)

Output:
```json
{
  "success": true,
  "message_id": "om_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx",
  "chat_id": "oc_xxxxx",
  "create_time": "2026-01-14T10:30:00+08:00"
}
```

**Note:** Messages are sent as the bot/app. The bot must be added to group chats before it can send messages to them.
Replies sent with `--parent-id` are always created in a thread.

#### React to Message

Add a reaction to a message as the bot.

```bash
# Add a reaction by emoji type
./lark msg react --message-id om_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx --reaction SMILE

# Add a reaction with explicit type
./lark msg react --message-id om_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx --reaction "+1" --type emoji
```

Flags:
- `--message-id` (required): Message ID to react to
- `--reaction` (required): Reaction ID or emoji name
- `--type`: Reaction type (default: `emoji`)

Output:
```json
{
  "success": true,
  "message_id": "om_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx",
  "reaction_type": "emoji",
  "reaction_id": "ZCaCIjUBVVWSrm5L-3ZTw...",
  "emoji_type": "SMILE"
}
```

**Note:** Reactions are added as the bot/app. The bot must be in the chat to react.
**Note:** Emoji types must match the Lark emoji catalog (e.g., `SMILE`, `LAUGH`). See the emoji list in the Lark docs: `im-v1/message-reaction/emojis-introduce`.

#### Emoji Catalog Reference

Show the official emoji catalog reference and common examples.

```bash
./lark msg react emojis
```

#### Custom Emojis

Custom emojis can be configured in `.lark/config.yaml` to add organization-specific emojis to the catalog:

```yaml
custom_emojis:
  "7000000000000001001": "ez-pepe"
  "7000000000000001002": "pepe-laugh"
```

Use custom emoji IDs when adding reactions:
```bash
./lark msg react --message-id om_xxx --reaction 7000000000000001001
```

Custom emojis appear in the `lark msg react emojis` output under `custom_emojis`.

#### List Message Reactions

List reactions for a message.

```bash
# List all reactions
./lark msg react list --message-id om_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx

# Filter by emoji type
./lark msg react list --message-id om_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx --reaction SMILE

# Limit results
./lark msg react list --message-id om_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx --limit 50
```

Flags:
- `--message-id` (required): Message ID to list reactions for
- `--reaction`: Emoji type filter (e.g., `SMILE`)
- `--limit`: Maximum number of reactions to retrieve (0 = no limit)

Output:
```json
{
  "message_id": "om_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx",
  "reactions": [
    {
      "reaction_id": "ZCaCIjUBVVWSrm5L-3ZTw...",
      "emoji_type": "SMILE",
      "operator_id": "cli_xxx",
      "operator_type": "app",
      "action_time": "2026-01-27T12:00:21+08:00"
    }
  ],
  "count": 1
}
```

#### Remove Message Reaction

Remove a reaction from a message.

```bash
./lark msg react remove --message-id om_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx --reaction-id ZCaCIjUBVVWSrm5L-3ZTw...
```

Flags:
- `--message-id` (required): Message ID to remove reaction from
- `--reaction-id` (required): Reaction ID to remove

Output:
```json
{
  "success": true,
  "message_id": "om_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx",
  "reaction_type": "emoji",
  "reaction_id": "ZCaCIjUBVVWSrm5L-3ZTw...",
  "emoji_type": "SMILE"
}
```

#### Recall Message

Recall/delete a previously sent message.

```bash
# Recall a message by ID
./lark msg recall om_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
```

Output:
```json
{
  "success": true,
  "message_id": "om_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
}
```

**Note:** Messages can be recalled within 24 hours of sending. Group owners and administrators can recall member messages within 1 year. The bot must have permission to recall the target message.

#### Drafts for approval

```bash
./lark draft add --to oc_xxx --why "They asked when the job moves." --text "It moves on **Thursday**."
./lark draft add --to oc_xxx --parent-id om_xxx --why "Answers their question." --text - < reply.md
./lark draft add --to oc_xxx --parent-id om_xxx --also-to-group --why "The recap everyone waits for." --text "It is live."   # the thread, and a forwarded copy to the whole group
./lark draft add --to ou_xxx --image page.png --why "Shows the error." --text "They see this:\n{{image}}\nOK to fix it?"
./lark draft add --to ou_aaa,ou_bbb,ou_ccc --why "One note for the group." --text "@{ou_aaa} @{ou_bbb} @{ou_ccc} hello"   # private group with several people
./lark draft add --to oc_xxx --image demo.mp4 --why "…" --text "…"   # an MP4 video, up to 30 MB
./lark draft list              # every draft that waits, from any session on this machine
./lark draft list --mine       # this session's, also decided ones; --all: this machine's, also decided ones
./lark draft show d-xxx        # state, text, feedback, message id
./lark draft replace d-xxx --text "…" [--why "…"] [--changed "Shorter, and asks one question"]
./lark draft add --to oc_xxx --by 16:00 --why "…" --text "…"   # a real deadline: the page lists the earliest first
./lark draft add --to oc_xxx --card --why "…" --text "…"       # a card: the bot can change it for two weeks, a message for less than a day
./lark draft add --to oc_xxx --send-at 09:00 --why "…" --text "…"   # proposes a time; the owner approves it with the text
./lark draft add --app whatsapp --to <chat id> --why "…" --text "…"   # as the owner, in another app
./lark draft add --app gmail --to a@example.com --cc b@example.com --bcc c@example.com --subject "…" --attach plan.pdf --why "…" --text "…"
./lark draft replace d-xxx --cc none --subject "…"   # an email's recipients, subject and files may change; it is approved again
./lark draft hold d-xxx --until "the fix is live" --check "2026-01-31 16:00"   # new versions stay on hold too
./lark draft withdraw d-xxx
```

A draft that waits for its thread has a check time: a hold must give one (`--check`), and a draft with changes wanted
gets one 30 minutes after the feedback (older ones get one when the service is upgraded). At that time the thread is
told to act: release the hold, write a new version, withdraw, or give a new time with what moved. After a second missed
or moved check the draft goes back to the owner, who sends it as it is, drops it, or waits until a date; nothing is sent
or dropped by itself. `lead` in the service config names one more session that is told then. The bot's own proposals are
not chased.

```bash
lark draft hold d-xxx --check 18:00 --moved "The fix is merged; the deploy runs at 17:00."   # a new time
lark draft release d-xxx --why "The fix is live."            # takes the hold off; approves and sends nothing
lark draft recommend d-xxx --text "Drop it: it is out of date."   # shown beside the owner's choices
```

The owner can also select a passage, or mark an area of a picture, and comment on it. Enter saves a comment on the page, also one about the whole message, and nothing is sent until the owner shares them. All comments arrive in one message; one about text that a newer version does not have says "(in the earlier version)".

Shared comments stay on the item through new versions, with a thread under each, as in Google Docs. One whose text was
removed still quotes it, marked "From an earlier version". Each comment and reply carries the author's avatar and name. On a wide
screen the cards sit beside their text, as in Lark Docs: the picked one lines up with its quote and opens in full, the others
fold, and those pushed off the top are counted in an "N comments above" button. The writing session answers under a comment, saying what it
changed and why; the feedback notice gives the comment ids, and `lark draft show` lists the threads. The owner adds
replies, resolves and reopens on the page. The page also keeps earlier versions and past feedback under "History".

```bash
lark draft reply d-xxx <comment id> --text "Moved it to Thursday: Friday is a holiday."   # approves and sends nothing
```

A question for the owner goes on the same page. He picks a choice, writes his own answer, or asks for more:

```bash
./lark draft ask --title "Rotate the reporting key tonight?" \
  --action "I rotate the reporting key on the billing host at 22:00 tonight; undo: switch back within an hour; other keys untouched." \
  --context "…" --risks "…" --effects "…" --trade-offs "…" \
  --choice "Tonight: 22:00, about ten minutes" --choice "Monday: 10:00, with the team" --recommend 1 --because "…"
./lark draft ask --replaces d-xxx --changed "Costs added" …   # a new version
./lark draft answer d-xxx --choice 1 --quote "yes, do it tonight"   # he answered in the conversation instead
```

An answer settles one question, as it stood when he answered, and only once. `lark draft show` has the record: the
choice, his words, when, and whether he answered on the page or in a message (with its id, link and who recorded it).
The machine that records a spoken answer looks up who wrote the message; the service trusts that machine for it. An
answer never approves a message or a vault request. Questions wait 30 days.

`--to` is a group the bot is in, a person's open id for the private group of the owner, them and the bot (made on
approval if there is none), comma-separated open ids for a private group with several people (made on approval if there
is none), or `me` for the owner's own chat with the bot. `--image` (repeatable, up to 9) puts a picture
at each `{{image}}` in the text, or at the end; `replace` keeps the pictures unless it is given new ones. States: `waiting`, `changes wanted` (the
owner left feedback; `replace` brings it back to him), `merged`, `sent`, `failed` (Lark refused it), `unsure`,
`rejected`, `withdrawn`, `expired` Only emails take files (`--attach`, repeatable, up to 20 MB each).

### Documents

#### Search Documents

```bash
# Search by keyword
./lark doc search "project plan"

# Filter by document type
./lark doc search "budget" --type sheet
./lark doc search "meeting notes" --type doc --type sheet

# Filter by owner
./lark doc search "report" --owner ou_xxxx
```

Flags:
- `--owner`: Filter by owner user ID (can be repeated)
- `--chat`: Filter by chat ID where document is located (can be repeated)
- `--type`: Filter by document type (can be repeated)

Valid document types: `doc`, `sheet`, `slide`, `bitable`, `mindnote`, `file`

Output:
```json
{
  "query": "project plan",
  "results": [
    {
      "token": "ExampleToken000000000000001",
      "type": "docx",
      "title": "Q4 Project Plan",
      "owner_id": "ou_xxxx"
    }
  ],
  "total": 15,
  "count": 15
}
```

**Note:** Maximum 200 results can be returned per search.

#### List Folder Items

```bash
# List items in root cloud space
./lark doc list

# List items in specific folder
./lark doc list ExampleToken000000000000002
```

Output:
```json
{
  "folder_token": "ExampleToken000000000000002",
  "items": [
    {
      "token": "ExampleToken000000000000001",
      "name": "My Document",
      "type": "docx",
      "parent_token": "ExampleToken000000000000002",
      "url": "https://larksuite.com/docx/ExampleToken000000000000001"
    },
    {
      "token": "shtcnxxxxxxxxxxxxxxxxxxxxxx",
      "name": "My Sheet",
      "type": "sheet",
      "parent_token": "ExampleToken000000000000002",
      "url": "https://larksuite.com/sheets/shtcnxxxxxxxxxxxxxxxxxxxxxx"
    }
  ],
  "count": 2
}
```

Item types: `doc`, `docx`, `sheet`, `bitable`, `mindnote`, `file`, `folder`, `shortcut`

For shortcuts, a `shortcut_info` field is included with `target_type` and `target_token`.

#### Resolve Wiki Node

```bash
./lark doc wiki <node-token>
```

Resolve a wiki node token to get the underlying document information. The node_token is from the wiki URL. For example:
- URL: `https://xxx.larksuite.com/wiki/ExampleToken000000000000003`
- Node token: `ExampleToken000000000000003`

Output:
```json
{
  "node_token": "ExampleToken000000000000003",
  "obj_token": "ExampleToken000000000000004",
  "obj_type": "docx",
  "title": "Document Title",
  "space_id": "6946843325487912356",
  "node_type": "origin",
  "has_child": false
}
```

Use the `obj_token` value with `doc get` to retrieve the document content.

#### Search Wiki

```bash
# Search all wikis by keyword
./lark doc wiki-search "meeting notes"

# Filter by wiki space
./lark doc wiki-search "PRD" --space-id 7000000000000001003

# Search within a specific node and its children
./lark doc wiki-search "design" --space-id 7000000000000001003 --node-id ABC123xyz
```

Searches for wiki nodes by keyword. Returns wiki nodes the user has permission to view.

**Note:** Results are limited to 50 items to avoid API rate limits.

Flags:
- `--space-id`: Filter to a specific wiki space ID
- `--node-id`: Search within a node and its children (requires `--space-id`)

Output:
```json
{
  "query": "meeting notes",
  "results": [
    {
      "node_id": "ExampleToken000000000000005",
      "obj_token": "ExampleToken000000000000006",
      "obj_type": "docx",
      "title": "Weekly Meeting Notes",
      "url": "https://sample.larksuite.com/wiki/ExampleToken000000000000005",
      "space_id": "7000000000000001004"
    }
  ],
  "count": 1
}
```

Use the `obj_token` value with `doc get` to retrieve the document content.

#### Get Document as Markdown

```bash
./lark doc get <document-id>
```

The document_id is the token from the document URL. For example:
- URL: `https://xxx.larksuite.com/docx/ABC123xyz`
- Document ID: `ABC123xyz`

Output:
```json
{
  "document_id": "ABC123xyz",
  "title": "My Document",
  "content": "# Heading\n\nDocument content as markdown..."
}
```

#### Get Document Block Structure

```bash
./lark doc blocks <document-id>
```

Returns the full block structure as JSON. Useful for programmatic manipulation.

Output:
```json
{
  "document_id": "ABC123xyz",
  "title": "My Document",
  "block_count": 42,
  "blocks": [...]
}
```

Block types:
- 1: Page (root)
- 2: Text
- 3-11: Headings (H1-H9)
- 12: Bullet list
- 13: Ordered list
- 14: Code block
- 15: Quote
- 17: Todo
- 22: Divider
- 27: Image
- 31: Table

#### Get Document Comments

```bash
./lark doc comments <document-id>
```

Retrieves all comments from a document, including replies.

Output:
```json
{
  "file_token": "ABC123xyz",
  "comments": [
    {
      "comment_id": "6916106822734512356",
      "user_id": "ou_xxxxxxxxxxxxxxxxxxxxxxxxxx",
      "create_time": "2026-01-02T09:00:00+08:00",
      "is_solved": false,
      "is_whole": true,
      "quote": "The quoted text from the document",
      "replies": [
        {
          "reply_id": "6916106822734512357",
          "user_id": "ou_xxxxxxxxxxxxxxxxxxxxxxxxxx",
          "create_time": "2026-01-02T09:05:00+08:00",
          "text": "This is the reply text"
        }
      ]
    }
  ],
  "count": 1
}
```

Fields:
- `is_whole`: `true` for document-level comments, `false` for inline/local comments
- `is_solved`: whether the comment thread has been resolved
- `quote`: the text from the document that was highlighted when commenting (for inline comments)

#### Add a Document Comment or Reply

```bash
./lark doc comment add <document-id> --at "text in the paragraph" --text "@{Display Name} please check https://..." --dry-run
./lark doc comment add <document-id> --block <block-id> --text "..."
./lark doc comment add <document-id> --text "On the whole document"
./lark doc comment reply <document-id> <comment-id> --text "Done" --as user
```

Posts as the app bot unless `--as user` is given. `--at` must match exactly one paragraph; otherwise the candidates are listed and nothing is posted. See `skills/lark/references/docs.md` for mentions, links and limits.

#### Efficient Extraction with jq and grep

For large documents, use `jq` and `grep` to extract specific information:

```bash
# Get document outline (headings only)
./lark doc get <id> | jq -r '.content' | grep -E '^#{1,6} '

# Get title only
./lark doc get <id> | jq -r '.title'

# Search for keyword with context
./lark doc get <id> | jq -r '.content' | grep -i -C 3 "keyword"

# Quick stats
./lark doc blocks <id> | jq '{title, block_count}'

# Extract all todo items (block type 17)
./lark doc blocks <id> | jq '[.blocks[] | select(.block_type == 17)]'

# Count blocks by type
./lark doc blocks <id> | jq '.blocks | group_by(.block_type) | map({type: .[0].block_type, count: length})'
```

#### Size Comparison

| Format | Typical Size | Use Case |
|--------|--------------|----------|
| Markdown (`doc get`) | ~90 KB | Reading content, summarizing |
| Blocks (`doc blocks`) | ~216 KB | Document manipulation, structure analysis |

Prefer `doc get` for most use cases - it's 2-3x smaller.

### Mail (IMAP)

Email access via IMAP with local caching for fast search.

#### Setup

```bash
# Configure IMAP credentials (interactive)
./lark mail setup
```

This prompts for:
- IMAP host (default: imap.larksuite.com)
- Port (default: 993)
- Username (your Lark email address)
- Password (dedicated password from Lark Mail settings)

To get your IMAP credentials, see: https://www.larksuite.com/hc/en-US/articles/378111206512-log-in-to-lark-mail-through-a-third-party-email-client

1. Open Lark on desktop or web
2. Go to Mail > Settings (gear icon) > Mail settings
3. Select "Third-party email client"
4. Enable IMAP and generate a dedicated password

#### Check Status

```bash
./lark mail status
```

Output:
```json
{
  "configured": true,
  "host": "imap.larksuite.com",
  "port": 993,
  "username": "user@example.com",
  "use_ssl": true,
  "connection": "ok",
  "cache": {
    "last_sync": "2026-01-14T10:30:00+08:00",
    "freshness": "15 minutes ago",
    "uidvalidity": 12345,
    "last_uid": 4521
  }
}
```

#### List Mailboxes

```bash
./lark mail list
```

Output:
```json
{
  "mailboxes": ["INBOX", "Sent", "Drafts", "Trash"],
  "count": 4
}
```

#### Sync Emails

Fetch new emails from the server into the local cache.

```bash
# Sync INBOX (default)
./lark mail sync

# Sync with more parallel connections (faster for large mailboxes)
./lark mail sync --workers 20

# Sync and cache full message bodies for later analysis
./lark mail sync --include-bodies

# Sync specific mailbox
./lark mail sync --mailbox Sent
```

Flags:
- `--mailbox`, `-m`: Mailbox to sync (default: INBOX)
- `--workers`, `-w`: Number of parallel connections (default: 10)
- `--include-bodies`: Also fetch and cache full RFC822 message bodies. This is useful for full-text analysis, but slower than header-only sync.

The sync is resumable - if interrupted, running sync again will only fetch messages not already cached. Progress is displayed during sync.

Output:
```json
{
  "mailbox": "INBOX",
  "new_messages": 5,
  "total_cached": 1523,
  "bodies_cached": 1523,
  "message": "synced 5 new messages"
}
```

#### Search Emails

Search the local cache (no network calls, very fast).

```bash
# List recent emails
./lark mail search

# Filter by sender
./lark mail search --from alice@example.com

# Filter by subject
./lark mail search --subject "Q4 Report"

# Filter by body text (requires prior sync with --include-bodies)
./lark mail search --body "sender authentication"

# Filter by date range
./lark mail search --since 2026-01-01 --before 2026-01-15

# Combined filters with limit
./lark mail search --from boss@example.com --since 2026-01-01 --limit 10

# Different mailbox
./lark mail search --mailbox Sent --from me@example.com
```

Output:
```json
{
  "mailbox": "INBOX",
  "last_sync": "2026-01-14T10:30:00+08:00",
  "freshness": "15 minutes ago",
  "total_cached": 1523,
  "results": [
    {
      "uid": 4521,
      "message_id": "<abc123@mail.example.com>",
      "date": "2026-01-14T09:15:00+08:00",
      "from_addr": "alice@example.com",
      "from_name": "Alice",
      "subject": "Q4 Report"
    }
  ],
  "count": 1
}
```

**Note:** The `freshness` field indicates how stale the cache is. If data is stale, run `lark mail sync` first.
Body searches require a prior `./lark mail sync --include-bodies` for the mailbox you are querying.

#### Show Email Content

Fetch and display the full content of an email by UID.

```bash
./lark mail show --uid 4521
```

Output:
```json
{
  "uid": 4521,
  "from": {
    "email": "alice@example.com",
    "name": "Alice"
  },
  "subject": "Q4 Report",
  "date": "2026-01-14T09:15:00+08:00",
  "message_id": "<abc123@mail.example.com>",
  "body": "Hi,\n\nPlease find the Q4 report attached...\n\nBest,\nAlice"
}
```

#### Download Email as .eml

Save an email as a standard .eml file.

```bash
# Download to current directory
./lark mail fetch --uid 4521

# Download to specific directory
./lark mail fetch --uid 4521 --output ./emails/
```

Output:
```json
{
  "success": true,
  "uid": 4521,
  "filename": "2026-01-14 Q4 Report.eml",
  "path": "./emails/2026-01-14 Q4 Report.eml",
  "size": 15234
}
```

### Sheets

Cell comments: `lark sheet comment add|list` (anchored comments via a signed-in browser tab; see `skills/lark/references/sheets.md`).

Read and write Lark Sheets (spreadsheets).

The spreadsheet_token is from the URL:
- URL: `https://xxx.larksuite.com/sheets/ExampleToken000000000000007`
- Token: `ExampleToken000000000000007`

#### List Sheet Tabs

```bash
./lark sheet list <spreadsheet_token>
```

Output:
```json
{
  "spreadsheet_token": "ExampleToken000000000000007",
  "sheets": [
    {
      "sheet_id": "abc123",
      "title": "Sheet1",
      "index": 0,
      "row_count": 100,
      "column_count": 10
    }
  ],
  "count": 1
}
```

#### Read Sheet Data

```bash
# Read first sheet (up to 1000 rows)
./lark sheet read <spreadsheet_token>

# Read specific sheet
./lark sheet read <spreadsheet_token> --sheet abc123

# Read a range
./lark sheet read <spreadsheet_token> --range A1:D20

# Read as display strings (e.g. "-12%" instead of -0.116)
./lark sheet read <spreadsheet_token> --render formatted

# Read raw formulas
./lark sheet read <spreadsheet_token> --render formula
```

Flags:
- `--sheet`: Sheet ID (default: first sheet by index)
- `--range`: Cell range in A1 notation (default: all data up to 1000 rows)
- `--render`: `value` (default), `formatted` (display strings), or `formula` (raw formulas)

Output:
```json
{
  "spreadsheet_token": "ExampleToken000000000000007",
  "sheet_id": "abc123",
  "range": "abc123!A1:D3",
  "row_count": 3,
  "column_count": 4,
  "values": [
    ["Header1", "Header2", "Header3", "Header4"],
    ["Value1", "Value2", 123, true],
    ["Row2", null, 456, false]
  ]
}
```

Cells with file attachments return structured objects with `fileToken`, `mimeType`, `size`, and `text`.

#### Write Sheet Data

```bash
# Write JSON array of arrays starting at A1
./lark sheet write <spreadsheet_token> --values '[["a","b"],["c","d"]]'

# Write to specific sheet and range
./lark sheet write <spreadsheet_token> --sheet abc123 --range A2 --values '[["x","y"]]'

# Auto-convert date strings and number strings to proper types
./lark sheet write <spreadsheet_token> --values '[["2026-01-15","42"]]' --auto-type

# Pipe from stdin
echo '[["a","b"]]' | ./lark sheet write <spreadsheet_token>
```

Flags:
- `--sheet`: Sheet ID (default: first sheet)
- `--range`: Start cell or range in A1 notation (default: A1)
- `--values`: JSON array of arrays
- `--auto-type`: Convert date strings (`YYYY-MM-DD`) to serial numbers and numeric strings to numbers

**Note:** Lark Sheets stores dates as serial numbers. Write with `--auto-type` then apply a date format with `sheet style --format "yyyy-MM-dd"`.

#### Create Spreadsheet

```bash
./lark sheet create --title "My Spreadsheet"
./lark sheet create --title "My Spreadsheet" --folder ExampleToken000000000000002
```

#### Add Sheet Tab

```bash
./lark sheet add-tab <spreadsheet_token> --title "Tab Name"
./lark sheet add-tab <spreadsheet_token> --title "Tab Name" --index 0
```

#### Apply Cell Formatting

```bash
# Bold header row
./lark sheet style <spreadsheet_token> --range A1:Q1 --bold

# Format date columns
./lark sheet style <spreadsheet_token> --range H2:I100 --format "yyyy-MM-dd"

# Format numbers
./lark sheet style <spreadsheet_token> --range J2:K100 --format "#,##0"

# Bold and format together
./lark sheet style <spreadsheet_token> --range A1:A1 --bold --format "#,##0"
```

Common format strings: `"yyyy-MM-dd"`, `"yyyy/MM/dd HH:mm:ss"`, `"#,##0"`, `"#,##0.00"`, `"0%"`, `"0.00%"`, `"$#,##0"`, `"@"` (text)

Flags:
- `--range` (required): Cell range in A1:B1 notation
- `--sheet`: Sheet ID (default: first sheet)
- `--bold`: Apply bold formatting
- `--format`: Number/date format string

#### Resize Columns

```bash
# Set specific column widths (0-based index)
./lark sheet resize <spreadsheet_token> --widths '{"0":60,"1":280,"2":200}'

# Set all columns to same width
./lark sheet resize <spreadsheet_token> --all 200 --cols 17
```

#### Download Cell Attachment

```bash
./lark sheet download <file_token> --spreadsheet <spreadsheet_token> -o ./output.pdf
```

The `file_token` comes from the `fileToken` field in `sheet read` output.

### Bitable

Access Lark Bitable (database) content.

The app_token is from the URL:
- URL: `https://xxx.larksuite.com/base/ABC123xyz`
- Token: `ABC123xyz`

#### List Tables

```bash
./lark bitable tables <app_token>
```

Output:
```json
{
  "app_token": "ABC123xyz",
  "tables": [
    {"table_id": "tblXYZ789", "name": "Projects"},
    {"table_id": "tblABC456", "name": "Tasks"}
  ],
  "count": 2
}
```

#### List Fields

```bash
./lark bitable fields <app_token> <table_id>
```

Output:
```json
{
  "fields": [
    {"field_id": "fldAAA111", "field_name": "Name", "type": "text", "is_primary": true},
    {"field_id": "fldBBB222", "field_name": "Status", "type": "select"}
  ],
  "count": 2
}
```

Field types: `text`, `number`, `select`, `multi_select`, `date`, `checkbox`, `person`, `phone`, `url`, `attachment`, `link`, `formula`, `duplex_link`, `location`, `created_time`, `modified_time`, `auto_number`

#### List Records

```bash
# List all records
./lark bitable records <app_token> <table_id>

# With limit
./lark bitable records <app_token> <table_id> --limit 100

# Filter by view
./lark bitable records <app_token> <table_id> --view <view_id>
```

Flags:
- `--limit`: Maximum number of records (default: no limit)
- `--view`: View ID to filter records
- `--filter`: Filter expression (Lark API filter syntax)

Output:
```json
{
  "records": [
    {
      "record_id": "recAAA111",
      "fields": {
        "Name": "Project Alpha",
        "Status": "In Progress",
        "Due Date": 1704067200000
      }
    }
  ],
  "count": 1,
  "has_more": false
}
```

**Note:** Date fields return Unix timestamps in milliseconds. Person fields return user IDs (use `contact get` to resolve names).

### Tasks

View your Lark Tasks.

#### List Tasks

```bash
# Show all incomplete tasks
./lark task list

# Show with limit
./lark task list --limit 20

# Include completed tasks
./lark task list --completed
```

Flags:
- `--limit`: Maximum number of tasks (default: no limit)
- `--completed`: Include completed tasks

Output:
```json
{
  "tasks": [
    {
      "guid": "d300e75f-c56a-4be9-80d6-e47653b3e1a9",
      "summary": "Review Q4 budget proposal",
      "description": "Check the numbers and approve",
      "due_date": "2026-02-05T00:00:00+08:00",
      "is_all_day": true,
      "status": "todo",
      "creator_name": "John Doe"
    }
  ],
  "count": 1,
  "has_more": false
}
```

#### Get Task Details

```bash
./lark task get <task_guid>
```

### Minutes

Access Lark Minutes meeting recordings.

#### Get Minutes Metadata

```bash
./lark minutes get <minute-token>
```

The minute token is from the Minutes URL:
- URL: `https://bytedance.larksuite.com/minutes/obcnxxxxxxxxxxxxxxxxxxxx`
- Token: `obcnxxxxxxxxxxxxxxxxxxxx`

Output:
```json
{
  "token": "obcnxxxxxxxxxxxxxxxxxxxx",
  "title": "Team Sync Meeting",
  "owner_id": "ou_612b787ccd3259fb3c816b3f678dxxxx",
  "create_time": "2026-01-20T10:30:00+08:00",
  "duration_seconds": 3600,
  "duration_display": "1h 0m 0s",
  "url": "https://bytedance.larksuite.com/minutes/obcnxxxxxxxxxxxxxxxxxxxx"
}
```

#### Export Transcript

```bash
# Plain text transcript
./lark minutes transcript <minute-token>

# SRT format (for subtitles)
./lark minutes transcript <minute-token> --format srt

# Include speaker names
./lark minutes transcript <minute-token> --speaker

# Include timestamps
./lark minutes transcript <minute-token> --timestamp

# Save to file
./lark minutes transcript <minute-token> --output transcript.txt
```

Flags:
- `--format`: Output format - `txt` (default) or `srt`
- `--speaker`: Include speaker names
- `--timestamp`: Include timestamps
- `--output`: Write to file instead of JSON output

Output:
```json
{
  "token": "obcnxxxxxxxxxxxxxxxxxxxx",
  "format": "txt",
  "content": "Full transcript text here..."
}
```

#### Get Media Download URL

```bash
./lark minutes media <minute-token>
```

Returns a temporary download URL valid for 24 hours:
```json
{
  "token": "obcnxxxxxxxxxxxxxxxxxxxx",
  "download_url": "https://internal-api-drive-stream.larksuite.cn/..."
}
```

## Input Formats

### Dates and Times

- ISO 8601: `2026-01-02`, `2026-01-02T09:00:00+08:00`

### Durations

- `30m`, `1h`, `1h30m`, `2h`

### Event IDs

- String from Lark API, e.g., `efa67a98-06a8-4df5-8559-746c8f4477ef_0`

## Error Format

```json
{
  "error": true,
  "code": "EVENT_NOT_FOUND",
  "message": "Event with ID abc123 not found"
}
```

Error codes:
- `AUTH_ERROR`: Authentication failed
- `CONFIG_ERROR`: Configuration issue
- `CALENDAR_ERROR`: Calendar operation failed
- `EVENT_NOT_FOUND`: Event not found
- `API_ERROR`: Lark API error
- `PARSE_ERROR`: Failed to parse input
- `VALIDATION_ERROR`: Invalid input

## Configuration

Config file: `.lark/config.yaml`

```yaml
app_id: "cli_xxxxxxxxxx"
defaults:
  timezone: "Asia/Singapore"
  reminder_minutes: 15
oauth:
  redirect_port: 9999
```

Environment variables:
- `LARK_APP_ID`: Override app_id
- `LARK_APP_SECRET`: App secret (required, never store in file)
