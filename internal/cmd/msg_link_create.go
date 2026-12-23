package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/yjwong/lark-cli/internal/api"
	"github.com/yjwong/lark-cli/internal/output"
)

// messageLinkPlan is the data the in-page script needs to turn a public message
// into Lark's internal ids. Positions and millisecond timestamps come from the
// Open API; the script uses them to find the internal chat and message ids and
// verifies each match by creation time before creating the link.
type messageLinkPlan struct {
	Thread       bool   `json:"thread"`
	Position     int64  `json:"position"`     // chat position of the anchor (the message, or the thread root)
	AnchorMs     string `json:"anchorMs"`     // create time of the anchor in ms
	ThreadPos    int64  `json:"threadPos"`    // position inside the thread (thread replies only)
	MessageMs    string `json:"messageMs"`    // create time of the target message in ms
	InternalChat string `json:"internalChat"` // optional internal chat id override
	HintChat     string `json:"hintChat"`     // internal chat id remembered from an earlier run; tried first, then the feed
}

type messageLinkReader interface {
	BatchGetMessages([]string) ([]api.Message, error)
}

func parsePosition(label, value string) (int64, error) {
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("message has no usable %s (%q)", label, value)
	}
	return n, nil
}

func fetchOneMessage(client messageLinkReader, id string) (*api.Message, error) {
	messages, err := client.BatchGetMessages([]string{id})
	if err != nil {
		return nil, err
	}
	if len(messages) != 1 {
		return nil, fmt.Errorf("message %s was not returned by the API", id)
	}
	return &messages[0], nil
}

// planMessageLink reads the message (and the thread root for thread replies)
// through the Open API. expectedChat, when set, must match the message's chat.
func planMessageLink(client messageLinkReader, messageID, expectedChat string) (*messageLinkPlan, *api.Message, error) {
	m, err := fetchOneMessage(client, messageID)
	if err != nil {
		return nil, nil, err
	}
	if m.Deleted {
		return nil, nil, fmt.Errorf("message %s was recalled", messageID)
	}
	if expectedChat != "" && m.ChatID != "" && m.ChatID != expectedChat {
		return nil, nil, fmt.Errorf("message belongs to chat %s, not %s", m.ChatID, expectedChat)
	}
	if m.CreateTime == "" {
		return nil, nil, fmt.Errorf("message has no create time")
	}
	plan := &messageLinkPlan{MessageMs: m.CreateTime}
	if m.ThreadID != "" && m.ThreadMessagePosition != "" && m.ThreadMessagePosition != "-1" {
		if plan.ThreadPos, err = parsePosition("thread position", m.ThreadMessagePosition); err != nil || plan.ThreadPos < 0 {
			return nil, nil, fmt.Errorf("message has no usable thread position (%q)", m.ThreadMessagePosition)
		}
		rootID := m.RootID
		if rootID == "" {
			return nil, nil, fmt.Errorf("thread reply has no root message id")
		}
		root, err := fetchOneMessage(client, rootID)
		if err != nil {
			return nil, nil, err
		}
		if plan.Position, err = parsePosition("root position", root.MessagePosition); err != nil || plan.Position <= 0 {
			return nil, nil, fmt.Errorf("thread root has no usable chat position (%q)", root.MessagePosition)
		}
		plan.Thread, plan.AnchorMs = true, root.CreateTime
		return plan, m, nil
	}
	if plan.Position, err = parsePosition("chat position", m.MessagePosition); err != nil || plan.Position <= 0 {
		return nil, nil, fmt.Errorf("message has no usable chat position (%q); topic-style chats are not supported", m.MessagePosition)
	}
	plan.AnchorMs = m.CreateTime
	return plan, m, nil
}

