package cmd

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/yjwong/lark-cli/internal/api"
	"github.com/yjwong/lark-cli/internal/config"
	"github.com/yjwong/lark-cli/internal/output"
)

// blockTypePage is the document itself: its text is the title.
const blockTypePage = 1

// maxCommentCandidates caps the paragraphs listed when --at is ambiguous.
const maxCommentCandidates = 20

var docCommentCmd = &cobra.Command{
	Use:   "comment",
	Short: "Add a comment to a document, or reply to one",
	Long: `Add a comment to a document, or reply to one. Mentioned people are notified.

To read comments use 'lark doc comments <doc>'.`,
}

const docCommentTextHelp = `Text is plain (no bold or italic); \n starts a new line. Mention people with
@{ou_xxx}, @{person@company.com} or @{Display Name}, as in 'lark msg send'. One
that cannot be resolved, or matches several people, stops the command before
anything is posted.

Posts as the app bot by default; --as user posts as you. The document is read
with the same identity, so a dry run also proves it has access.`

var docCommentAddCmd = &cobra.Command{
	Use:   "add <document_id>",
	Short: "Comment on a paragraph or on the whole document",
	Long: `Comment on one paragraph (--block or --at), or on the whole document (neither).

--at takes text from the paragraph (any case, spacing ignored). It must match
exactly one block; otherwise the command lists the candidates and stops.

` + docCommentTextHelp + `

URLs become links.

Examples:
  lark doc comment add ABC123xyz --at "Move streaming first" --text "@{Priya Nair}, agreed." --dry-run
  lark doc comment add ABC123xyz --block doxlgXYZ --text "See https://example.com/report"
  lark doc comment add 'https://xxx.larksuite.com/wiki/ABC123xyz' --text "Looks good overall"`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		blockID, _ := cmd.Flags().GetString("block")
		at, _ := cmd.Flags().GetString("at")
		// An empty value (say, an unset shell variable) must not silently turn
		// a paragraph comment into a whole-document one.
		for name, value := range map[string]string{"block": blockID, "at": at} {
			if cmd.Flags().Changed(name) && strings.TrimSpace(value) == "" {
				output.Fatalf("VALIDATION_ERROR", "--%s is empty; leave it out to comment on the whole document", name)
			}
		}

		post := prepareCommentPost(cmd, args[0], false)
		result := post.report
		result.Anchor = "whole_document"
		if blockID != "" || at != "" {
			blocks, err := post.client.GetDocumentBlocksAs(post.asUser, post.documentID)
			if err != nil {
				output.Fatal("API_ERROR", err)
			}
			block, err := findCommentBlock(blocks, blockID, at)
			if err != nil {
				fatalCommentTarget(err)
			}
			result.Anchor, result.Paragraph = "paragraph", block
			blockID = block.BlockID
		}
		if post.dryRun {
			output.JSON(result)
			return
		}
		var err error
		result.CommentID, result.ReplyID, err = post.client.AddDocumentComment(post.asUser, post.documentID, blockID, post.elements)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}
		result.Success = true
		output.JSON(result)
	},
}

var docCommentReplyCmd = &cobra.Command{
	Use:   "reply <document_id> <comment_id>",
	Short: "Reply in an existing comment thread",
	Long: `Reply in an existing comment thread. Get comment IDs from 'lark doc comments'.

Lark takes no replies on whole-document or resolved comments.

` + docCommentTextHelp + `

Links to Lark documents become links. Lark rejects other URLs in replies as
links, so those are posted as text.

Examples:
  lark doc comment reply ABC123xyz 7000000000000001007 --text "Done, thanks @{priya@company.com}" --dry-run
  lark doc comment reply ABC123xyz 7000000000000001007 --text "Done" --as user`,
	Args: cobra.ExactArgs(2),
	Run: func(cmd *cobra.Command, args []string) {
		commentID := args[1]
		post := prepareCommentPost(cmd, args[0], true)
		result := post.report
		comments, err := post.client.GetDocumentCommentsAs(post.asUser, post.documentID, "docx")
		if err != nil {
			output.Fatal("API_ERROR", err)
		}
		comment, err := findReplyTarget(comments, commentID)
		if err != nil {
			fatalCommentTarget(err)
		}
		thread := convertCommentsToOutput(post.documentID, []api.DocumentComment{*comment})
		result.CommentID, result.Thread = commentID, &thread.Comments[0]
		if post.dryRun {
			applyCommentNames(&thread, newNameResolver(post.client))
			output.JSON(result)
			return
		}
		result.ReplyID, err = post.client.ReplyDocumentComment(post.asUser, post.documentID, commentID, post.elements)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}
		result.Success, result.Thread = true, nil
		output.JSON(result)
	},
}

