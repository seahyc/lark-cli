# Messages Skill

Full coverage for Lark chat + message operations via the `lark` CLI: send, read, react, edit, recall, search, forward, group-chat management, and resource downloads.

## 🤖 Capabilities and Use Cases

- Send markdown-lite messages with links and mentions
- **Send as user** (`--as user`, default) or as bot (`--as bot`)
- Send images with `--image` and `{{image}}` placement
- Send files (PDF, PPTX, DOCX, XLSX, etc.) with `--file`; videos (`.mp4`/`.mov`/`.m4v`) go as playable media (auto cover + duration, or pass `--cover`), audio (`.opus`) as a voice message
- Reply in threads with `--parent-id` / `--root-id`
- Edit and recall sent messages
- Add/list/remove reactions; browse the emoji catalog
- Read chat or thread history
- **Search messages across chats** (`msg search`) with filters on chat, sender, time, type
- **Forward** or **merge-forward** messages to another recipient
- Download resources (images/files/audio/video) from messages
- **Group chat management**: create chats, update name/description, add/remove members, pin/unpin messages, get share links, disband chats
- Find chats by name/member or list all visible chats (`chat search`)
- Enumerate recent direct-message (P2P) chats (`chat list-dms`)

## 🚀 Quick Reference

**Send / reply:**
```bash
# Safe send to a person: dry-run first, then the same command without --dry-run
lark msg send --to "Morgan Lee" --file ./deck.pptx --as user --dry-run
lark msg send --to "Morgan Lee" --file ./deck.pptx --as user
lark msg send --to user@example.com --text "Hello!"
lark msg send --to oc_12345 --parent-id om_abcdef --msg-type text --text "Replying here"
lark msg send --to oc_12345 --file ./report.pdf
lark msg send --to oc_12345 --file ./demo.mp4                 # playable video (auto cover + duration)
lark msg send --to oc_12345 --file ./demo.mp4 --cover ./poster.jpg
```

**Leave a message for approval** (when `lark config get drafts.url` is set):
```bash
lark draft add --to oc_12345 --why "One or two sentences for the owner: why this, why now." --text "..."
lark draft add --to oc_12345 --parent-id om_abcdef --why "..." --text - < reply.md   # reply in the thread
lark draft add --to oc_12345 --parent-id om_abcdef --also-to-group --why "..." --text "..."   # the thread, and a forwarded copy to the whole group
lark draft add --to ou_abc --image a.png --image b.png --why "..." --text "...{{image}}..."   # private group with one person
lark draft add --to ou_aaa,ou_bbb,ou_ccc --why "..." --text "@{ou_aaa} @{ou_bbb} @{ou_ccc} hello"   # private group with several people
lark draft list                                               # every draft that waits, from any session on this machine; --mine: this session's
lark draft show d-abc                                         # anything on the page, any machine: state, feedback, message id, whose
lark draft list --all                                         # everything on the page, from every machine, settled too
lark draft replace d-abc --changed "Shorter" --text "..."     # new version, with one line on what is new
lark draft add --to oc_12345 --send-at 09:00 --why "..." --text "..."   # proposes when it goes out
lark draft hold d-abc --until "the fix is live" --check 16:00  # must not go out before that; you are told at 16:00
lark draft hold d-abc --check 18:00 --moved "deploy at 17:00"  # a new check time, with what moved
lark draft release d-abc --why "the fix is live"               # take your hold off; the owner still approves
lark draft withdraw d-abc                                     # no longer needed
```

Tag each person with `@{their full name}` or `@{ou_…}`; one message can tag several people. A plain `@Name` notifies nobody and blocks the approval: if the answer has `unsettled`, fix those names with `lark draft replace`.
The owner reads it on a page and does one of two things: sends it, or shares feedback. Feedback can also mean “drop it”
(then `lark draft withdraw`) or “wait until …” (then `lark draft hold … --check`). The service sends exactly what was
approved, so never send it yourself as well. The outcome comes to the session that wrote it: end the turn, don't poll.
`changes wanted` means feedback: write a new version with `replace`; feedback is not an approval. `unsure` means
Lark gave no clear answer: check the chat before writing it again. `--text` works as in `msg send`; files are not
supported. Pictures and MP4 videos (`--image demo.mp4`, up to 30 MB) go at each `{{image}}`, or at the end; `replace` keeps them unless given new ones. `--to` with a
person's open id is the private group of the owner, them and the bot; comma-separated open ids make a private group with
those people; if there is none, approving makes it. `--to me` is the owner's own chat with the bot. `--by 16:00` (or `--by "2026-01-31 16:00"`) marks a real deadline and lists it
first. `--why` is the line the owner sees in the list: start with what the message does. `on hold` means it
must wait until your check time. When told "check due", act then: `release`, `replace`, `withdraw`, or `hold --check
--moved`. A second missed or moved check gives the decision back to the owner ("stuck"): only add
`lark draft recommend d-abc --text "…"`. Feedback also starts a 30-minute check. The page shows the conversation around the draft and stops an
approval when someone wrote there since, so write a new version if a reply changes what the message should say. Give the owner the draft's `page` link instead of pasting the text.
For a Lark message, "Let this thread answer the replies" is ticked on the page from the start and approved with the message, on
this topic and for facts and status only. The owner may untick it; his choice stays for later versions. The outcome says who answers.
`--send-at 09:00` (or `"2026-01-31 09:00"`) proposes a time, for example the start of their working day; the owner approves text
and time together, or picks another time. Then the state is `scheduled`: it goes out by itself, and only its text may still
change, which needs a new approval. If anyone writes in that conversation first, the owner and the bot included, or it would
be more than 30 minutes late, it is not sent and the owner is asked again (`stopped` says why).
`--app whatsapp` or `--app telegram` drafts a message the owner sends as himself: write it in his voice, and give the chat id
from the app's own tool as `--to`. It takes one picture or video, no `@{…}` mentions, and works only on a machine with a
courier (`lark config get drafts.courier_command`). The page shows the account and everybody who gets it.
`--app gmail` or another configured mail app drafts an email from the owner: `--to`, `--cc` and `--bcc` (commas between people), `--subject`,
`--attach` for files, plain text only. `--parent-id <message id>` answers in that thread; its people are not added for you, so
name every recipient. `replace` may change any of these (`--cc none` clears it).
A Lark message link in the text or in `--why` also shows the owner the message it points to (up to three).
Feedback may hold comments on passages: each is `On “passage”, in “…text before [passage] text after…” (d-… version 3, characters 190–206):`
or `On picture 1, name (the area …):`, then the comment. Characters count in the text as the page shows it. `draft get` also has them.
Answer all of them in the new version.