// createMessageLinkScript returns the in-page program. Internal request shape,
// taken from the web client's Copy link action:
//
//	1150 PutMessageLinkRequest {fromId, from, copiedId: [messageId]}
//	from 1 = CHAT (fromId = chat id), 3 = MESSAGE_THREAD (fromId = thread id)
//
// Internal ids are numeric strings. The chat id is found among the feed chats (scrolling the list to load more
// while they are missing, since it fills in lazily) by
// pulling the message at its known position and matching its create time.
func createMessageLinkScript(origin string, plan messageLinkPlan) string {
	input, _ := json.Marshal(plan)
	return `(async()=>{` + messengerGuardJS(origin) + `const P=` + string(input) + `;
const call=(c,p)=>LarkAPI.transport.callServerApi(c,p);
const feed=()=>[...new Set([...document.querySelectorAll("[data-feed-id]")].map(e=>e.getAttribute("data-feed-id")))];
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
const scroller=()=>{let s=document.querySelector("[data-feed-id]");while(s&&!(s.scrollHeight>s.clientHeight+20&&/auto|scroll/.test(getComputedStyle(s).overflowY)))s=s.parentElement;return s;};
const tried=new Set();let chatId,anchor,idle=0;
const deadline=Date.now()+20000;
while(!chatId&&Date.now()<deadline){
const fresh=(P.internalChat?[P.internalChat]:[...(P.hintChat?[P.hintChat]:[]),...feed()]).filter(c=>!tried.has(c));
for(const c of fresh){tried.add(c);try{const r=await call("43|messages.PullMessagesByPositionsRequest|messages.PullMessagesByPositionsResponse",{chatId:c,positions:[P.position]});const m=r.data?.messages?.[String(P.position)];if(m&&m.createTimeMs===P.anchorMs){chatId=c;anchor=m;break;}}catch(e){}}
if(chatId||P.internalChat)break;
if(fresh.length||!tried.size)idle=0;else if(++idle>=8)break;
const s=scroller();if(s)s.scrollTop+=s.clientHeight;
await sleep(300);}
if(!chatId)throw Error("chat not found among "+tried.size+" Messenger feed chats (not loaded in the chat list); pass --internal-chat-id");
let from=1,fromId=chatId,copied=anchor.id;
if(P.thread){const r=await call("8109|thread.PullThreadMessagesByPositionsRequest|thread.PullThreadMessagesByPositionsResponse",{threadId:anchor.id,positions:[P.threadPos]});const m=r.data?.messages?.[String(P.threadPos)];if(!m||m.createTimeMs!==P.messageMs)throw Error("thread message not found");from=3;fromId=anchor.id;copied=m.id;}
else if(anchor.createTimeMs!==P.messageMs)throw Error("message mismatch");
const r=await call("1150|messages.PutMessageLinkRequest|messages.PutMessageLinkResponse",{fromId:fromId,from:from,copiedId:[copied]});
return JSON.stringify({url:r.data?.tokenUrl,chatId:chatId});})()`
}

func validMessageLinkURL(raw string) (string, error) {
	u, err := larkMessageURL(raw)
	if err != nil {
		return "", fmt.Errorf("Lark returned an unexpected link")
	}
	return u.Scheme + "://" + u.Host + u.Path + "?token=" + url.QueryEscape(u.Query().Get("token")), nil
}

// createMessageLink creates a copy link. openChatID (oc_..., may be empty) keys the remembered internal chat id,
// and a new link for a chat message is cached, so reading it back needs no browser.
func createMessageLink(ctx context.Context, plan messageLinkPlan, openChatID string) (string, error) {
	if plan.InternalChat == "" && openChatID != "" {
		plan.HintChat = loadLinkState().Chats[openChatID]
	}
	// A chat whose internal id is known needs no Messenger tab: two direct requests to Lark's web gateway.
	b, err := createLinkViaGateway(ctx, plan)
	if err != nil {
		traceLink("gateway route failed (%v); using a Messenger tab", err)
		b, err = evalInMessengerTab(ctx, func(origin string) string { return createMessageLinkScript(origin, plan) })
	}
	if err != nil {
		return "", err
	}
	var response struct {
		URL    string `json:"url"`
		ChatID string `json:"chatId"`
	}
	if json.Unmarshal(b, &response) != nil || response.URL == "" {
		return "", fmt.Errorf("Lark did not return a message link")
	}
	link, err := validMessageLinkURL(response.URL)
	if err != nil {
		return "", err
	}
	if response.ChatID != "" {
		u, _ := larkMessageURL(link)
		updateLinkState(func(s *linkState) {
			if openChatID != "" {
				s.Chats[openChatID] = response.ChatID
			}
			if !plan.Thread && u != nil {
				s.Tokens[u.Query().Get("token")] = linkTokenEntry{ChatID: response.ChatID, Position: strconv.FormatInt(plan.Position, 10), CreateMs: plan.MessageMs, At: time.Now()}
			}
		})
	}
	return link, nil
}

// positionMessageLink builds the applink that opens a chat at a message's
// position. Lark's client handles /client/chat/open with openChatId and
// position (it maps the open chat id to the internal one itself), so this link
// needs only Open API data: no browser session, and it works for any chat the
// reader belongs to. A thread reply's link opens the chat at the thread root.
func positionMessageLink(chatID string, position int64) (string, error) {
	if !strings.HasPrefix(chatID, "oc_") {
		return "", fmt.Errorf("message has no open chat id (got %q)", chatID)
	}
	if position <= 0 {
		return "", fmt.Errorf("message has no usable chat position")
	}
	q := url.Values{}
	q.Set("openChatId", chatID)
	q.Set("position", strconv.FormatInt(position, 10))
	return "https://applink.larksuite.com/client/chat/open?" + q.Encode(), nil
}