// commentBlock is the paragraph a comment is anchored to.
type commentBlock struct {
	BlockID   string `json:"block_id"`
	BlockType int    `json:"block_type"`
	Text      string `json:"text,omitempty"`
}

// commentReport is printed by both commands: what would be posted (dry run) or
// what was.
type commentReport struct {
	DryRun     bool                       `json:"dry_run,omitempty"`
	Success    bool                       `json:"success,omitempty"`
	DocumentID string                     `json:"document_id"`
	Title      string                     `json:"title"`
	Identity   sendIdentity               `json:"identity"`
	Anchor     string                     `json:"anchor,omitempty"` // paragraph, whole_document
	Paragraph  *commentBlock              `json:"paragraph,omitempty"`
	CommentID  string                     `json:"comment_id,omitempty"`
	ReplyID    string                     `json:"reply_id,omitempty"`
	Thread     *api.OutputDocumentComment `json:"thread,omitempty"`
	Mentions   []resolvedMention          `json:"mentions,omitempty"`
	Content    []api.CommentElement       `json:"content"`
	Warnings   []string                   `json:"warnings,omitempty"`
}

// commentPost is a checked comment, ready to be posted.
type commentPost struct {
	client     *api.Client
	asUser     bool
	dryRun     bool
	documentID string
	elements   []api.CommentElement
	report     commentReport
}

// prepareCommentPost does what add and reply share: read the flags, open the
// document and turn the text into elements. It exits on any problem.
func prepareCommentPost(cmd *cobra.Command, docArg string, reply bool) commentPost {
	text, _ := cmd.Flags().GetString("text")
	as, _ := cmd.Flags().GetString("as")
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	if as != "bot" && as != "user" {
		output.Fatalf("VALIDATION_ERROR", "--as must be 'bot' or 'user'")
	}
	text = unescapeString(text)
	if strings.TrimSpace(text) == "" {
		output.Fatalf("VALIDATION_ERROR", "--text is required")
	}

	client := api.NewClient()
	post := commentPost{client: client, asUser: as == "user", dryRun: dryRun}
	documentID, _, err := resolveDocArgAs(client, post.asUser, docArg)
	if err != nil {
		output.Fatal("INVALID_ARGUMENT", err)
	}
	doc, err := client.GetDocumentAs(post.asUser, documentID)
	if err != nil {
		output.Fatal("API_ERROR", fmt.Errorf("cannot open the document as the %s: %w", as, err))
	}
	if doc == nil {
		output.Fatalf("NOT_FOUND", "document %s not found", documentID)
	}

	dir := newAPIRecipientDirectory(client, config.GetAppID())
	text, mentions, err := resolveMentions(dir, text)
	if err != nil {
		fatalRecipientError(err)
	}
	elements, err := buildCommentElements(text, reply)
	if err != nil {
		output.Fatal("VALIDATION_ERROR", err)
	}

	post.documentID, post.elements = documentID, elements
	post.report = commentReport{
		DryRun: dryRun, DocumentID: documentID, Title: doc.Title,
		Identity: sendIdentity{As: as}, Mentions: mentions, Content: elements,
	}
	if dryRun {
		post.report.describePeople(dir, client.GetBotName)
	}
	return post
}