**Ask the owner to decide something**, on the same page:
```bash
lark draft ask --title "Rotate the reporting key tonight?" \
  --action "I rotate the reporting key on the billing host at 22:00 tonight; undo: switch back within an hour; other keys untouched." \
  --context "..." --risks "..." --effects "..." \
  --trade-offs "..." --choice "Tonight: 22:00, about ten minutes" --choice "Monday: 10:00, with the team" \
  --recommend 1 --because "..."                                # every part is required; two to four choices
lark draft ask --replaces d-abc --changed "Costs added" ...    # he asked something back: a new version
lark draft answer d-abc --choice 1 --quote "yes, tonight"      # he answered in the conversation instead
```
`--action` is shown first, as "What I propose, exactly": what changes, on which system, by whom and when, how it is
undone, and what is not included. `--replaces` keeps it unless you give another. He decides from this alone, so put in what he needs: links as `[text](https://...)`, `**bold**` and `- ` lists work, and
`\n` starts a new line. The outcome comes to the session that asked: end the turn, don't poll. An answer covers only the
choice as written, and only once. When he answers in words, record it at once with `answer`: quote his exact words
(`--thread <id>` or `--message <id>` when he said it elsewhere). It is refused unless he typed that message himself,
after the question. A tool that acts on the answer names what it is for with `--about` and reads `lark draft show <id>`:
`state`, `origin`, `question.about` and `answer` (choice, words, by, at, how, said). What needs agent-vault still needs its own approval there: put that link in the context.

**Ask the owner to read or review a document or page**, on the same page:
```bash
lark draft review --title "Plan for the January release" --link "https://..." \
  --context "It goes to the team on Monday. Check the dates in part 2." --done "Looks good"
```
He opens the link, then presses the button or writes what should change; then send a new version with `--replaces <id>`
and the same flags. The button means only what it says: for a yes to something, use `ask`.

**Read / search / forward:**
```bash
lark dm "Alice" --last 20
lark dm "Alice" --reply "On it" --compact
lark msg history --chat-id oc_12345 --limit 10
lark msg search "incident" --chat-id oc_xxx --limit 20
lark msg forward --message-id om_xxx --to oc_yyy
lark msg merge-forward --message-ids om_a,om_b,om_c --to oc_yyy
lark msg link om_xxx                                          # shareable applink (Copy link; falls back to a position link)
lark msg link om_xxx --method position                        # browser-free applink to the message's position
```

**Edit / recall / react:**
```bash
lark msg edit --message-id <message-id> --text "Fixed typo"
lark msg recall om_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
lark msg react --message-id om_xxx --reaction SMILE
```

**Group chat management:**
```bash
lark chat search "project team"
lark chat list-dms --limit 100                                         # enumerate recent P2P chats
lark chat dm-cache                                                     # inspect person -> chat_id cache
lark chat dm-cache --verify                                            # verify all entries, drop bad ones
lark chat create --name "Launch Room" --members alice@x,bob@x
lark chat create --name "1:1 w/ Alice" --to alice@x                    # 1:1 shortcut
lark chat update <chat-id> --name "Launch Room 2" --description "Updated"
lark chat member add <chat-id> --members carol@x
lark chat member remove <chat-id> --members ou_xxx
lark chat pin <chat-id> --message-id om_xxx
lark chat pins <chat-id>
lark chat unpin <chat-id> --message-id om_xxx
lark chat link <chat-id>
lark chat delete <chat-id>                                             # disband (owner only)
```

## Running Commands

Ensure `lark` is in your PATH, or use the full path to the binary. Set the config directory if not using the default:

```bash
lark msg <command>
lark chat <command>
# Or with explicit config:
LARK_CONFIG_DIR=/path/to/.lark lark msg <command>
```

## Commands Reference

### Send Messages

Send messages to users or group chats. By default sends **as the user** (your identity); use `--as bot` to send as the bot.

```bash
lark msg send --to ou_xxxx --text "Hello!"
lark msg send --to ou_xxxx --text "Hello!" --as bot
```

Reply in thread:

```bash
lark msg send --to oc_xxxx --parent-id om_xxxx --msg-type text --text "Replying here"
```

#### Sending to the right person (recommended flow)

1. Address the person by name, email, or `me`. No open_id lookup needed:
   ```bash
   lark msg send --to "Morgan Lee" --file ./deck.pptx --as user --dry-run
   ```