// positionLinkTarget recognises a position link (see positionMessageLink) so
// it can be read back through the Open API without a browser.
func positionLinkTarget(raw string) (messageLinkTarget, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Path != "/client/chat/open" || u.Query().Get("chatId") != "" || !strings.HasPrefix(u.Query().Get("openChatId"), "oc_") {
		return messageLinkTarget{}, false
	}
	t, err := messageTargetFromJump(raw)
	if err != nil {
		return messageLinkTarget{}, false
	}
	return t, true
}

var msgLinkChatID, msgLinkInternalChatID, msgLinkMethod string

var msgLinkCmd = &cobra.Command{
	Use:   "link <message-id>",
	Short: "Create a shareable link for a message (same as Copy link in the web client)",
	Long: `Create a shareable applink for a message.

Methods (--method):
  copy      The token link the web client's "Copy link" produces
            (applink.larksuite.com/client/message/link/open?token=...). Lark has
            no public API for this, so it is created from a background tab
            using the signed-in Lark web session, and the message's chat must
            appear in the Messenger chat list (recent chats).
  position  A chat link at the message's position
            (applink.larksuite.com/client/chat/open?openChatId=oc_...&position=N),
            built from the Open API alone: no browser, any chat you can read.
            Lark opens the chat scrolled to that message. For a thread reply it
            opens the chat at the thread root.
  auto      copy, falling back to position (with a note on stderr) when the
            browser route fails. Default.

A copy link to a thread reply opens the thread (root plus replies inline), as
Lark's own Copy link does; "lark msg get" on such a link returns the thread
root. "lark msg get" reads both kinds of link back; position links need no browser.

Examples:
  lark msg link om_xxx
  lark msg link om_xxx --method position
  lark msg link om_xxx --chat-id oc_yyy --browser dia --workspace-url https://team.larksuite.com
  lark msg get "$(lark msg link om_xxx)" --format text`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		id := strings.TrimSpace(args[0])
		if !strings.HasPrefix(id, "om_") {
			output.Fatalf("VALIDATION_ERROR", "message ID must start with om_")
		}
		if msgLinkChatID != "" && !strings.HasPrefix(msgLinkChatID, "oc_") {
			output.Fatalf("VALIDATION_ERROR", "--chat-id must start with oc_")
		}
		switch msgLinkMethod {
		case "auto", "copy", "position":
		default:
			output.Fatalf("VALIDATION_ERROR", "--method must be auto, copy or position")
		}
		plan, m, err := planMessageLink(api.NewClient(), id, msgLinkChatID)
		if err != nil {
			output.Fatal("API_ERROR", err)
			return
		}
		position := func() string {
			link, err := positionMessageLink(m.ChatID, plan.Position)
			if err != nil {
				output.Fatal("LINK_CREATION_ERROR", err)
			}
			if plan.Thread {
				fmt.Fprintln(os.Stderr, "lark: note: position links open the chat at the thread root, not the reply")
			}
			return link
		}
		if msgLinkMethod == "position" {
			fmt.Println(position())
			return
		}
		plan.InternalChat = msgLinkInternalChatID
		link, err := createMessageLink(cmd.Context(), *plan, m.ChatID)
		if err != nil {
			if msgLinkMethod == "copy" {
				output.Fatal("LINK_CREATION_ERROR", fmt.Errorf("%w (--method position builds a link without the browser)", err))
				return
			}
			fmt.Fprintf(os.Stderr, "lark: copy link unavailable (%v); using a position link\n", err)
			link = position()
		}
		fmt.Println(link)
	},
}

func init() {
	msgLinkCmd.Flags().StringVar(&msgLinkChatID, "chat-id", "", "Expected chat (oc_...); fails if the message belongs to another chat")
	msgLinkCmd.Flags().StringVar(&msgLinkMethod, "method", "auto", "Link kind: auto (copy, else position), copy (browser Copy-link token) or position (no browser)")
	msgLinkCmd.Flags().StringVar(&msgLinkInternalChatID, "internal-chat-id", "", "Numeric Lark chat id to use when the chat is not in the Messenger feed")
	msgCmd.AddCommand(msgLinkCmd)
}