// describePeople fills in the names a dry run shows: the poster, and people
// mentioned by open_id. A failed lookup is a warning, not a stop.
func (r *commentReport) describePeople(dir recipientDirectory, botName func() (string, error)) {
	if r.Identity.As == "user" {
		if u, err := dir.CurrentUser(); err == nil && u != nil {
			r.Identity.Name, r.Identity.Email, r.Identity.OpenID = u.Name, u.Email, u.OpenID
		} else {
			r.Warnings = append(r.Warnings, fmt.Sprintf("could not read the signed-in user: %v", err))
		}
	} else {
		r.Identity.AppID = dir.AppID()
		name, err := botName()
		if err != nil {
			r.Warnings = append(r.Warnings, fmt.Sprintf("could not read the bot's name: %v", err))
		}
		r.Identity.Name = name
	}
	for i := range r.Mentions {
		m := &r.Mentions[i]
		if m.Name != "" {
			continue
		}
		if u, err := dir.User(m.OpenID); err == nil && u != nil && u.Name != "" {
			m.Name = u.Name
			if m.Email == "" {
				m.Email = u.Email
			}
		} else {
			r.Warnings = append(r.Warnings, fmt.Sprintf("could not look up who %s is", m.OpenID))
		}
	}
}

// commentURL finds a URL, stopping at whitespace, quotes and full-width
// punctuation; trimURL then drops sentence punctuation from its end.
var commentURL = regexp.MustCompile("https?://[^\\s<>\"`，。；：！？、（）「」《》]+")

// trimURL drops trailing punctuation that belongs to the sentence, keeping a
// closing bracket whose opening one is in the URL.
func trimURL(u string) string {
	for u != "" {
		last := u[len(u)-1]
		switch {
		case strings.IndexByte(".,;:!?'*", last) >= 0,
			last == ')' && strings.Count(u, ")") > strings.Count(u, "("),
			last == ']' && strings.Count(u, "]") > strings.Count(u, "["):
			u = u[:len(u)-1]
		default:
			return u
		}
	}
	return u
}

var (
	larkHost    = regexp.MustCompile(`(^|\.)(larksuite\.com|feishu\.cn|larkoffice\.com)$`)
	larkDocPath = regexp.MustCompile(`^/(docx|docs|wiki|sheets|base)/[A-Za-z0-9]+`)
)

// isLarkDocURL reports whether a reply may carry the URL as a link.
func isLarkDocURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && larkHost.MatchString(u.Hostname()) && larkDocPath.MatchString(u.Path)
}

// buildCommentElements splits text, whose mentions are already open_ids, into
// text, mention and link elements. In a reply, only Lark document URLs become
// links.
func buildCommentElements(text string, reply bool) ([]api.CommentElement, error) {
	var elements []api.CommentElement
	addText := func(s string) {
		if s == "" {
			return
		}
		if n := len(elements); n > 0 && elements[n-1].Type == api.CommentText {
			elements[n-1].Value += s
			return
		}
		elements = append(elements, api.CommentElement{Type: api.CommentText, Value: s})
	}
	addProse := func(s string) {
		last := 0
		for _, span := range commentURL.FindAllStringIndex(s, -1) {
			link := trimURL(s[span[0]:span[1]])
			if u, err := url.Parse(link); err != nil || u.Host == "" || (reply && !isLarkDocURL(link)) {
				continue
			}
			addText(s[last:span[0]])
			elements = append(elements, api.CommentElement{Type: api.CommentLink, Value: link})
			last = span[0] + len(link)
		}
		addText(s[last:])
	}

	spans, tokens := mentionTokens(text)
	last := 0
	for i, span := range spans {
		if !strings.HasPrefix(tokens[i], "ou_") {
			return nil, fmt.Errorf("mention @{%s}: a comment can only mention a person, by open_id (ou_...), email or name", tokens[i])
		}
		addProse(text[last:span[0]])
		elements = append(elements, api.CommentElement{Type: api.CommentMention, Value: tokens[i]})
		last = span[1]
	}
	addProse(text[last:])

	runes := 0
	for _, e := range elements {
		if e.Type == api.CommentText {
			runes += utf8.RuneCountInString(e.Value)
		}
	}
	if runes > api.MaxCommentRunes {
		return nil, fmt.Errorf("--text is %d characters; Lark allows %d in one comment", runes, api.MaxCommentRunes)
	}
	if reply && len(elements) > api.MaxCommentReplyElements {
		return nil, fmt.Errorf("--text has %d parts (text, mentions, links); Lark allows %d in one reply", len(elements), api.MaxCommentReplyElements)
	}
	return elements, nil
}

// commentTargetError is a paragraph or comment that cannot be commented on.
type commentTargetError struct {
	Code       string
	Message    string
	Matches    int
	Candidates []commentBlock
}