2. Read the JSON. Check `ok`, `recipient.person` (name, email, open_id),
   `chat` (`chat_mode` p2p/group, group `name`, `user_count`, and for a p2p
   chat the `counterpart` taken from the chat's member list), `identity`
   (`as` user/bot, and which user), `message.msg_type`, and each
   `message.attachments[]` entry (`size`, `limit`, `within_limit`). A dry run
   uses read-only contact/chat APIs only. It never uploads or sends, and it
   exits 1 when `problems` is non-empty.
3. Run the same command again without `--dry-run`. When `--to` was a name,
   stderr prints `note: --to "..." resolved to Name <email> (ou_...)`.

Name resolution rules (`--to "Name"`, or `--to-type name` to force it):
- Contact search runs and the CLI picks the **one** hit whose name equals the
  query (case/space-insensitive). Failing that, it picks the one hit whose name
  contains every query token as a word prefix (`"mo lee"` matches `Morgan Lee`).
- More than one plausible person fails with `AMBIGUOUS_RECIPIENT` and lists
  `candidates` (name, en_name, email, department, open_id). Re-run with the
  chosen open_id or email. The CLI never guesses.
- No plausible person fails with `RECIPIENT_NOT_FOUND`, listing near-misses
  when there are any.
- IDs keep their usual meaning: `ou_` open_id, `oc_` chat_id, `x@y` email,
  numeric or user_id-shaped tokens such as `3e3cf96b`. An explicit
  `--to-type` other than `name`/`me` turns name lookup off.
- `--to me` sends to yourself (your own open_id).
- Name lookup uses contact search with the **user** token, so it requires a
  completed `lark auth login`. `department` may be empty when the tenant
  hides department info from the app.

File size limits are checked **before** anything is uploaded or sent. Lark IM
allows 30 MiB per file (`POST /im/v1/files`, error 234006 when exceeded) and
10 MiB per image (`POST /im/v1/images`). It rejects empty files (234010). An
oversize `--file` fails with `FILE_TOO_LARGE`. For a large deck or video,
upload it to Drive and send the link:
```bash
lark doc upload ./deck.pptx            # returns the Drive file URL
lark msg send --to "Morgan Lee" --text "Deck: <url>" --as user --dry-run
```

Identity: `msg send` already defaults to `--as user`, so you do not need to
pass it. Passing it anyway documents the intent. `--as bot` sends as the app
bot; the dry run shows that as `identity.as: "bot"` with the `app_id`.

Flags:
- `--to` (required): Recipient: a person's name (`"Morgan Lee"`), email, `me`, open_id (`ou_`), chat_id (`oc_`), or user_id
- `--to-type`: Explicitly specify the recipient type (`name`, `me`, `open_id`, `bot_open_id`, `user_id`, `email`, `chat_id`). It is auto-detected if omitted
- `--dry-run`: Resolve and print recipient, chat, identity, and file size checks as JSON. Nothing is uploaded or sent
- `--text`: Message text (markdown-lite). Use `{{image}}` to place images.
- `--image`: Image file path (repeatable)
- `--file`: File path to send (repeatable; each file sent as a separate message). The CLI picks the message type from the extension: **video** (`.mp4`/`.mov`/`.m4v`) is sent as a playable **media** message, **audio** (`.opus`) as a **voice** message, and everything else (pdf, doc/docx, xls/xlsx, ppt/pptx, and any other type via `stream`) as a plain file. **Cannot be combined with `--text` or `--image`.** Max 30 MiB per file and 10 MiB per `--image` (Lark IM limits). The CLI checks sizes before uploading and fails with `FILE_TOO_LARGE`. Use `lark doc upload` and send the link for anything larger.
- `--cover`: Cover image for a video `--file` (optional). If omitted, a plain placeholder cover is generated automatically — Lark overlays its own play button. A video *must* have a cover or Lark stores it as `nonsupport` ("This message type is currently not supported"); the CLI handles this for you. Video duration is read from the mp4 and shown on the thumbnail automatically.
- `--msg-type`: `text` (default) or `post` — auto-upgraded to `post` when `--text` contains `**`/`@{` mentions or `--image` is used
- `--as`: `bot` or `user` (default)
- `--parent-id`: Parent message ID for threaded reply
- `--also-to-group`: With `--parent-id`: also forward the thread reply to its group, the nearest thing to Lark's "Also send to group" (the copy looks like a forwarded message). If only the copy fails, `group_copy_error` has the command to run and the exit code is 1: never send the reply again
- `--root-id`: Root message ID for thread replies

### Code blocks / rich markdown (interactive card)

`lark msg send --text` (markdown-lite, `post`/`text`) does **NOT** render fenced
code blocks — triple-backticks show up literally in Lark. To get a real
rendered code block (line numbers + syntax highlighting), send an **interactive
card** with a `markdown` element via the `lark api` passthrough. Works `--as user`.

```bash
# Build the card body (content must be a JSON *string*), then POST it.
python3 - <<'PY' > /tmp/card.json
import json
md = """```bash
POST /api/auth/token
grant_type=refresh_token
```

```json
{ "activeRole": "COMPANY", "availableRoles": ["COMPANY"] }
```"""
card = {"config": {"wide_screen_mode": True},
        "elements": [{"tag": "markdown", "content": md}]}
print(json.dumps({"receive_id": "ou_xxx_or_oc_xxx",
                  "msg_type": "interactive",
                  "content": json.dumps(card)}))
PY

lark api POST /open-apis/im/v1/messages \
  --params '{"receive_id_type":"open_id"}' \
  --data "$(cat /tmp/card.json)" --as user
```

Notes:
- `receive_id_type` is `open_id` for a DM (the recipient's `ou_…`) or `chat_id`
  for a group (`oc_…`); set `receive_id` to match.
- The API echoes the card back as flattened `text` runs with literal backticks
  — that's only Lark's internal storage form. The actual chat render is a proper
  code block. Don't be fooled by the echo.
- The card markdown element supports the usual fences incl. a language tag
  (` ```json `, ` ```bash `) for highlighting. Threading: cards can't use
  `--parent-id`; post the card to the chat directly (or as a normal reply +
  separate card).

### Read a message or its thread (use these, not `lark api`)

| You want | Command | Not |
|---|---|---|
| One message, with `chat_id`, `root_id`, `parent_id`, `thread_id` | `lark msg get om_x --format json` | `lark api GET .../im/v1/messages/om_x` |
| The whole thread a message is in | `lark msg get om_x --thread --format text` | get, parse `thread_id`, list |
| Either of those as the bot | add `--as bot` | |
| Latest N messages of a chat | `lark msg history --chat-id oc_x --limit N --format text` | `lark api GET .../im/v1/messages?container_id=...` |

JSON from `msg get` and `msg history` is `{"messages":[{message_id, msg_type, content, sender, create_time, mentions, thread_id, root_id, parent_id, context}], "count", "identity"}`, not the raw `data.items`.

Without `--limit` or `--start`, `msg history` returns the newest 20 messages of a chat and sets `has_more`. `--limit 0` reads everything. Threads are read whole. `--chat-id` also takes a message ID, meaning that message's thread.

### Read Chat History

```bash
lark msg history --chat-id oc_xxxxx --limit 50 --sort desc
```

Normal reads emulate the surrounding context visible in Lark itself. In JSON,
each message can include `context.reactions` (grouped emoji plus the people who
reacted) and `context.thread` (exact reply count plus the latest three decoded
replies). In `--format text`, the same information is rendered immediately
below the message as `reactions:` and `thread:` lines. The primary message
content is unchanged if either optional context endpoint is unavailable.

Flags:
- `--chat-id` (required): Chat ID or thread ID
- `--type`: `chat` (default) or `thread`
- `--as`: `bot` or `user` (default). User mode works for DMs and any group you're in.
- `--start` / `--end`: Time range (Unix timestamp or ISO 8601)
- `--sort`: `asc` (default) or `desc`
- `--limit`: Maximum messages (`0` = no limit)

#### Agent-readable transcript: `--format text`

```bash
lark msg history --chat-id oc_xxxxx --limit 20 --format text
```

The global `--format text` flag (also valid on `lark dm` and `lark msg search`) emits **one fully-decoded plain-text block per message** instead of raw JSON. No JSON-walking required — content is decoded deterministically and senders/mentions are resolved to display names:

```
[2026-05-29T10:11:12Z] Alice (thread:1a2b3c4d): kickoff, see docs (https://x.io) @Bob
[2026-05-29T10:11:18Z] ↳ bot: on it
      second line of a multi-line message is indented
```

Decoding rules: `text`→text · `a`→`label (url)` · `at`→`@Name` · `img`/`media`/`file`→`[image|video|file <key>]` · `code_block`→the code verbatim, newlines intact · `md`→markdown source · `hr`→`---` · `post`→title + paragraphs joined by newlines · `interactive` card→`[card] <title>` plus every text/markdown element · recalled→`[recalled]` · audio/sticker/shared→`[audio]`/`[sticker]`/`[shared chat]`. An unrecognized tag renders as `[tag:<name>] <text>` rather than being dropped, so content loss is always visible. Replies are prefixed `↳` and indented; thread messages carry a `thread:<short>` tag so you can follow threading. `pretty`/`json`/`ndjson` are unchanged.

> `code_block` matters more than it looks: Lark puts anything pasted as a code
> block (keys, configs, logs, stack traces) in that tag, and it is usually the
> payload the message is actually about. `--format text` and `dm --compact`
> share one decoder, so they always agree on what a message says.

### Search Messages Across Chats

```bash
lark msg search "incident" --chat-id oc_xxx --limit 20
lark msg search "report" --after 2026-04-01 --before 2026-04-15
lark msg search "design" --sender ou_xxx --type text
```

Searches all chats visible to the authenticated user. Always uses the user token (`im:message:search` scope).

Flags:
- `<query>` (positional, required): Search text
- `--chat-id`: Restrict to a specific chat (**client-side**, see note)
- `--sender`: Restrict to messages from a sender, open_id (**client-side**, see note)
- `--type`: Filter by message type (`text`, `image`, `file`, etc.)
- `--after` / `--before`: Time range
- `--limit`: Maximum results
- `--format text`: Compact one-line-per-hit transcript (`[ts] sender @ chat: snippet`)

> ⚠️ **`--sender` and `--chat-id` are filtered client-side.** Lark's search API silently ignores its `from_ids` / `chat_ids` parameters and returns global results mixing senders and chats, so the CLI applies these filters **after** fetching (matching `meta_data.from_id` / `meta_data.chat_id`) and prints a one-line note to **stderr** when it does. Because matching hits can be sparse across the global result stream, the CLI scans up to 50 pages looking for `--limit` matches before stopping. The JSON output includes `"client_side_filtered": true` when a client-side filter was applied.

### Forward Messages

```bash
lark msg forward --message-id om_xxx --to oc_yyy       # default --as bot (required by Lark API)
```

Forward a single existing message to another recipient. **Bot-only by Lark API design** — user token is not supported by the forward endpoint.

Flags:
- `--message-id` (required): Message to forward
- `--to` (required): Recipient ID
- `--to-type`: Auto-detected if omitted
- `--as`: `bot` (default) or `user`

### Merge-forward Messages

```bash
lark msg merge-forward --message-ids om_a,om_b,om_c --to oc_yyy
```

Merge multiple messages into a single combined message and forward.

Flags:
- `--message-ids` (required): Comma-separated message IDs
- `--to` (required): Recipient ID
- `--to-type`: Auto-detected if omitted
- `--as`: `bot` (default) or `user`

### Edit a Sent Message

```bash
lark msg edit --message-id om_xxx --text "Fixed typo"
```

**Bot-only by Lark API design** — only works on messages the bot itself sent (the `--as` flag is locked to `bot`). Messages you sent via `--as user` cannot be edited via the API; recall and resend instead.

### Recall Messages

```bash
lark msg recall om_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx            # default --as user
lark msg recall om_xxx --as bot                                # for bot-sent messages
```

Recalls/deletes previously sent messages. Default identity is `--as user`. Switch to `--as bot` to recall messages the bot sent.

### React to a Message

```bash
lark msg react --message-id om_xxx --reaction SMILE
lark msg react list --message-id om_xxx --reaction SMILE --limit 50
lark msg react remove --message-id om_xxx --reaction-id ZCaCIjUBVVWSrm5L-3ZTw...
lark msg react emojis    # list supported emoji types
```

**Custom Emojis:** Configure org-specific emojis in `.lark/config.yaml`:

```yaml
custom_emojis:
  "7000000000000001001": "ez-pepe"
```

### Read a copied message link without foregrounding the browser

```bash
lark msg get 'https://applink.larksuite.com/client/message/link/open?token=...'
lark msg history --chat-id 'https://applink.larksuite.com/client/message/link/open?token=...' --format text
```

URL inputs automatically use the selected browser's signed-in Lark web
Messenger session to resolve the exact chat position. Existing ID inputs do not
use a browser.

How it stays fast (a warm resolve takes about 2 s, most of it Open API calls):

- A token always names the same message, so the answer is cached in
  `<user cache dir>/lark-cli/message-links.json` (`~/.cache/lark-cli/` on Linux,
  `~/Library/Caches/lark-cli/` on macOS; `LARK_MSG_LINK_CACHE` overrides it).
  A cached link needs no browser at all. The file also remembers each chat's
  internal id (so `msg link --method copy` skips the chat-list scan) and the
  browser's DevTools port and resolver tab.
- Reading a link needs no Messenger tab. The CLI reads the Lark `session` cookie
  from the running browser over its DevTools port (from `browserctrl browsers`, or
  `LARK_CDP_PORT`) and asks Lark's web gateway directly: one small request, the
  same one the web client sends. The cookie is used for that request only; it is
  never written to disk or printed, and it is only sent to Lark's gateway host.
  The browser must be running and signed in to Lark, with or without a Lark tab.
  `LARK_MSG_LINK_NO_GATEWAY=1` switches this route off.
- Creating a copy link (`lark msg link`) uses the same route, with no tab, once
  the chat's internal id is known. The CLI remembers it the first time it reads
  or creates a link in that chat.
- A Messenger tab is the fallback: when the gateway route fails (Lark changed it),
  for the first copy link in a chat the CLI has not seen (it needs the Messenger
  chat list), and for links to thread replies. There the CLI talks to the
  browser's DevTools port directly and runs one call in a Messenger tab that is
  already loaded: its own kept tab first, then any other Messenger tab of the
  workspace. It never navigates, focuses or closes another tab.
- Only when no Messenger tab is usable does it open one in the background
  (browserctrl agent `lark-msg-link`), and it keeps that tab for later runs. That
  first load costs 5 to 40 s: Lark's web client can take that long to answer its
  first call. Opening or reloading a Messenger tab can put the workspace's other
  Messenger tabs into "degraded" mode, so a degraded kept tab is reloaded only when
  no other tab is ready.
- A kept tab (fallback route only) is a live Messenger: it
  keeps syncing in the background. On a small shared machine that can cost a CPU
  core or more and steady disk writes. There, run `lark msg close-tab` from a timer: it closes the kept tab once no lookup has
  used it for `--idle` (default 10m; `--idle 0s` closes it now) and prints
  `{"closed": true|false, "reason": "..."}`. It only closes the tab lark opened,
  only while it still shows Messenger, and never a browser's last tab. The next
  lookup opens a fresh tab and pays the first-load cost again.
- A signed-out session fails at once with a message naming the browser and the
  sign-in page.
- When the DevTools port cannot be reached, it falls back to browserctrl alone
  (open a temporary tab, evaluate, close it).
- The message is then found with one Open API call in a few seconds of history
  around its create time, matched by exact position; if that misses it pages
  back through the chat as before.
- `LARK_MSG_LINK_TRACE=1` prints a timed trace of these steps on stderr.

If `msg get <url>` fails with `unknown flag: --browser`, or with an
`unexpected non-JSON response (HTTP 404)` error (older builds said
`invalid character 'p' after top-level value`), the `lark` on PATH predates
link support and sent the URL to the API as a message ID. Check `which -a lark`
and rebuild with `make build` in the lark-cli repo; `~/.local/bin/lark` should
be a symlink to the repo's `lark` binary.

Chrome, Edge, Brave, Chromium, Arc, and Dia are supported when accessible through
browserctrl. When no browser override is supplied, the CLI reads the operating system’s
default HTTPS browser (macOS, Linux, or Windows). It does not choose whichever
browser happens to be accessible. Safari and Firefox are not supported by this
background resolver. Only Dia has been verified live so far.

```bash
lark msg get '<message-url>' --browser chrome --workspace-url https://your-team.larksuite.com
```

Settings, in precedence order: command flags; `LARK_MSG_LINK_BROWSER` and
`LARK_MSG_LINK_WORKSPACE_URL`; `message_links.browser` and
`message_links.workspace_url` in the existing CLI config. `BROWSERCTRL_BROWSER`
is also accepted as the final browser fallback.

With a workspace URL, no existing Messenger tab is required: the resolver tab
uses the browser's existing login cookies. Without one, the CLI discovers the
workspace from the browser's open tabs: any tab on a tenant workspace host
(`<team>.larksuite.com`, `<team>.sg.larksuite.com`, `<team>.feishu.cn`) counts,
including docx, sheets, wiki, and Messenger tabs; no Messenger tab is needed.
Service hosts (`open.`, `applink.`, `www.`, `accounts.`, `passport.`, and similar),
plain `http`, and public `/share/`, `/invite`, `/l/`, `/form/` links are ignored.
If tabs from more than one workspace are open, it fails and asks for
`--workspace-url`.

A workspace found by discovery is cached to `message_links.workspace_url` after
the command succeeds (an existing value is never overwritten; a failed write does
not fail the command). To set it explicitly, or set the browser:

```bash
lark config set message_links.workspace_url https://<team>.larksuite.com
lark config set message_links.browser dia
lark config get message_links.workspace_url
```

`lark config set` validates the value (workspace URLs must be a Lark/Feishu
workspace origin; the stored form is `https://<host>/messenger/`). If nothing can be
found, the error shows this command; `--workspace-url` and
`LARK_MSG_LINK_WORKSPACE_URL` also work. An expired login fails explicitly; sign in
through the browser and retry. Credentials stay inside the browser.

`msg get` reads the linked message; `msg history` follows its `thread_id` to read
replies using user API access.

The resolver uses a private Lark read operation and may need updating after Lark
changes. Unsupported thread-position/multi-message links, denied access, and
messages beyond the bounded 10,000-message history scan fail explicitly. A
message without a thread can still be read with `msg get`.

### Create a message link

```bash
lark msg link om_xxx                       # --method auto (default): copy link, else position link
lark msg link om_xxx --method position     # no browser; works for any chat you can read
lark msg link om_xxx --method copy         # copy link only; fail rather than fall back
lark msg link om_xxx --chat-id oc_yyy --browser dia --workspace-url https://your-team.larksuite.com
```

**Position link** (`--method position`):
`https://applink.larksuite.com/client/chat/open?openChatId=oc_...&position=N`, built
from the message's chat id and `message_position` in the Open API. It needs no
browser and no recent-chats entry. Lark's client resolves `openChatId` itself and
opens the chat scrolled to that message (checked in the web client on 21 Dec 2026).
Anyone in the chat can open it. For a thread reply it opens the chat at the thread
root (a note goes to stderr). `msg get <position link>` reads the message back
through the Open API without a browser.

**auto** (default) tries the copy link and, when the browser route fails, prints a
position link with a note on stderr giving the reason. The usual cause is
"chat not found among N Messenger feed chats". Stdout is always just the link.

**Copy link** (`--method copy`):

Prints `https://applink.larksuite.com/client/message/link/open?token=...`, the same
URL the web client's "Copy link" produces. The public Open API has no way to build
it, so the CLI reads the message through the Open API (chat id, position, thread
id, thread position, root id) and creates the link from a background `browserctrl`
tab with the signed-in web Messenger session. Browser and workspace settings follow
the same flags, environment variables, and config as the link reader above. The tab
is never focused and is closed afterwards.

Chat messages and thread replies are supported. Limits: the message's chat must be
in the Messenger chat list (the list fills in lazily, so the resolver scrolls it for up
to about 20 s; otherwise pass `--internal-chat-id` with the numeric
Lark chat id); topic-style chats are not supported. Resolver failures now include the underlying
`browserctrl` error text. `--chat-id` only asserts the
expected chat. Creating a link is the only write; it sends nothing.

A link to a thread reply opens the thread in Lark: the root message with the replies
shown inline underneath. This is Lark's own behaviour, the same as the native Copy
link. Lark's jump target for such a link is the root's chat position, so
`msg get <url>` returns the thread root, not the reply; use `msg history` to read
the replies.

Internal request, for maintainers: `1150|messages.PutMessageLinkRequest` with
`{fromId, from, copiedId: [internalMessageId]}`. `from` is 1 (chat; fromId is the
numeric chat id) or 3 (thread reply; fromId is the numeric thread id, which equals
the numeric id of the thread root). Internal ids are found by pulling the message
by position (`43|messages.PullMessagesByPositionsRequest`, or
`8109|thread.PullThreadMessagesByPositionsRequest` for thread replies) and matching
its create time against the Open API value.

### Batch Fetch Messages

```bash
lark msg get om_a,om_b,om_c
```

`msg get` includes the same reaction and thread context as `msg history`; add
`--format text` for the compact, human-readable view.

Fetch full content for a comma-separated list of message IDs.

### Download Resources

```bash
lark msg resource --message-id om_xxx --file-key img_v3_xxx --output ./image.png
lark msg resource --message-id om_xxx --file-key file_v2_xxx --output ./doc.pdf
lark msg resource --message-id om_xxx --file-key file_v3_xxx --output ./video.mp4   # video / audio files
```

Flags: `--message-id`, `--file-key`, `--output` (all required). `--type` is inferred from the `file-key` prefix (`img_*` → image, `file_*` → file). Files covers PDFs, docs, video (mp4/mov), and audio (opus). Pass `--type image|file` only if you need to override the inferred type.

Limitations (Lark API):
- Max 100MB per download (error code 234037 if exceeded)
- Emoji resources can't be downloaded
- Resources from card, merged, or forwarded messages are not supported

## Group Chat Management

All `lark chat` subcommands use the user token by default — override with `--as bot`.

### DM Lookup

```bash
lark chat dm alice@example.com                       # by email
lark chat dm "Francis Goh"                            # by name (fuzzy)
lark chat dm ou_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx      # passes through
```

Returns the user's `open_id`, name, and a ready-to-use `lark msg send --to <open_id>` command. Lark auto-creates the P2P chat on first message — to read DM history afterward, capture the `chat_id` from the send response and use `lark msg history --chat-id <oc_id>`.

> ⚠️ **P2P discovery is bounded.** `lark chat dm` returns an **empty `chat_id`** unless the DM appears in the recent-activity scan that backs `list-dms`. For an **inactive / old** DM it will say `"No prior DM found"` even though history exists. Search for a distinctive phrase and retry `lark dm` — see [Resolving a DM missed by automatic discovery](#resolving-a-dm-missed-by-automatic-discovery) below.

### Resolving a DM missed by automatic discovery

`lark dm` checks the local cache, then a bounded message-search scan. A missing
result means that scan did not discover the chat; it does not prove there is no
DM history.

1. Search a distinctive phrase from the conversation:
   `lark msg search "phrase" --limit 20`.
2. Search caches up to 12 distinct P2P chats after verifying their actual
   members. Retry `lark dm "Name" --last 20` to read the discovered chat.
3. If you already know the chat ID, use
   `lark msg history --chat-id oc_xxx --sort desc --limit 20`.

Search sender and chat filters are applied client-side. A sender or display-name
match alone is not enough to attribute a DM; membership verification prevents
replies going to the wrong person. Failed verification leaves the cache unchanged.

Sending a message also returns a chat ID, but notifies the recipient and requires
outbound approval. Do not send merely to discover a chat for a read-only request.

Inspect mappings with `lark chat dm-cache`; use `--verify` to check and prune them.

### Unified DM Read/Reply
```bash
lark dm "Francis Goh" --last 20
lark dm "Francis Goh" --reply "Can you share logs?" --compact
lark dm "Francis Goh" --reply "test" --dry-run-reply        # preview, don't send
```

Single command workflow for DM:
- resolves person (open_id/email/exact name/fuzzy name)
- reads recent DM history (default `--last 20`)
- optionally sends `--reply` first, then returns updated history
- `--compact` returns parsed plain-text transcript optimized for agent consumption
- `--dry-run-reply` resolves the recipient and previews the reply target without sending

If automatic discovery misses a DM, follow the search-and-retry workflow above.
`--reply` sends a real message; it is not a read-only discovery option.

### Enumerate Recent DMs

```bash
lark chat list-dms                # last ~50 distinct DMs by recent activity
lark chat list-dms --limit 200    # scan deeper
```

Output: `{ count, dms: [{ chat_id, counterpart, last_message_at, last_sender_id }] }`.

Workaround for a Lark API limitation: `/im/v1/chats` only returns group chats, so P2P chats are not listed anywhere directly. This command scans recent messages across all visible chats and dedupes by `chat_id` where `is_p2p_chat=true`. Result count depends on how active your DMs are in the scanned window, so bump `--limit` if you expect more than a few. For a missed DM, see [Resolving a DM missed by automatic discovery](#resolving-a-dm-missed-by-automatic-discovery).

### Search Chats

```bash
lark chat search "project" --limit 10
lark chat search "团队"            # supports internationalized names + pinyin / fuzzy match
```

Output: `chats[] { chat_id, name, description, owner_id, external, chat_status }`, `count`, `query`.

For listing direct messages, use `chat list-dms` (above) — `chat search` is geared toward group chats and requires a non-empty query in practice.

### Get Chat Details / Members

```bash
lark chat get <chat-id>
lark chat members <chat-id> --limit 100
```

### Create a Chat

```bash
lark chat create --name "Launch Room"                                 # empty chat
lark chat create --name "Launch Room" --description "Go-to-market" \
  --members alice@example.com,bob@example.com
lark chat create --name "1:1 w/ Francis" --to "Francis Goh"           # 1:1 shortcut
```

Flags:
- `--name` (required)
- `--description`
- `--members`: Comma-separated IDs, emails, or names
- `--to`: Shortcut for a single person (open_id, email, or name) — resolved before creation

Notes:
- Bot identity is required by the Lark API for `create`.
- Members must have interacted with the bot at least once before they can be added. If they haven't, create the chat empty and share the join link with `lark chat link <chat-id>`.
- A group of exactly the signed-in user, one colleague and the bot gets a group picture: see below. `lark draft` does the same when approval makes such a group.

### Group picture for a private group of three

The colleague's profile picture on the left, the signed-in user's on the right, a gentle yin-yang S between them; initials for someone without one.

```bash
lark chat picture oc_xxx                        # dry run: what would happen
lark chat picture oc_xxx --preview /tmp/a.png   # draw it to a file, change nothing
lark chat picture oc_xxx --apply                # --force replaces a picture someone set
lark chat picture oc_xxx --image a.png --apply  # a picture you made, e.g. a cartoon of the two
lark chat picture --all [--apply]               # every such group the bot is in
```

Lark posts "<bot> updated the group photo." in a chat whose picture changes (a new group made with its picture gets no
such change), so treat `--apply` as something colleagues see. A picture someone set is left alone. If the picture cannot
be made, the group is still made without it and stderr says why.

### Delete a Chat

```bash
lark chat delete <chat-id>                # default --as bot (chats created via the CLI are bot-owned)
lark chat delete <chat-id> --as user      # for chats you personally own
```

Disbands (deletes) a group chat. Owner privileges required. Irreversible.

### Update a Chat

```bash
lark chat update <chat-id> --name "New Name" --description "New Desc"
```

### Manage Members

```bash
lark chat member add <chat-id> --members carol@example.com,dave@example.com
lark chat member remove <chat-id> --members ou_xxx
```

### Pin / Unpin Messages

```bash
lark chat pin <chat-id> --message-id om_xxx
lark chat pins <chat-id>
lark chat unpin <chat-id> --message-id om_xxx
```

### Share Link

```bash
lark chat link <chat-id>
```

Returns a shareable join link for the chat.

## Mentioning people

In a group or thread, tag everyone the message asks something of or is addressed to. A typed name
or a plain `@Name` looks right but notifies nobody. In a one-to-one chat no tag is needed.

```bash
lark msg send --as bot --to oc_xxx --parent-id om_xxx --dry-run \
  --text "Hi @{ou_aaa} and @{person@company.com}, could you check this?"
```

1. Write `@{ou_xxx}`, `@{person@company.com}` or `@{Display Name}` in `--text` (`msg send` and
   `msg edit`). Prefer the open_id: take it from the sender or `mentions` of the thread you are
   replying to. Emails and names are looked up first, and one that matches nobody, or several
   people, fails before anything is sent.
2. Tag only the people who need to act or know. Mention others by name without a tag.
3. In a draft shown for approval, write each tag as `@Full Name`, so the approver sees who will
   be notified.
4. Run `--dry-run` and check that `message.mentions` lists every person.
5. After sending, read the message back and check its `mentions` has the same people.

## Tips

- Use `\n` for line breaks and `\t` for indentation in `--text`
- To tag people, see [Mentioning people](#mentioning-people)
- Use `{{image}}` in text to place images in order
- Chat IDs start with `oc_`; thread IDs start with `thread_` or `omt_`; message IDs start with `om_`
- The CLI auto-detects recipient type; override with `--to-type` if needed
- `msg search` requires user token and the `im:message:search` scope — group chat membership determines what's visible
- `--as user` is the default for `msg send` and all `chat` commands since it bypasses bot availability restrictions

## Message Types

- `text` — Plain text
- `post` — Rich text post (default)
- `image`
- `file`
- `audio`
- `media` — Video/media
- `sticker`
- `interactive` — Card
- `share_chat`
- `share_user`

## Reading Thread Replies

If a message has a `thread_id`, it's part of a thread (or is the root):

```bash
lark msg history --chat-id omt_xxxxxxxxxxxxxxxx --type thread
```

Thread messages have `is_reply: true` for replies (root has `is_reply: false`).

## Output Format

The default output is `pretty`. Use the global `--format` flag for `json`,
`ndjson`, `table`, `csv`, or agent-readable `text` where supported.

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
- `SCOPE_ERROR` — Missing messages permissions
- `VALIDATION_ERROR` — Missing required fields
- `API_ERROR` — Lark API issue (e.g., bot not in group, missing permissions)
- `AMBIGUOUS_RECIPIENT` — `--to "Name"` matched several people; the error carries a `candidates` array (name, email, department, open_id)
- `RECIPIENT_NOT_FOUND` — no person matches the `--to` name or email (near-miss `candidates` are included when available)
- `FILE_TOO_LARGE` — a `--file` exceeds 30 MiB, or an `--image` exceeds 10 MiB. Nothing was uploaded; use `lark doc upload` and send the link

## Required Permissions

This skill requires the `messages` scope group:

```bash
lark auth login --add --scopes messages
```

To check current permissions:
```bash
lark auth status
```

Additional requirements:

**For reading messages:**
- Bot must be in the group chat (bot mode)
- Group chat reads require "Read all messages in associated group chat"
- Private chat reads require `im:message:readonly`

**For sending messages:**
- Requires `im:message` or `im:message:send_as_bot`
- Bot must be in group chats before sending

**For reactions:**
- List requires `im:message.reactions:read`
- Add/remove requires `im:message.reactions:write_only`

**For search:**
- Requires user token with `im:message:search`

**For group chat management:**
- Create/update/member/pin require `im:chat` (or `im:chat:readonly` for read-only ops)

## Notes

- Default identity is **user** for `msg send` and all `chat` commands (bypasses bot restrictions)
- Messages are sorted by creation time ascending by default in `msg history`
- Time filters don't apply to thread container type
- Replies with `--parent-id` always create a thread
- An update on something already posted belongs in its thread. `msg send --dry-run` and `draft add` to a group without `--parent-id` warn with up to 3 threads the same sender started there in the last 7 days
- Forwarded/merged messages carry original sender attribution visually, but are sent by the forwarder