func (e *commentTargetError) Error() string { return e.Message }

func fatalCommentTarget(err error) {
	te, ok := err.(*commentTargetError)
	if !ok {
		output.Fatal("API_ERROR", err)
	}
	if len(te.Candidates) > 0 {
		output.FatalWithDetails(te.Code, te.Message, map[string]interface{}{"matches": te.Matches, "candidates": te.Candidates})
	}
	output.Fatalf(te.Code, "%s", te.Message)
}

func foldSpace(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// findCommentBlock returns the block with this ID or, when blockID is empty,
// the only block whose text contains at.
func findCommentBlock(blocks []api.DocumentBlock, blockID, at string) (*commentBlock, error) {
	want := foldSpace(at)
	var matches []commentBlock
	for _, b := range blocksInDocOrder(blocks) {
		if b.BlockType == blockTypePage {
			continue // the title cannot be commented on as a paragraph
		}
		text := extractBlockText(b)
		if blockID != "" {
			if b.BlockID == blockID {
				return &commentBlock{b.BlockID, b.BlockType, text}, nil
			}
			continue
		}
		if strings.Contains(foldSpace(text), want) {
			matches = append(matches, commentBlock{b.BlockID, b.BlockType, text})
		}
	}
	switch {
	case blockID != "":
		return nil, &commentTargetError{Code: "NOT_FOUND", Message: fmt.Sprintf("the document has no paragraph with block ID %s; see `lark doc find`", blockID)}
	case len(matches) == 0:
		return nil, &commentTargetError{Code: "NOT_FOUND", Message: fmt.Sprintf("no paragraph contains %q (it must be within one paragraph; the title and embedded sheets are not searched)", at)}
	case len(matches) == 1:
		return &matches[0], nil
	}
	n := len(matches)
	if n > maxCommentCandidates {
		matches = matches[:maxCommentCandidates]
	}
	for i := range matches {
		matches[i].Text = previewRunes(matches[i].Text, 120)
	}
	return nil, &commentTargetError{
		Code:       "AMBIGUOUS_PARAGRAPH",
		Message:    fmt.Sprintf("%d paragraphs contain %q; use longer text, or --block with one of the candidates", n, at),
		Matches:    n,
		Candidates: matches,
	}
}

func previewRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}

// findReplyTarget returns the comment, or an error when it is missing or is of
// a kind Lark takes no replies on.
func findReplyTarget(comments []api.DocumentComment, commentID string) (*api.DocumentComment, error) {
	for i := range comments {
		c := &comments[i]
		if c.CommentID != commentID {
			continue
		}
		if c.IsWhole {
			return nil, &commentTargetError{Code: "REPLY_NOT_ALLOWED", Message: fmt.Sprintf("comment %s is on the whole document, and Lark takes no replies on those; add a new comment with `lark doc comment add`", commentID)}
		}
		if c.IsSolved {
			return nil, &commentTargetError{Code: "REPLY_NOT_ALLOWED", Message: fmt.Sprintf("comment %s is resolved, and Lark takes no replies on those; reopen it, or add a new comment", commentID)}
		}
		return c, nil
	}
	return nil, &commentTargetError{Code: "NOT_FOUND", Message: fmt.Sprintf("the document has no comment %s; see `lark doc comments`", commentID)}
}

func init() {
	docCmd.AddCommand(docCommentCmd)
	docCommentCmd.AddCommand(docCommentAddCmd, docCommentReplyCmd)
	for _, c := range []*cobra.Command{docCommentAddCmd, docCommentReplyCmd} {
		c.Flags().String("text", "", "Comment text; mention people as @{ou_xxx}, @{email} or @{Display Name} (required)")
		c.Flags().String("as", "bot", "Post as 'bot' (default) or 'user'")
		c.Flags().Bool("dry-run", false, "Show the document, target, people and identity without posting")
		_ = c.MarkFlagRequired("text")
	}
	docCommentAddCmd.Flags().String("block", "", "Block ID of the paragraph to comment on")
	docCommentAddCmd.Flags().String("at", "", "Text in the paragraph to comment on; must match exactly one")
	docCommentAddCmd.MarkFlagsMutuallyExclusive("block", "at")
}
