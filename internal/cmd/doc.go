package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/yjwong/lark-cli/internal/api"
	"github.com/yjwong/lark-cli/internal/output"
)

var docCmd = &cobra.Command{
	Use:     "doc",
	Aliases: []string{"docs"},
	Short:   "Document commands",
	Long:    "Query and retrieve Lark document content",
	PersistentPreRun: func(cmd *cobra.Command, args []string) {
		if as := cmd.Flags().Lookup("as"); as != nil && as.Value.String() == "bot" {
			return // the bot has its own permissions; no user sign-in is needed
		}
		validateScopeGroup("documents")
	},
}

// --- doc get ---

var docGetCmd = &cobra.Command{
	Use:   "get <document_id>",
	Short: "Get document content as markdown",
	Long: `Retrieve the content of a Lark document as markdown.

The document_id is the token from the document URL.
For example, if the URL is https://xxx.larksuite.com/docx/ABC123xyz
then the document_id is ABC123xyz.

A full Lark URL (docx or wiki) may be passed instead of the token.
Embedded sheets are appended as markdown tables (use --no-embeds to skip).

Examples:
  lark doc get ABC123xyz
  lark doc get https://xxx.larksuite.com/docx/ABC123xyz --no-embeds`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		client := api.NewClient()
		documentID, _, err := resolveDocArg(client, args[0])
		if err != nil {
			output.Fatal("INVALID_ARGUMENT", err)
		}
		noEmbeds, _ := cmd.Flags().GetBool("no-embeds")

		// Get document metadata for title
		doc, err := client.GetDocument(documentID)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		// Get document content as markdown
		content, err := client.GetDocumentContent(documentID)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		if !noEmbeds {
			if blocks, err := client.GetDocumentBlocks(documentID); err == nil {
				content += embeddedSheetsMarkdown(client, blocks)
			} else {
				content += fmt.Sprintf("\n<!-- embedded sheets not loaded: %v -->\n", err)
			}
		}

		var title string
		if doc != nil {
			title = doc.Title
		}

		result := api.OutputDocumentContent{
			DocumentID: documentID,
			Title:      title,
			Content:    content,
		}

		output.JSON(result)
	},
}

// --- doc blocks ---

var docBlocksCmd = &cobra.Command{
	Use:   "blocks <document_id>",
	Short: "Get document block structure",
	Long: `Retrieve the full block structure of a Lark document.

Returns the document as a tree of blocks, useful for
programmatic manipulation of document content.

The document_id is the token from the document URL.

Examples:
  lark doc blocks ABC123xyz`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		client := api.NewClient()
		documentID, _, err := resolveDocArg(client, args[0])
		if err != nil {
			output.Fatal("INVALID_ARGUMENT", err)
		}

		// Get document metadata for title
		doc, err := client.GetDocument(documentID)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		// Get all blocks
		blocks, err := client.GetDocumentBlocks(documentID)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		var title string
		if doc != nil {
			title = doc.Title
		}

		result := api.OutputDocumentBlocks{
			DocumentID: documentID,
			Title:      title,
			BlockCount: len(blocks),
			Blocks:     blocks,
		}

		output.JSON(result)
	},
}

// --- doc list ---

var docListCmd = &cobra.Command{
	Use:   "list [folder_token]",
	Short: "List items in a Lark Drive folder",
	Long: `List items in a Lark Drive folder. If no folder_token is provided,
lists items in the root of the user's cloud space.

Item types include: doc, docx, sheet, bitable, mindnote, file, folder, shortcut

Examples:
  lark doc list                    # List root folder
  lark doc list fldbcRho46N6...    # List specific folder`,
	Args: cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		var folderToken string
		if len(args) > 0 {
			folderToken = args[0]
		}

		client := api.NewClient()

		var allItems []api.FolderItem
		var pageToken string
		for {
			items, hasMore, nextToken, err := client.ListFolderItems(folderToken, 200, pageToken)
			if err != nil {
				output.Fatal("API_ERROR", err)
			}
			allItems = append(allItems, items...)
			if !hasMore {
				break
			}
			pageToken = nextToken
		}

		outputItems := make([]api.OutputFolderItem, len(allItems))
		for i, item := range allItems {
			outputItems[i] = api.OutputFolderItem{
				Token:        item.Token,
				Name:         item.Name,
				Type:         item.Type,
				ParentToken:  item.ParentToken,
				URL:          item.URL,
				ShortcutInfo: item.ShortcutInfo,
				CreatedTime:  formatUnixTimestamp(parseUnixStr(item.CreatedTime)),
				ModifiedTime: formatUnixTimestamp(parseUnixStr(item.ModifiedTime)),
				OwnerID:      item.OwnerID,
			}
		}

		result := api.OutputFolderItemsList{
			FolderToken: folderToken,
			Items:       outputItems,
			Count:       len(outputItems),
		}

		output.JSON(result)
	},
}

// --- doc wiki ---

var docWikiCmd = &cobra.Command{
	Use:   "wiki <node_token>",
	Short: "Resolve wiki node to document token",
	Long: `Resolve a wiki node token to get the underlying document information.

The node_token is from the wiki URL.
For example, if the URL is https://xxx.larksuite.com/wiki/ABC123xyz
then the node_token is ABC123xyz.

This returns the obj_token (document ID) which can be used with 'doc get'.

Examples:
  lark doc wiki X8Tawq431ifOYSklP2tlamKsgNh`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		nodeToken := args[0]

		client := api.NewClient()

		node, err := client.GetWikiNode(nodeToken)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		result := api.OutputWikiNode{
			NodeToken: node.NodeToken,
			ObjToken:  node.ObjToken,
			ObjType:   node.ObjType,
			Title:     node.Title,
			SpaceID:   node.SpaceID,
			NodeType:  node.NodeType,
			HasChild:  node.HasChild,
		}

		output.JSON(result)
	},
}

// --- doc wiki-children ---

var docWikiChildrenCmd = &cobra.Command{
	Use:   "wiki-children <node_token>",
	Short: "List child nodes of a wiki node",
	Long: `List the immediate child nodes of a wiki node.

The node_token is from the wiki URL.
For example, if the URL is https://xxx.larksuite.com/wiki/ABC123xyz
then the node_token is ABC123xyz.

This first resolves the node to get the space_id, then fetches its children.

Examples:
  lark doc wiki-children RBCmwZEqhili9ZkKS5fl1Ov2gKc`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		nodeToken := args[0]

		client := api.NewClient()

		// First resolve the node to get space_id
		node, err := client.GetWikiNode(nodeToken)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		// Then get children
		children, err := client.GetWikiNodeChildren(node.SpaceID, nodeToken)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		outputChildren := make([]api.OutputWikiNode, len(children))
		for i, child := range children {
			outputChildren[i] = api.OutputWikiNode{
				NodeToken: child.NodeToken,
				ObjToken:  child.ObjToken,
				ObjType:   child.ObjType,
				Title:     child.Title,
				SpaceID:   child.SpaceID,
				NodeType:  child.NodeType,
				HasChild:  child.HasChild,
			}
		}

		result := api.OutputWikiChildren{
			ParentNodeToken: nodeToken,
			SpaceID:         node.SpaceID,
			Children:        outputChildren,
			Count:           len(outputChildren),
		}

		output.JSON(result)
	},
}

// --- doc comments ---

var docCommentsCmd = &cobra.Command{
	Use:   "comments <document_id>",
	Short: "Get document comments",
	Long: `Retrieve all comments from a Lark document.

Returns comments and their replies, including user IDs, timestamps,
quoted text, and comment status (solved/unsolved).

The document_id is the token from the document URL.
For example, if the URL is https://xxx.larksuite.com/docx/ABC123xyz
then the document_id is ABC123xyz.

A full Lark URL may be passed. If it carries a comment_id and neither --id nor
--around is given, it behaves like --around <comment_id>.

User IDs are resolved to display names (user_name). Each comment includes the
anchor block_id, its document-order block_index, and sheet_token when the
comment is anchored on an embedded sheet (the quoted text is in that sheet;
see 'doc get' or 'sheet read').

Examples:
  lark doc comments ABC123xyz
  lark doc comments ABC123xyz --sort doc
  lark doc comments ABC123xyz --id 7711910090546089733
  lark doc comments ABC123xyz --around 7711910090546089733 --context 3
  lark doc comments 'https://xxx.larksuite.com/docx/ABC123xyz?comment_id=771...'`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		client := api.NewClient()
		documentID, urlCommentID, err := resolveDocArg(client, args[0])
		if err != nil {
			output.Fatal("INVALID_ARGUMENT", err)
		}
		sortMode, _ := cmd.Flags().GetString("sort")
		onlyID, _ := cmd.Flags().GetString("id")
		around, _ := cmd.Flags().GetString("around")
		ctxN, _ := cmd.Flags().GetInt("context")
		if onlyID == "" && around == "" && urlCommentID != "" {
			around = urlCommentID
		}
		if sortMode != "" && sortMode != "doc" {
			output.Fatal("INVALID_ARGUMENT", fmt.Errorf("--sort must be \"doc\""))
		}

		comments, err := client.GetDocumentComments(documentID, "docx")
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		result := convertCommentsToOutput(documentID, comments)

		// Anchors (best effort: failure leaves comments unanchored).
		blocks, berr := client.GetDocumentBlocks(documentID)
		if berr != nil {
			fmt.Fprintf(os.Stderr, "warning: could not load blocks for comment anchors: %v\n", berr)
		}
		annotateCommentAnchors(&result, blocks)

		// Names.
		resolver := newNameResolver(client)
		applyCommentNames(&result, resolver)

		if sortMode == "doc" || around != "" {
			sortCommentsDocOrder(result.Comments)
		}
		if onlyID != "" || around != "" {
			result.Comments = selectComments(result.Comments, onlyID, around, ctxN)
			if len(result.Comments) == 0 {
				output.Fatal("NOT_FOUND", fmt.Errorf("comment %s not found in document", firstNonEmpty(onlyID, around)))
			}
			result.Count = len(result.Comments)
		}

		output.JSON(result)
	},
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// annotateCommentAnchors fills block_id/block_index/sheet_token from the
// comment_ids carried by blocks.
func annotateCommentAnchors(res *api.OutputDocumentComments, blocks []api.DocumentBlock) {
	type anchor struct {
		blockID, sheet string
		idx            int
	}
	anchors := map[string]anchor{}
	for i, b := range blocksInDocOrder(blocks) {
		for _, cid := range b.CommentIDs {
			if _, ok := anchors[cid]; ok {
				continue
			}
			a := anchor{blockID: b.BlockID, idx: i}
			if b.BlockType == blockTypeSheet && b.Sheet != nil {
				a.sheet = b.Sheet.Token
			}
			anchors[cid] = a
		}
	}
	for i := range res.Comments {
		if a, ok := anchors[res.Comments[i].CommentID]; ok {
			idx := a.idx
			res.Comments[i].BlockID = a.blockID
			res.Comments[i].BlockIndex = &idx
			res.Comments[i].SheetToken = a.sheet
		}
	}
}

func applyCommentNames(res *api.OutputDocumentComments, r *nameResolver) {
	for i := range res.Comments {
		c := &res.Comments[i]
		c.UserName = r.resolve(c.UserID)
		for j := range c.Replies {
			c.Replies[j].UserName = r.resolve(c.Replies[j].UserID)
		}
	}
}

// sortCommentsDocOrder sorts by anchor block index; unanchored comments go
// last. The sort is stable so API order is kept within one block.
func sortCommentsDocOrder(cs []api.OutputDocumentComment) {
	key := func(c api.OutputDocumentComment) int {
		if c.BlockIndex == nil {
			return int(^uint(0) >> 1)
		}
		return *c.BlockIndex
	}
	sort.SliceStable(cs, func(i, j int) bool { return key(cs[i]) < key(cs[j]) })
}

// selectComments narrows an (already ordered) list to one comment, or to a
// window of n comments either side of the target, marking the target.
func selectComments(cs []api.OutputDocumentComment, onlyID, around string, n int) []api.OutputDocumentComment {
	id := firstNonEmpty(onlyID, around)
	pos := -1
	for i := range cs {
		if cs[i].CommentID == id {
			pos = i
			break
		}
	}
	if pos < 0 {
		return nil
	}
	cs[pos].Target = true
	if onlyID != "" {
		return []api.OutputDocumentComment{cs[pos]}
	}
	if n < 0 {
		n = 0
	}
	lo, hi := pos-n, pos+n+1
	if lo < 0 {
		lo = 0
	}
	if hi > len(cs) {
		hi = len(cs)
	}
	return cs[lo:hi]
}

// convertCommentsToOutput converts API comments to CLI output format
func convertCommentsToOutput(fileToken string, comments []api.DocumentComment) api.OutputDocumentComments {
	outputComments := make([]api.OutputDocumentComment, len(comments))

	for i, c := range comments {
		// Convert replies
		replies := make([]api.OutputCommentReply, len(c.ReplyList.Replies))
		for j, r := range c.ReplyList.Replies {
			// Extract text from reply elements
			var text string
			for _, elem := range r.Content.Elements {
				switch elem.Type {
				case "text_run":
					if elem.TextRun != nil {
						text += elem.TextRun.Text
					}
				case "docs_link":
					if elem.DocsLink != nil {
						text += elem.DocsLink.URL
					}
				case "person":
					if elem.Person != nil {
						text += "@" + elem.Person.UserID
					}
				}
			}

			replies[j] = api.OutputCommentReply{
				ReplyID:    r.ReplyID,
				UserID:     r.UserID,
				CreateTime: formatUnixTimestamp(r.CreateTime),
				Text:       text,
			}
		}

		outputComments[i] = api.OutputDocumentComment{
			CommentID:  c.CommentID,
			UserID:     c.UserID,
			CreateTime: formatUnixTimestamp(c.CreateTime),
			IsSolved:   c.IsSolved,
			IsWhole:    c.IsWhole,
			Quote:      c.Quote,
			Replies:    replies,
		}
	}

	return api.OutputDocumentComments{
		FileToken: fileToken,
		Comments:  outputComments,
		Count:     len(outputComments),
	}
}

// formatUnixTimestamp converts a unix timestamp to RFC3339 format
func formatUnixTimestamp(ts int64) string {
	if ts == 0 {
		return ""
	}
	return time.Unix(ts, 0).Format(time.RFC3339)
}

// parseUnixStr parses a unix timestamp string to int64
func parseUnixStr(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

// --- doc wiki-search ---

// objTypeToString converts wiki obj_type int to human-readable string
func objTypeToString(objType int) string {
	switch objType {
	case 1:
		return "doc"
	case 2:
		return "sheet"
	case 3:
		return "bitable"
	case 4:
		return "mindnote"
	case 5:
		return "file"
	case 6:
		return "slide"
	case 7:
		return "wiki"
	case 8:
		return "docx"
	case 9:
		return "folder"
	case 10:
		return "catalog"
	default:
		return fmt.Sprintf("unknown(%d)", objType)
	}
}

var docWikiSearchCmd = &cobra.Command{
	Use:   "wiki-search <query>",
	Short: "Search wiki nodes by keyword",
	Long: `Search for wiki nodes by keyword. Returns wiki nodes the user has permission to view.

Optionally filter by wiki space or search within a specific node's children.

Examples:
  lark doc wiki-search "meeting notes"
  lark doc wiki-search "PRD" --space-id 7344964278161604639`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		query := args[0]
		spaceID, _ := cmd.Flags().GetString("space-id")
		nodeID, _ := cmd.Flags().GetString("node-id")

		// Validate: node-id requires space-id
		if nodeID != "" && spaceID == "" {
			output.Fatal("VALIDATION_ERROR", fmt.Errorf("--node-id requires --space-id"))
		}

		client := api.NewClient()

		results, err := client.SearchWikiNodes(query, spaceID, nodeID)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		outputItems := make([]api.OutputWikiSearchItem, len(results))
		for i, item := range results {
			outputItems[i] = api.OutputWikiSearchItem{
				NodeID:   item.NodeID,
				ObjToken: item.ObjToken,
				ObjType:  objTypeToString(item.ObjType),
				Title:    item.Title,
				URL:      item.URL,
				SpaceID:  item.SpaceID,
			}
		}

		result := api.OutputWikiSearchResult{
			Query:   query,
			SpaceID: spaceID,
			Results: outputItems,
			Count:   len(outputItems),
		}

		output.JSON(result)
	},
}

// --- doc search ---

var docSearchCmd = &cobra.Command{
	Use:   "search <query>",
	Short: "Search documents by keyword",
	Long: `Search for documents by keyword. Optionally filter by owner, chat, or document type.

The search returns documents from your Drive that match the query.
Maximum 200 results can be returned.

Document types: doc, sheet, slide, bitable, mindnote, file

Examples:
  lark doc search "project plan"
  lark doc search "budget" --type sheet
  lark doc search "meeting notes" --type doc --type sheet`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		query := args[0]
		ownerIDs, _ := cmd.Flags().GetStringSlice("owner")
		chatIDs, _ := cmd.Flags().GetStringSlice("chat")
		docTypes, _ := cmd.Flags().GetStringSlice("type")

		client := api.NewClient()

		results, total, err := client.SearchDocuments(query, ownerIDs, chatIDs, docTypes)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		outputItems := make([]api.OutputDocSearchItem, len(results))
		for i, item := range results {
			outputItems[i] = api.OutputDocSearchItem{
				Token:   item.DocsToken,
				Type:    item.DocsType,
				Title:   item.Title,
				OwnerID: item.OwnerID,
			}
		}

		result := api.OutputDocSearchResult{
			Query:   query,
			Results: outputItems,
			Total:   total,
			Count:   len(outputItems),
		}

		output.JSON(result)
	},
}

// --- doc image ---

var docImageCmd = &cobra.Command{
	Use:   "image <image_token>",
	Short: "Download a document image",
	Long: `Download an image from a Lark document.

The image_token is obtained from the 'doc blocks' command output
for image blocks (block_type 27).

The --doc flag is required to specify which document the image belongs to.
This is needed for authentication with the Lark API.

By default, outputs the binary image data to stdout.
Use -o/--output to save to a file instead.

Examples:
  lark doc image K1TQbpmDuokIq3xq1WVl9J7ygkc --doc ABC123xyz > image.png
  lark doc image K1TQbpmDuokIq3xq1WVl9J7ygkc --doc ABC123xyz -o image.png`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		imageToken := args[0]
		outputFile, _ := cmd.Flags().GetString("output")
		documentID, _ := cmd.Flags().GetString("doc")

		if documentID == "" {
			output.Fatal("MISSING_ARG", fmt.Errorf("--doc flag is required to specify the document ID"))
		}

		client := api.NewClient()

		// Download the image
		reader, contentType, err := client.DownloadMedia(imageToken, documentID)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}
		defer reader.Close()

		// Determine output destination
		var writer io.Writer
		if outputFile != "" {
			file, err := os.Create(outputFile)
			if err != nil {
				output.Fatal("FILE_ERROR", err)
			}
			defer file.Close()
			writer = file
		} else {
			writer = os.Stdout
		}

		// Copy image data
		_, err = io.Copy(writer, reader)
		if err != nil {
			output.Fatal("IO_ERROR", err)
		}

		// If writing to file, print success message to stderr
		if outputFile != "" {
			os.Stderr.WriteString("Downloaded image (" + contentType + ") to " + outputFile + "\n")
		}
	},
}

// --- doc image-insert ---

var docImageInsertCmd = &cobra.Command{
	Use:   "image-insert <document_id> <local_image_path>",
	Short: "Insert a local image into a document",
	Long: `Insert a local image file as an inline image block in a Lark document.

This creates an image block (block_type 27), uploads the local file bound
to that block via the Lark media API, and binds the resulting file_token
to the block so the image renders.

By default the image is appended to the end of the document root. Use
--after to insert it right after an existing block, or --index / --block-id
to target a specific position/parent explicitly.

Examples:
  lark doc image-insert ABC123xyz /tmp/screenshot.png
  lark doc image-insert ABC123xyz /tmp/screenshot.png --after Z9kLqRstBlockId
  lark doc image-insert ABC123xyz /tmp/screenshot.png --index 0 --width 800 --height 600`,
	Args: cobra.ExactArgs(2),
	Run: func(cmd *cobra.Command, args []string) {
		documentID := args[0]
		imagePath := args[1]

		blockID, _ := cmd.Flags().GetString("block-id")
		index, _ := cmd.Flags().GetInt("index")
		afterBlockID, _ := cmd.Flags().GetString("after")
		width, _ := cmd.Flags().GetInt("width")
		height, _ := cmd.Flags().GetInt("height")

		if afterBlockID != "" && cmd.Flags().Changed("index") {
			output.Fatal("VALIDATION_ERROR", fmt.Errorf("--after and --index are mutually exclusive"))
		}

		if _, err := os.Stat(imagePath); err != nil {
			output.Fatal("FILE_ERROR", fmt.Errorf("cannot read local image %q: %w", imagePath, err))
		}

		if blockID == "" {
			blockID = documentID
		}
		if !cmd.Flags().Changed("index") {
			index = -1
		}

		client := api.NewClient()

		// If --after is set, resolve the target block's parent and index,
		// same convention as `doc append --after`.
		if afterBlockID != "" {
			allBlocks, err := client.GetDocumentBlocks(documentID)
			if err != nil {
				output.Fatal("API_ERROR", err)
			}

			found := false
			for _, b := range allBlocks {
				if b.Children == nil {
					continue
				}
				for idx, childID := range b.Children {
					if childID == afterBlockID {
						blockID = b.BlockID
						index = idx + 1
						found = true
						break
					}
				}
				if found {
					break
				}
			}
			if !found {
				output.Fatal("NOT_FOUND", fmt.Errorf("block %s not found as a child of any block", afterBlockID))
			}
		}

		newBlockID, fileToken, err := client.InsertDocumentImage(documentID, blockID, imagePath, index, width, height)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		output.JSON(map[string]interface{}{
			"document_id": documentID,
			"block_id":    newBlockID,
			"file_token":  fileToken,
		})
	},
}

// --- doc download ---

var docDownloadCmd = &cobra.Command{
	Use:   "download <file_token>",
	Short: "Download a file from Lark Drive",
	Long: `Download a file from Lark Drive.

The file_token is obtained from 'doc list' or 'doc search' output.
Only files with type "file" can be downloaded (not docs, sheets, etc).

You must specify an output filename with -o/--output.

Examples:
  lark doc download FG3obxWuaoftXIx0CvxlQAabcef -o report.pdf
  lark doc download FG3obxWuaoftXIx0CvxlQAabcef -o ~/Downloads/report.pdf`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		fileToken := args[0]
		outputPath, _ := cmd.Flags().GetString("output")

		if outputPath == "" {
			output.Fatal("MISSING_ARG", fmt.Errorf("--output/-o flag is required"))
		}

		client := api.NewClient()

		// Download the file
		reader, contentType, err := client.DownloadDriveFile(fileToken)
		if err != nil {
			if strings.Contains(err.Error(), "HTTP 403") {
				explainDownload403(client, fileToken, err)
			}
			output.Fatal("API_ERROR", err)
		}
		defer reader.Close()

		// Create output file
		file, err := os.Create(outputPath)
		if err != nil {
			output.Fatal("FILE_ERROR", err)
		}
		defer file.Close()

		// Copy file data
		written, err := io.Copy(file, reader)
		if err != nil {
			output.Fatal("IO_ERROR", err)
		}

		// Output result as JSON
		result := struct {
			FileToken   string `json:"file_token"`
			Filename    string `json:"filename"`
			ContentType string `json:"content_type"`
			Size        int64  `json:"size"`
		}{
			FileToken:   fileToken,
			Filename:    outputPath,
			ContentType: contentType,
			Size:        written,
		}
		output.JSON(result)
	},
}

// --- doc create ---

var docCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a new document",
	Long: `Create a new Lark document.

Creates an empty document with the specified title.
Optionally specify a folder to create the document in.

Examples:
  lark doc create --title "My Document"
  lark doc create --title "Project Plan" --folder fldbcRho46N6...`,
	Run: func(cmd *cobra.Command, args []string) {
		title, _ := cmd.Flags().GetString("title")
		folderToken, _ := cmd.Flags().GetString("folder")

		if title == "" {
			output.Fatal("MISSING_ARG", fmt.Errorf("--title is required"))
		}

		client := api.NewClient()

		doc, err := client.CreateDocument(title, folderToken)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		result := api.OutputDocumentCreate{
			Success:    true,
			DocumentID: doc.DocumentID,
			RevisionID: doc.RevisionID,
			Title:      doc.Title,
		}

		output.JSON(result)
	},
}

// --- doc append ---

// maxAppendBatch is the most children the docx create-blocks endpoint
// accepts in one request.
const maxAppendBatch = 50

// createTableTree creates a table with its cell contents in one descendant
// request, so every cell holds exactly one paragraph (no blank first line) and
// tables are not limited to 9 rows.
func createTableTree(client *api.Client, documentID, parentID string, data MarkdownTableData, index int) ([]api.DocumentBlock, int, error) {
	cols := len(data.Headers)
	if cols == 0 {
		return nil, 0, nil
	}
	rawCell := func(r, c int) *api.TextBlock {
		if r == 0 {
			if c < len(data.HeaderCells) && data.HeaderCells[c] != nil {
				return data.HeaderCells[c]
			}
			return makeTextBlock(data.Headers[c])
		}
		if r-1 < len(data.RowCells) && c < len(data.RowCells[r-1]) && data.RowCells[r-1][c] != nil {
			return data.RowCells[r-1][c]
		}
		cells := strings.Split(data.Rows[r-1], "|")
		if c < len(cells) {
			return makeTextBlock(strings.TrimSpace(cells[c]))
		}
		return makeTextBlock("")
	}
	cellText := func(r, c int) *api.TextBlock { return nonEmptyCell(rawCell(r, c)) }

	rows := 1 + len(data.Rows)
	table := api.DocumentBlock{
		BlockID:   "tbl",
		BlockType: 31,
		Table: &api.TableBlock{
			Property: &api.TableProperty{
				RowSize:     rows,
				ColumnSize:  cols,
				ColumnWidth: calcColumnWidths(data.Headers, data.Rows),
				HeaderRow:   true,
			},
		},
	}
	descendants := []api.DocumentBlock{table}
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			cellID := fmt.Sprintf("c_%d_%d", r, c)
			textID := fmt.Sprintf("t_%d_%d", r, c)
			descendants[0].Children = append(descendants[0].Children, cellID)
			descendants = append(descendants,
				api.DocumentBlock{BlockID: cellID, BlockType: 32, TableCell: &api.TableCellBlock{}, Children: []string{textID}},
				api.DocumentBlock{BlockID: textID, BlockType: 2, Text: cellText(r, c)},
			)
		}
	}
	return client.CreateDocumentDescendants(documentID, parentID, []string{"tbl"}, descendants, index)
}

// nonEmptyCell returns tb, or a single-space paragraph when tb has no text.
// Lark rejects table cells whose paragraph has no text run or an empty one.
func nonEmptyCell(tb *api.TextBlock) *api.TextBlock {
	if tb != nil {
		for _, e := range tb.Elements {
			if e.TextRun != nil && e.TextRun.Content != "" {
				return tb
			}
		}
	}
	return makeTextBlock(" ")
}

// createAndFillTable creates one table at index, exiting on error.
func createAndFillTable(client *api.Client, documentID, blockID string, mdTable MarkdownTableData, index int) ([]api.DocumentBlock, int) {
	created, rev, err := createTableTree(client, documentID, blockID, mdTable, index)
	if err != nil {
		output.Fatal("API_ERROR", err)
	}
	return created, rev
}

// makeTextBlock creates a TextBlock with a single text run
func makeTextBlock(content string) *api.TextBlock {
	return &api.TextBlock{
		Elements: []api.TextElement{
			{
				TextRun: &api.TextRun{
					Content: content,
				},
			},
		},
	}
}

// makeLinkedTextBlock creates a TextBlock with a hyperlinked text run
func makeLinkedTextBlock(content, url string) *api.TextBlock {
	return &api.TextBlock{
		Elements: []api.TextElement{
			{
				TextRun: &api.TextRun{
					Content: content,
					TextElementStyle: &api.TextElementStyle{
						Link: &api.TextLink{URL: url},
					},
				},
			},
		},
	}
}

// blockTypeForHeadingLevel returns the block type number for a heading level
func blockTypeForHeadingLevel(level int) int {
	// Block types: heading1=3, heading2=4, ..., heading9=11
	return level + 2
}

// setHeadingField sets the appropriate heading field on a DocumentBlock based on level
func setHeadingField(block *api.DocumentBlock, level int, tb *api.TextBlock) {
	switch level {
	case 1:
		block.Heading1 = tb
	case 2:
		block.Heading2 = tb
	case 3:
		block.Heading3 = tb
	case 4:
		block.Heading4 = tb
	case 5:
		block.Heading5 = tb
	case 6:
		block.Heading6 = tb
	case 7:
		block.Heading7 = tb
	case 8:
		block.Heading8 = tb
	case 9:
		block.Heading9 = tb
	}
}

// BlockBuildOpts contains options for building document blocks
type BlockBuildOpts struct {
	TextContent    string
	HeadingContent string
	HeadingLevel   int
	CodeContent    string
	CodeLanguage   int
	BulletItems    []string
	OrderedItems   []string
	TodoContent    string
	AddDivider     bool
	QuoteContent   string
	LinkURL        string
}

// buildBlocks creates document blocks from the given options
func buildBlocks(opts BlockBuildOpts) []api.DocumentBlock {
	mkBlock := func(content string) *api.TextBlock {
		if opts.LinkURL != "" {
			return makeLinkedTextBlock(content, opts.LinkURL)
		}
		return makeTextBlock(content)
	}

	var blocks []api.DocumentBlock

	if opts.TextContent != "" {
		blocks = append(blocks, api.DocumentBlock{BlockType: 2, Text: mkBlock(opts.TextContent)})
	}

	if opts.HeadingContent != "" {
		level := opts.HeadingLevel
		if level < 1 || level > 9 {
			level = 1
		}
		block := api.DocumentBlock{BlockType: blockTypeForHeadingLevel(level)}
		setHeadingField(&block, level, mkBlock(opts.HeadingContent))
		blocks = append(blocks, block)
	}

	if opts.CodeContent != "" {
		tb := makeTextBlock(opts.CodeContent)
		tb.Style = &api.TextStyle{Language: opts.CodeLanguage}
		blocks = append(blocks, api.DocumentBlock{BlockType: 14, Code: tb})
	}

	for _, item := range opts.BulletItems {
		blocks = append(blocks, api.DocumentBlock{BlockType: 12, Bullet: mkBlock(item)})
	}

	for _, item := range opts.OrderedItems {
		blocks = append(blocks, api.DocumentBlock{BlockType: 13, Ordered: mkBlock(item)})
	}

	if opts.TodoContent != "" {
		blocks = append(blocks, api.DocumentBlock{BlockType: 17, TodoBlock: mkBlock(opts.TodoContent)})
	}

	if opts.AddDivider {
		blocks = append(blocks, api.DocumentBlock{BlockType: 22, Divider: &api.DividerBlock{}})
	}

	if opts.QuoteContent != "" {
		blocks = append(blocks, api.DocumentBlock{BlockType: 15, Quote: mkBlock(opts.QuoteContent)})
	}

	return blocks
}

// tablePageWidth is the usable width of a default-width Lark doc, in px.
const tablePageWidth = 800

// calcColumnWidths splits the page width across columns in proportion to
// their longest cell (clamped so short columns stay readable and long ones
// don't crowd out the rest). The total stays within the page so tables do not
// scroll horizontally.
func calcColumnWidths(headers []string, rows []string) []int {
	colSize := len(headers)
	if colSize == 0 {
		return nil
	}
	weight := make([]int, colSize)  // longest cell, in characters
	longest := make([]int, colSize) // longest unbreakable token, in characters
	measure := func(i int, cell string) {
		cell = strings.TrimSpace(cell)
		if l := utf8.RuneCountInString(cell); l > weight[i] {
			weight[i] = l
		}
		for _, tok := range strings.Fields(cell) {
			if l := utf8.RuneCountInString(tok); l > longest[i] {
				longest[i] = l
			}
		}
	}
	for i, h := range headers {
		measure(i, h)
	}
	for _, row := range rows {
		cells := strings.SplitN(row, "|", colSize+1)
		for i := 0; i < colSize && i < len(cells); i++ {
			measure(i, cells[i])
		}
	}
	// Each column gets at least enough room for its longest word, so
	// numbers like "US$662K" never wrap mid-token.
	const pxPerChar, padding, maxMin = 9, 24, 300
	minW := make([]int, colSize)
	minSum := 0
	for i := range minW {
		minW[i] = longest[i]*pxPerChar + padding
		if minW[i] < 80 {
			minW[i] = 80
		}
		if minW[i] > maxMin {
			minW[i] = maxMin
		}
		minSum += minW[i]
	}
	if minSum >= tablePageWidth {
		widths := make([]int, colSize)
		for i := range widths {
			widths[i] = minW[i] * tablePageWidth / minSum
		}
		return widths
	}
	// Share the remaining width in proportion to content length.
	total := 0
	for i := range weight {
		if weight[i] < 8 {
			weight[i] = 8
		} else if weight[i] > 60 {
			weight[i] = 60
		}
		total += weight[i]
	}
	spare := tablePageWidth - minSum
	widths := make([]int, colSize)
	for i, w := range weight {
		widths[i] = minW[i] + spare*w/total
	}
	return widths
}

// readBlocksFromStdin reads a JSON array of DocumentBlocks from stdin
func readBlocksFromStdin() ([]api.DocumentBlock, error) {
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		return nil, fmt.Errorf("failed to read stdin: %w", err)
	}
	var blocks []api.DocumentBlock
	if err := json.Unmarshal(data, &blocks); err != nil {
		return nil, fmt.Errorf("invalid block JSON: %w", err)
	}
	return blocks, nil
}

// readBlockFromStdin reads a single DocumentBlock JSON from stdin
func readBlockFromStdin() (api.DocumentBlock, error) {
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		return api.DocumentBlock{}, fmt.Errorf("failed to read stdin: %w", err)
	}
	var block api.DocumentBlock
	if err := json.Unmarshal(data, &block); err != nil {
		return api.DocumentBlock{}, fmt.Errorf("invalid block JSON: %w", err)
	}
	return block, nil
}

func getStringFlag(cmd *cobra.Command, name string) string {
	v, _ := cmd.Flags().GetString(name)
	return v
}

func getIntFlag(cmd *cobra.Command, name string) int {
	v, _ := cmd.Flags().GetInt(name)
	return v
}

func getBoolFlag(cmd *cobra.Command, name string) bool {
	v, _ := cmd.Flags().GetBool(name)
	return v
}

var docAppendCmd = &cobra.Command{
	Use:   "append <document_id>",
	Short: "Append blocks to a document",
	Long: `Append content blocks to a Lark document.

Supports appending various block types: text, headings, code, bullets,
ordered lists, todos, dividers, and raw JSON blocks.

The document_id is the token from the document URL.

Examples:
  lark doc append ABC123xyz --text "Hello from CLI"
  lark doc append ABC123xyz --heading "Section Title" --level 2
  lark doc append ABC123xyz --code "fmt.Println(\"hello\")" --language 49
  lark doc append ABC123xyz --bullet "First item" --bullet "Second item"
  lark doc append ABC123xyz --ordered "Step 1" --ordered "Step 2"
  lark doc append ABC123xyz --todo "Buy groceries"
  lark doc append ABC123xyz --divider
  echo '[{"block_type":2,"text":{"elements":[{"text_run":{"content":"raw"}}]}}]' | lark doc append ABC123xyz --json`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		documentID := args[0]
		blockID, _ := cmd.Flags().GetString("block-id")
		useJSON, _ := cmd.Flags().GetBool("json")
		index, _ := cmd.Flags().GetInt("index")
		afterBlockID, _ := cmd.Flags().GetString("after")

		// Validate: --after and --index are mutually exclusive
		if afterBlockID != "" && cmd.Flags().Changed("index") {
			output.Fatal("VALIDATION_ERROR", fmt.Errorf("--after and --index are mutually exclusive"))
		}

		if blockID == "" {
			blockID = documentID
		}

		// If --after is set, resolve the target block's parent and index
		if afterBlockID != "" {
			client := api.NewClient()
			allBlocks, err := client.GetDocumentBlocks(documentID)
			if err != nil {
				output.Fatal("API_ERROR", err)
			}

			found := false
			for _, b := range allBlocks {
				if b.Children == nil {
					continue
				}
				for idx, childID := range b.Children {
					if childID == afterBlockID {
						blockID = b.BlockID
						index = idx + 1
						found = true
						break
					}
				}
				if found {
					break
				}
			}
			if !found {
				output.Fatal("NOT_FOUND", fmt.Errorf("block %s not found as a child of any block", afterBlockID))
			}
		}

		useMarkdown, _ := cmd.Flags().GetBool("markdown")

		var blocks []api.DocumentBlock
		var markdownSeq []api.DocumentBlock
		var markdownTables []MarkdownTableData
		if useJSON {
			var err error
			blocks, err = readBlocksFromStdin()
			if err != nil {
				output.Fatal("PARSE_ERROR", err)
			}
		} else if useMarkdown {
			data, err := io.ReadAll(os.Stdin)
			if err != nil {
				output.Fatal("READ_ERROR", err)
			}
			// Keep the full sequence (table placeholders included) so blocks
			// and tables are created in document order below.
			markdownSeq = parseMarkdownToBlocks(data)
			markdownTables = pendingMarkdownTables
			pendingMarkdownTables = nil
		} else {
			bulletItems, _ := cmd.Flags().GetStringArray("bullet")
			orderedItems, _ := cmd.Flags().GetStringArray("ordered")
			blocks = buildBlocks(BlockBuildOpts{
				TextContent:    getStringFlag(cmd, "text"),
				HeadingContent: getStringFlag(cmd, "heading"),
				HeadingLevel:   getIntFlag(cmd, "level"),
				CodeContent:    getStringFlag(cmd, "code"),
				CodeLanguage:   getIntFlag(cmd, "language"),
				BulletItems:    bulletItems,
				OrderedItems:   orderedItems,
				TodoContent:    getStringFlag(cmd, "todo"),
				AddDivider:     getBoolFlag(cmd, "divider"),
				QuoteContent:   getStringFlag(cmd, "quote"),
				LinkURL:        getStringFlag(cmd, "link"),
			})
		}

		// Handle table creation separately: create table, then populate cells
		tableHeaders, _ := cmd.Flags().GetStringArray("table-header")
		tableRows, _ := cmd.Flags().GetStringArray("table-row")

		if len(blocks) == 0 && len(tableHeaders) == 0 && len(markdownSeq) == 0 {
			output.Fatal("MISSING_ARG", fmt.Errorf("at least one content flag is required (--text, --heading, --code, --bullet, --ordered, --todo, --divider, --quote, --table-header, --json, or --markdown)"))
		}

		client := api.NewClient()

		// Create non-table blocks first
		var allCreatedBlocks []api.DocumentBlock
		var revisionID int
		if len(blocks) > 0 {
			var err error
			allCreatedBlocks, revisionID, err = client.CreateDocumentBlocks(documentID, blockID, blocks, index)
			if err != nil {
				output.Fatal("API_ERROR", err)
			}
		}

		// Create table with its cell contents
		if len(tableHeaders) > 0 {
			createdTableBlocks, tableRevID := createAndFillTable(client, documentID, blockID,
				MarkdownTableData{Headers: tableHeaders, Rows: tableRows}, index)
			revisionID = tableRevID
			allCreatedBlocks = append(allCreatedBlocks, createdTableBlocks...)
		}

		// Create markdown content in document order: batches of regular
		// blocks (at most maxAppendBatch per request) interleaved with tables.
		if len(markdownSeq) > 0 {
			curIndex := index
			var batch []api.DocumentBlock
			flush := func() {
				for len(batch) > 0 {
					n := len(batch)
					if n > maxAppendBatch {
						n = maxAppendBatch
					}
					created, rev, err := client.CreateDocumentBlocks(documentID, blockID, batch[:n], curIndex)
					if err != nil {
						output.Fatal("API_ERROR", err)
					}
					revisionID = rev
					allCreatedBlocks = append(allCreatedBlocks, created...)
					if curIndex >= 0 {
						curIndex += n
					}
					batch = batch[n:]
				}
			}
			tableIdx := 0
			for _, b := range markdownSeq {
				if b.BlockType != 31 {
					batch = append(batch, b)
					continue
				}
				flush()
				if tableIdx >= len(markdownTables) {
					continue
				}
				created, rev := createAndFillTable(client, documentID, blockID, markdownTables[tableIdx], curIndex)
				tableIdx++
				revisionID = rev
				allCreatedBlocks = append(allCreatedBlocks, created...)
				if curIndex >= 0 {
					curIndex++
				}
			}
			flush()
		}

		output.JSON(api.OutputDocumentAppend{
			Success:            true,
			DocumentRevisionID: revisionID,
			Blocks:             allCreatedBlocks,
		})
	},
}

// --- doc upload ---

var docUploadCmd = &cobra.Command{
	Use:   "upload <file_path>",
	Short: "Upload a file to Lark Drive",
	Long: `Upload a local file to Lark Drive.

Files up to 20MB use the simple upload API. Larger files are automatically
chunked via Lark's multipart upload flow (prepare/upload_part/finish).

Optionally specify a folder to upload into using --folder.

Examples:
  lark doc upload report.pdf
  lark doc upload data.csv --folder fldbcRho46N6...`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		filePath := args[0]
		folderToken, _ := cmd.Flags().GetString("folder")

		// Verify file exists
		info, err := os.Stat(filePath)
		if err != nil {
			output.Fatal("FILE_ERROR", err)
		}

		client := api.NewClient()

		fileToken, err := client.UploadDriveFile(filePath, folderToken, "explorer")
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		result := api.OutputDriveUpload{
			FileToken: fileToken,
			FileName:  info.Name(),
			Size:      info.Size(),
		}

		output.JSON(result)
	},
}

// --- doc info ---

var docInfoCmd = &cobra.Command{
	Use:   "info <token>",
	Short: "Get file or folder metadata",
	Long: `Get metadata for a Lark Drive file or folder.

Returns title, owner, creation time, last modified time, and URL.
The --type flag specifies the document type (default: file).

Supported types: doc, docx, sheet, bitable, folder, file, mindnote, slides, wiki

Examples:
  lark doc info fldbcRho46N6... --type folder
  lark doc info Mbxmsn4eRha6... --type sheet`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		token := args[0]
		docType, _ := cmd.Flags().GetString("type")

		client := api.NewClient()

		if !cmd.Flags().Changed("type") {
			// Auto-detect: try common types in order
			for _, t := range []string{"docx", "sheet", "bitable", "folder", "file", "doc", "mindnote", "slides", "wiki"} {
				meta, err := client.GetDriveMeta(token, t)
				if err == nil {
					result := api.OutputDriveInfo{
						Token:            meta.DocToken,
						Type:             meta.DocType,
						Title:            meta.Title,
						OwnerID:          meta.OwnerID,
						CreateTime:       formatUnixTimestamp(parseUnixStr(meta.CreateTime)),
						LatestModifyUser: meta.LatestModifyUser,
						LatestModifyTime: formatUnixTimestamp(parseUnixStr(meta.LatestModifyTime)),
						URL:              meta.URL,
					}
					output.JSON(result)
					return
				}
			}
			output.Fatal("API_ERROR", fmt.Errorf("no metadata found for token %s (tried all types)", token))
			return
		}

		if docType == "" {
			docType = "file"
		}

		meta, err := client.GetDriveMeta(token, docType)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		result := api.OutputDriveInfo{
			Token:            meta.DocToken,
			Type:             meta.DocType,
			Title:            meta.Title,
			OwnerID:          meta.OwnerID,
			CreateTime:       formatUnixTimestamp(parseUnixStr(meta.CreateTime)),
			LatestModifyUser: meta.LatestModifyUser,
			LatestModifyTime: formatUnixTimestamp(parseUnixStr(meta.LatestModifyTime)),
			URL:              meta.URL,
		}
		output.JSON(result)
	},
}

// --- doc mkdir ---

var docMkdirCmd = &cobra.Command{
	Use:   "mkdir <name>",
	Short: "Create a new folder in Lark Drive",
	Long: `Create a new folder in Lark Drive.

By default creates in the root of your cloud space.
Use --folder to specify a parent folder.

Examples:
  lark doc mkdir "Project Files"
  lark doc mkdir "Reports" --folder fldbcRho46N6...`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		name := args[0]
		parentToken, _ := cmd.Flags().GetString("folder")

		client := api.NewClient()
		token, url, err := client.CreateFolder(name, parentToken)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		output.JSON(api.OutputCreateFolder{
			Token: token,
			Name:  name,
			URL:   url,
		})
	},
}

// --- doc delete ---

var docDeleteCmd = &cobra.Command{
	Use:   "delete <document_id> <block_id> [block_id...]",
	Short: "Delete blocks from a document",
	Long: `Delete one or more blocks from a Lark document.

The document_id is the token from the document URL.
Block IDs can be found using 'doc blocks'.

Examples:
  lark doc delete ABC123xyz doxlgXYZ123
  lark doc delete ABC123xyz doxlgXYZ123 doxlgABC456`,
	Args: cobra.MinimumNArgs(2),
	Run: func(cmd *cobra.Command, args []string) {
		documentID := args[0]
		blockIDs := args[1:]

		client := api.NewClient()

		revisionID, err := client.DeleteDocumentBlocks(documentID, blockIDs)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		result := api.OutputDocumentDelete{
			Success:            true,
			DocumentRevisionID: revisionID,
			DeletedBlockIDs:    blockIDs,
		}

		output.JSON(result)
	},
}

// --- doc update ---

var docUpdateCmd = &cobra.Command{
	Use:   "update <document_id> <block_id>",
	Short: "Update a block in a document",
	Long: `Update the content of a block in a Lark document.

Supports updating text, heading, code, bullet, ordered, and todo blocks.
The block type must match the existing block's type.

Block IDs can be found using 'doc blocks'.

Examples:
  lark doc update ABC123xyz doxlgXYZ123 --text "Updated content"
  lark doc update ABC123xyz doxlgXYZ123 --heading "New Title" --level 2
  lark doc update ABC123xyz doxlgXYZ123 --code "fmt.Println()" --language 22
  echo '{"block_type":2,"text":{"elements":[{"text_run":{"content":"raw"}}]}}' | lark doc update ABC123xyz doxlgXYZ123 --json`,
	Args: cobra.ExactArgs(2),
	Run: func(cmd *cobra.Command, args []string) {
		documentID := args[0]
		blockID := args[1]
		useJSON, _ := cmd.Flags().GetBool("json")

		var block api.DocumentBlock
		if useJSON {
			var err error
			block, err = readBlockFromStdin()
			if err != nil {
				output.Fatal("PARSE_ERROR", err)
			}
		} else {
			bulletContent := getStringFlag(cmd, "bullet")
			orderedContent := getStringFlag(cmd, "ordered")
			var bulletItems, orderedItems []string
			if bulletContent != "" {
				bulletItems = []string{bulletContent}
			}
			if orderedContent != "" {
				orderedItems = []string{orderedContent}
			}
			blocks := buildBlocks(BlockBuildOpts{
				TextContent:    getStringFlag(cmd, "text"),
				HeadingContent: getStringFlag(cmd, "heading"),
				HeadingLevel:   getIntFlag(cmd, "level"),
				CodeContent:    getStringFlag(cmd, "code"),
				CodeLanguage:   getIntFlag(cmd, "language"),
				BulletItems:    bulletItems,
				OrderedItems:   orderedItems,
				TodoContent:    getStringFlag(cmd, "todo"),
				LinkURL:        getStringFlag(cmd, "link"),
			})
			if len(blocks) == 0 {
				output.Fatal("MISSING_ARG", fmt.Errorf("at least one content flag is required (--text, --heading, --code, --bullet, --ordered, --todo, --quote, or --json)"))
			}
			block = blocks[0]
		}

		client := api.NewClient()
		revisionID, err := client.UpdateDocumentBlock(documentID, blockID, block)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}
		output.JSON(api.OutputDocumentUpdate{
			Success:            true,
			DocumentRevisionID: revisionID,
		})
	},
}

// --- doc trash ---

var docTrashCmd = &cobra.Command{
	Use:   "trash <file_token>",
	Short: "Move a file to trash in Lark Drive",
	Long: `Move a file or document to trash in Lark Drive.

The file_token is the document or file token.
Use --type to specify the document type (default: docx).

Supported types: doc, docx, sheet, bitable, folder, file, mindnote, slides

Examples:
  lark doc trash ABC123xyz
  lark doc trash ABC123xyz --type sheet
  lark doc trash fldbcRho46N6... --type folder`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		fileToken := args[0]
		docType, _ := cmd.Flags().GetString("type")

		client := api.NewClient()

		err := client.DeleteDriveFile(fileToken, docType)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		result := api.OutputDriveTrash{
			Success:   true,
			FileToken: fileToken,
			Type:      docType,
		}

		output.JSON(result)
	},
}

// --- doc rename ---

var docRenameCmd = &cobra.Command{
	Use:   "rename <file_token>",
	Short: "Rename a file or document in Lark Drive",
	Long: `Rename a file or native document in Lark Drive.

The file_token is the document or file token.
Use --type to specify the document type (default: docx).

Supported types: doc, docx, sheet, bitable, folder, file, mindnote, slides

Examples:
  lark doc rename ABC123xyz --title "New Document Title"
  lark doc rename Mbxmsn4eRha6... --type sheet --title "Updated Sheet Name"
  lark doc rename fldbcRho46N6... --type folder --title "Updated Folder Name"`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		fileToken := args[0]
		docType, _ := cmd.Flags().GetString("type")
		title, _ := cmd.Flags().GetString("title")
		if title == "" {
			output.Fatal("MISSING_ARG", fmt.Errorf("--title is required"))
		}

		client := api.NewClient()

		err := client.RenameDriveFile(fileToken, docType, title)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		result := api.OutputDriveRename{
			Success:   true,
			FileToken: fileToken,
			Type:      docType,
			Title:     title,
		}

		output.JSON(result)
	},
}

// --- doc find ---

// extractBlockText extracts the text content from a block's elements
func extractBlockText(block api.DocumentBlock) string {
	var textBlock *api.TextBlock
	switch {
	case block.Text != nil:
		textBlock = block.Text
	case block.Heading1 != nil:
		textBlock = block.Heading1
	case block.Heading2 != nil:
		textBlock = block.Heading2
	case block.Heading3 != nil:
		textBlock = block.Heading3
	case block.Heading4 != nil:
		textBlock = block.Heading4
	case block.Heading5 != nil:
		textBlock = block.Heading5
	case block.Heading6 != nil:
		textBlock = block.Heading6
	case block.Heading7 != nil:
		textBlock = block.Heading7
	case block.Heading8 != nil:
		textBlock = block.Heading8
	case block.Heading9 != nil:
		textBlock = block.Heading9
	case block.Bullet != nil:
		textBlock = block.Bullet
	case block.Ordered != nil:
		textBlock = block.Ordered
	case block.TodoBlock != nil:
		textBlock = block.TodoBlock
	case block.Code != nil:
		textBlock = block.Code
	case block.Quote != nil:
		textBlock = block.Quote
	case block.Callout != nil:
		textBlock = block.Callout
	case block.Page != nil:
		textBlock = block.Page
	}

	if textBlock == nil {
		return ""
	}

	var parts []string
	for _, elem := range textBlock.Elements {
		switch {
		case elem.TextRun != nil:
			parts = append(parts, elem.TextRun.Content)
		case elem.MentionDoc != nil:
			// Prefer the human title; fall back to the URL so a search for a
			// linked doc still has something to match on.
			if elem.MentionDoc.Title != "" {
				parts = append(parts, elem.MentionDoc.Title)
			} else if elem.MentionDoc.URL != "" {
				parts = append(parts, elem.MentionDoc.URL)
			}
		case elem.MentionUser != nil:
			if elem.MentionUser.UserID != "" {
				parts = append(parts, "@"+elem.MentionUser.UserID)
			}
		}
	}
	return strings.Join(parts, "")
}

var docFindCmd = &cobra.Command{
	Use:   "find <document_id> <query>",
	Short: "Search for blocks containing text",
	Long: `Search for blocks in a document that contain the given text.

Returns matching block IDs with their parent, index, type, and a content preview.
Useful for finding blocks before using doc replace or doc delete.

The search is case-insensitive.

Examples:
  lark doc find ABC123xyz "Section Title"
  lark doc find ABC123xyz "TODO" --type 17`,
	Args: cobra.ExactArgs(2),
	Run: func(cmd *cobra.Command, args []string) {
		query := args[1]
		filterType, _ := cmd.Flags().GetInt("type")
		noEmbeds, _ := cmd.Flags().GetBool("no-embeds")

		client := api.NewClient()
		documentID, _, err := resolveDocArg(client, args[0])
		if err != nil {
			output.Fatal("INVALID_ARGUMENT", err)
		}

		blocks, err := client.GetDocumentBlocks(documentID)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		// Build parent -> children index map
		childIndex := make(map[string]map[string]int) // parentID -> blockID -> index
		for _, block := range blocks {
			if block.Children == nil {
				continue
			}
			m := make(map[string]int)
			for idx, childID := range block.Children {
				m[childID] = idx
			}
			childIndex[block.BlockID] = m
		}

		queryLower := strings.ToLower(query)
		var matches []api.OutputFindMatch

		for _, block := range blocks {
			if filterType > 0 && block.BlockType != filterType {
				continue
			}

			if block.BlockType == blockTypeSheet && block.Sheet != nil && !noEmbeds {
				es, err := fetchEmbeddedSheet(client, block.Sheet.Token)
				if err != nil {
					fmt.Fprintf(os.Stderr, "warning: embedded sheet %s: %v\n", block.Sheet.Token, err)
					continue
				}
				for _, m := range es.find(queryLower) {
					m.BlockID = block.BlockID
					m.ParentID = block.ParentID
					m.Index = -1
					if mp, ok := childIndex[block.ParentID]; ok {
						if i, ok := mp[block.BlockID]; ok {
							m.Index = i
						}
					}
					matches = append(matches, m)
				}
				continue
			}

			text := extractBlockText(block)
			if text == "" {
				continue
			}

			if !strings.Contains(strings.ToLower(text), queryLower) {
				continue
			}

			// Truncate preview
			preview := text
			if len(preview) > 120 {
				preview = preview[:120] + "..."
			}

			// Find index within parent
			idx := -1
			if m, ok := childIndex[block.ParentID]; ok {
				if i, ok := m[block.BlockID]; ok {
					idx = i
				}
			}

			matches = append(matches, api.OutputFindMatch{
				BlockID:   block.BlockID,
				ParentID:  block.ParentID,
				Index:     idx,
				BlockType: block.BlockType,
				Preview:   preview,
			})
		}

		result := api.OutputDocumentFind{
			DocumentID: documentID,
			Query:      query,
			Matches:    matches,
			Count:      len(matches),
		}

		output.JSON(result)
	},
}

// --- doc replace ---

var docReplaceCmd = &cobra.Command{
	Use:   "replace <document_id> <block_id>",
	Short: "Replace a block with new content",
	Long: `Replace a block in a document with new content.

Atomically deletes the specified block and inserts new content
at the same position. Supports the same content flags as append.

Block IDs can be found using 'doc find' or 'doc blocks'.

Examples:
  lark doc replace ABC123xyz doxlgXYZ123 --text "Updated content"
  lark doc replace ABC123xyz doxlgXYZ123 --heading "New Title" --level 2
  lark doc replace ABC123xyz doxlgXYZ123 --bullet "Item 1" --bullet "Item 2"
  echo '[{"block_type":2,"text":{"elements":[{"text_run":{"content":"raw"}}]}}]' | lark doc replace ABC123xyz doxlgXYZ123 --json`,
	Args: cobra.ExactArgs(2),
	Run: func(cmd *cobra.Command, args []string) {
		documentID := args[0]
		blockID := args[1]
		useJSON, _ := cmd.Flags().GetBool("json")

		useMarkdown, _ := cmd.Flags().GetBool("markdown")

		// Build the new blocks
		var newBlocks []api.DocumentBlock
		if useJSON {
			var err error
			newBlocks, err = readBlocksFromStdin()
			if err != nil {
				output.Fatal("PARSE_ERROR", err)
			}
		} else if useMarkdown {
			data, err := io.ReadAll(os.Stdin)
			if err != nil {
				output.Fatal("READ_ERROR", err)
			}
			newBlocks = parseMarkdownToBlocks(data)
		} else {
			bulletItems, _ := cmd.Flags().GetStringArray("bullet")
			orderedItems, _ := cmd.Flags().GetStringArray("ordered")
			newBlocks = buildBlocks(BlockBuildOpts{
				TextContent:    getStringFlag(cmd, "text"),
				HeadingContent: getStringFlag(cmd, "heading"),
				HeadingLevel:   getIntFlag(cmd, "level"),
				CodeContent:    getStringFlag(cmd, "code"),
				CodeLanguage:   getIntFlag(cmd, "language"),
				BulletItems:    bulletItems,
				OrderedItems:   orderedItems,
				TodoContent:    getStringFlag(cmd, "todo"),
				AddDivider:     getBoolFlag(cmd, "divider"),
				QuoteContent:   getStringFlag(cmd, "quote"),
				LinkURL:        getStringFlag(cmd, "link"),
			})
		}

		if len(newBlocks) == 0 {
			output.Fatal("MISSING_ARG", fmt.Errorf("at least one content flag is required (--text, --heading, --code, --bullet, --ordered, --todo, --divider, --quote, --json, or --markdown)"))
		}

		client := api.NewClient()

		createdBlocks, revisionID, err := client.ReplaceDocumentBlock(documentID, blockID, newBlocks)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		output.JSON(api.OutputDocumentAppend{
			Success:            true,
			DocumentRevisionID: revisionID,
			Blocks:             createdBlocks,
		})
	},
}

// --- doc outline ---

var docOutlineCmd = &cobra.Command{
	Use:   "outline <document_id>",
	Short: "Show document heading outline",
	Long: `Show the heading outline of a Lark document.

Returns only heading blocks (H1-H9) with their block IDs, positions,
and text content. Useful for understanding document structure.

The document_id is the token from the document URL.

Examples:
  lark doc outline ABC123xyz`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		client := api.NewClient()
		documentID, _, err := resolveDocArg(client, args[0])
		if err != nil {
			output.Fatal("INVALID_ARGUMENT", err)
		}

		doc, err := client.GetDocument(documentID)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		blocks, err := client.GetDocumentBlocks(documentID)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		// Build parent -> child index map
		childIndex := make(map[string]map[string]int)
		for _, block := range blocks {
			if block.Children == nil {
				continue
			}
			m := make(map[string]int)
			for idx, childID := range block.Children {
				m[childID] = idx
			}
			childIndex[block.BlockID] = m
		}

		var outline []api.OutlineEntry
		for _, block := range blocks {
			// Heading block types: 3=H1, 4=H2, ..., 11=H9
			if block.BlockType < 3 || block.BlockType > 11 {
				continue
			}

			level := block.BlockType - 2
			text := extractBlockText(block)

			idx := -1
			if m, ok := childIndex[block.ParentID]; ok {
				if i, ok := m[block.BlockID]; ok {
					idx = i
				}
			}

			outline = append(outline, api.OutlineEntry{
				BlockID: block.BlockID,
				Index:   idx,
				Level:   level,
				Text:    text,
			})
		}

		var title string
		if doc != nil {
			title = doc.Title
		}

		result := api.OutputDocumentOutline{
			DocumentID: documentID,
			Title:      title,
			Outline:    outline,
			Count:      len(outline),
		}

		output.JSON(result)
	},
}

// --- doc move ---

// cloneBlockForReinsertion strips identity fields and copies all block-type-specific
// content fields generically. Returns a block ready to be sent to CreateDocumentBlocks.
// For container blocks (tables) the caller must re-create children separately; this
// function only handles the leaf payload.
func cloneBlockForReinsertion(src api.DocumentBlock) api.DocumentBlock {
	return api.DocumentBlock{
		BlockType: src.BlockType,
		Page:      src.Page,
		Text:      src.Text,
		Heading1:  src.Heading1,
		Heading2:  src.Heading2,
		Heading3:  src.Heading3,
		Heading4:  src.Heading4,
		Heading5:  src.Heading5,
		Heading6:  src.Heading6,
		Heading7:  src.Heading7,
		Heading8:  src.Heading8,
		Heading9:  src.Heading9,
		Bullet:    src.Bullet,
		Ordered:   src.Ordered,
		Code:      src.Code,
		Quote:     src.Quote,
		TodoBlock: src.TodoBlock,
		Divider:   src.Divider,
		Image:     src.Image,
		Table:     src.Table,
		Callout:   src.Callout,
	}
}

// extractTableCellTexts walks a table block's cells, finds the text content of
// each cell's first text child (most common case), and returns header + row data
// as header and pipe-separated row strings. Cells without text content become "".
// Returns (headers, rows, ok). ok=false means we couldn't safely extract — the
// caller should fall back to fail-fast behaviour.
func extractTableCellTexts(table api.DocumentBlock, allBlocks []api.DocumentBlock) ([]string, []string, bool) {
	if table.Table == nil || table.Table.Property == nil {
		return nil, nil, false
	}
	prop := table.Table.Property
	colSize := prop.ColumnSize
	rowSize := prop.RowSize
	if colSize == 0 || rowSize == 0 {
		return nil, nil, false
	}
	if len(table.Table.Cells) != colSize*rowSize {
		return nil, nil, false
	}

	blockByID := make(map[string]*api.DocumentBlock, len(allBlocks))
	for i := range allBlocks {
		blockByID[allBlocks[i].BlockID] = &allBlocks[i]
	}

	cellText := func(cellID string) string {
		cell, ok := blockByID[cellID]
		if !ok || cell == nil {
			return ""
		}
		// Cell content is in children: typically a single text block (block_type 2).
		for _, childID := range cell.Children {
			child, ok := blockByID[childID]
			if !ok || child == nil {
				continue
			}
			tb := child.Text
			if tb == nil {
				switch {
				case child.Heading1 != nil:
					tb = child.Heading1
				case child.Heading2 != nil:
					tb = child.Heading2
				case child.Heading3 != nil:
					tb = child.Heading3
				case child.Bullet != nil:
					tb = child.Bullet
				case child.Ordered != nil:
					tb = child.Ordered
				case child.Quote != nil:
					tb = child.Quote
				}
			}
			if tb == nil {
				continue
			}
			var sb strings.Builder
			for _, el := range tb.Elements {
				if el.TextRun != nil {
					sb.WriteString(el.TextRun.Content)
				}
			}
			if sb.Len() > 0 {
				return sb.String()
			}
		}
		return ""
	}

	headers := make([]string, colSize)
	for c := 0; c < colSize; c++ {
		headers[c] = cellText(table.Table.Cells[c])
	}
	rows := make([]string, 0, rowSize-1)
	for r := 1; r < rowSize; r++ {
		cells := make([]string, colSize)
		for c := 0; c < colSize; c++ {
			cells[c] = cellText(table.Table.Cells[r*colSize+c])
		}
		rows = append(rows, strings.Join(cells, "|"))
	}
	return headers, rows, true
}

// findBlockChild scans all blocks for a child reference and returns its parent
// id and child index. Returns ok=false if not found.
func findBlockChild(blocks []api.DocumentBlock, childID string) (parentID string, index int, ok bool) {
	for _, b := range blocks {
		for i, c := range b.Children {
			if c == childID {
				return b.BlockID, i, true
			}
		}
	}
	return "", 0, false
}

// moveSingleBlock relocates one block within a document by delete-then-insert.
// Returns the new block_id (different from blockID since Lark generates fresh
// ids on insert), the new revision id, and the created top-level block.
//
// For tables (block_type 31), it also extracts existing cell texts and
// re-populates them after creating the empty table at the new location, so
// table content is preserved across the move.
func moveSingleBlock(client *api.Client, blocks []api.DocumentBlock, documentID, blockID, destParentID string, destIndex int) (newID string, revisionID int, created api.DocumentBlock, err error) {
	srcParentID, srcIndex, ok := findBlockChild(blocks, blockID)
	if !ok {
		return "", 0, api.DocumentBlock{}, fmt.Errorf("block %s not found as a child of any block", blockID)
	}

	var target *api.DocumentBlock
	for i := range blocks {
		if blocks[i].BlockID == blockID {
			target = &blocks[i]
			break
		}
	}
	if target == nil {
		return "", 0, api.DocumentBlock{}, fmt.Errorf("block %s not found", blockID)
	}

	// Pre-extract table cell content BEFORE deleting (children will be gone after delete).
	var (
		isTable    bool
		tblHeaders []string
		tblRows    []string
	)
	if target.BlockType == 31 {
		h, r, ok := extractTableCellTexts(*target, blocks)
		if !ok {
			return "", 0, api.DocumentBlock{}, fmt.Errorf("cannot move table block %s: failed to extract cell content (try doc append --markdown to re-create)", blockID)
		}
		isTable = true
		tblHeaders = h
		tblRows = r
	}

	// Delete from current position.
	delPath := fmt.Sprintf("/docx/v1/documents/%s/blocks/%s/children/batch_delete?document_revision_id=-1",
		documentID, srcParentID)
	delReq := api.DeleteBlocksRequest{StartIndex: srcIndex, EndIndex: srcIndex + 1}
	var delResp api.DeleteBlocksResponse
	if err := client.DeleteWithBody(delPath, delReq, &delResp); err != nil {
		return "", 0, api.DocumentBlock{}, fmt.Errorf("failed to delete block from current position: %w", err)
	}
	if err := delResp.Err(); err != nil {
		return "", 0, api.DocumentBlock{}, err
	}

	// Adjust destination index if same parent and source preceded destination.
	if destParentID == srcParentID && srcIndex < destIndex {
		destIndex--
	}

	// Build a clean block for re-insertion.
	var createdBlocks []api.DocumentBlock
	var newRev int
	if isTable {
		createdBlocks, newRev, err = createTableTree(client, documentID, destParentID,
			MarkdownTableData{Headers: tblHeaders, Rows: tblRows}, destIndex)
	} else {
		createdBlocks, newRev, err = client.CreateDocumentBlocks(documentID, destParentID,
			[]api.DocumentBlock{cloneBlockForReinsertion(*target)}, destIndex)
	}
	if err != nil {
		return "", 0, api.DocumentBlock{}, fmt.Errorf("deleted block but failed to insert at new position: %w", err)
	}
	if len(createdBlocks) == 0 {
		return "", 0, api.DocumentBlock{}, fmt.Errorf("insert returned no blocks")
	}

	return createdBlocks[0].BlockID, newRev, createdBlocks[0], nil
}

// resolveDestination converts an --after / --index pair (with the source's
// parent as fallback) into a concrete (destParentID, destIndex) pair.
// Exactly one of hasIndex / hasAfter must be true.
func resolveDestination(blocks []api.DocumentBlock, srcParentID string, hasIndex bool, index int, hasAfter bool, afterBlockID string) (string, int, error) {
	if hasIndex {
		return srcParentID, index, nil
	}
	parent, idx, ok := findBlockChild(blocks, afterBlockID)
	if !ok {
		return "", 0, fmt.Errorf("--after block %s not found as a child of any block", afterBlockID)
	}
	return parent, idx + 1, nil
}

var docMoveCmd = &cobra.Command{
	Use:   "move <document_id> <block_id>",
	Short: "Move a block to a new position",
	Long: `Move a block to a new position in a Lark document.

Relocates a block by deleting it from its current position and
inserting it at the specified new position. The Lark API generates
a new block_id for the moved block; that new id is returned in the
response so callers can chain further operations.

Tables are supported: cell content is preserved across the move.

Use --index to specify an absolute position, or --after to insert
after a specific block.

Examples:
  lark doc move ABC123xyz doxlgXYZ123 --index 0
  lark doc move ABC123xyz doxlgXYZ123 --after doxlgABC456`,
	Args: cobra.ExactArgs(2),
	Run: func(cmd *cobra.Command, args []string) {
		documentID := args[0]
		blockID := args[1]
		index, _ := cmd.Flags().GetInt("index")
		afterBlockID, _ := cmd.Flags().GetString("after")

		hasIndex := cmd.Flags().Changed("index")
		hasAfter := afterBlockID != ""

		if hasIndex && hasAfter {
			output.Fatal("VALIDATION_ERROR", fmt.Errorf("--index and --after are mutually exclusive"))
		}
		if !hasIndex && !hasAfter {
			output.Fatal("MISSING_ARG", fmt.Errorf("either --index or --after is required"))
		}

		client := api.NewClient()
		blocks, err := client.GetDocumentBlocks(documentID)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		srcParentID, _, ok := findBlockChild(blocks, blockID)
		if !ok {
			output.Fatal("NOT_FOUND", fmt.Errorf("block %s not found as a child of any block", blockID))
		}

		destParentID, destIndex, err := resolveDestination(blocks, srcParentID, hasIndex, index, hasAfter, afterBlockID)
		if err != nil {
			output.Fatal("NOT_FOUND", err)
		}

		newID, revisionID, createdBlock, err := moveSingleBlock(client, blocks, documentID, blockID, destParentID, destIndex)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		output.JSON(api.OutputDocumentMove{
			Success:            true,
			DocumentRevisionID: revisionID,
			BlockID:            newID,
			OldBlockID:         blockID,
			Blocks:             []api.DocumentBlock{createdBlock},
		})
	},
}

// --- doc move-range ---

var docMoveRangeCmd = &cobra.Command{
	Use:   "move-range <document_id> <start_block_id> <end_block_id>",
	Short: "Move a contiguous range of sibling blocks to a new position",
	Long: `Move a contiguous range of sibling blocks (start..end inclusive) to a
new position in a Lark document. start and end must be siblings (same
parent) and start must come at-or-before end in the parent's children.

Internally each block is moved one at a time (the Lark API has no native
multi-move), and the new block_ids returned by each step anchor the next
move so the final order is correct.

Rate-limit errors (99991400) are auto-retried with exponential backoff.

Use --after to insert after a specific block, or --index for an absolute
position in the destination parent.

Examples:
  lark doc move-range ABC123 doxlg111 doxlg333 --after doxlg999
  lark doc move-range ABC123 doxlg111 doxlg333 --index 0`,
	Args: cobra.ExactArgs(3),
	Run: func(cmd *cobra.Command, args []string) {
		documentID := args[0]
		startID := args[1]
		endID := args[2]
		index, _ := cmd.Flags().GetInt("index")
		afterBlockID, _ := cmd.Flags().GetString("after")

		hasIndex := cmd.Flags().Changed("index")
		hasAfter := afterBlockID != ""

		if hasIndex && hasAfter {
			output.Fatal("VALIDATION_ERROR", fmt.Errorf("--index and --after are mutually exclusive"))
		}
		if !hasIndex && !hasAfter {
			output.Fatal("MISSING_ARG", fmt.Errorf("either --index or --after is required"))
		}

		client := api.NewClient()
		blocks, err := client.GetDocumentBlocks(documentID)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		startParent, startIdx, ok := findBlockChild(blocks, startID)
		if !ok {
			output.Fatal("NOT_FOUND", fmt.Errorf("start block %s not found as a child of any block", startID))
		}
		endParent, endIdx, ok := findBlockChild(blocks, endID)
		if !ok {
			output.Fatal("NOT_FOUND", fmt.Errorf("end block %s not found as a child of any block", endID))
		}
		if startParent != endParent {
			output.Fatal("VALIDATION_ERROR", fmt.Errorf("start and end blocks must share the same parent (got %s vs %s)", startParent, endParent))
		}
		if endIdx < startIdx {
			output.Fatal("VALIDATION_ERROR", fmt.Errorf("end block %s precedes start block %s in parent's children", endID, startID))
		}

		// Collect the contiguous slice of sibling block ids in source order.
		var parentBlock *api.DocumentBlock
		for i := range blocks {
			if blocks[i].BlockID == startParent {
				parentBlock = &blocks[i]
				break
			}
		}
		if parentBlock == nil {
			output.Fatal("NOT_FOUND", fmt.Errorf("parent block %s not found", startParent))
		}
		toMove := append([]string(nil), parentBlock.Children[startIdx:endIdx+1]...)

		// Resolve destination once.
		destParentID, destIndex, err := resolveDestination(blocks, startParent, hasIndex, index, hasAfter, afterBlockID)
		if err != nil {
			output.Fatal("NOT_FOUND", err)
		}

		// The anchor moves with each iteration: after moving block N, the next
		// block goes immediately after it. We refetch blocks each iteration to
		// keep parent/index lookups accurate (cheap relative to a write).
		var (
			lastRevision  int
			newIDs        []string
			anchorID      string // newly-inserted id of the previous block; used as next --after
			currentBlocks = blocks
		)

		for i, blockID := range toMove {
			var thisDestParent string
			var thisDestIndex int
			if i == 0 {
				thisDestParent = destParentID
				thisDestIndex = destIndex
			} else {
				p, idx, ok := findBlockChild(currentBlocks, anchorID)
				if !ok {
					output.Fatal("API_ERROR", fmt.Errorf("lost track of anchor block %s after move %d", anchorID, i))
				}
				thisDestParent = p
				thisDestIndex = idx + 1
			}

			newID, rev, _, err := moveSingleBlock(client, currentBlocks, documentID, blockID, thisDestParent, thisDestIndex)
			if err != nil {
				output.Fatal("API_ERROR", fmt.Errorf("move %d/%d (%s) failed: %w", i+1, len(toMove), blockID, err))
			}
			fmt.Fprintf(os.Stderr, "moved %d/%d: %s -> %s\n", i+1, len(toMove), blockID, newID)
			newIDs = append(newIDs, newID)
			anchorID = newID
			lastRevision = rev

			// Refetch for next iteration (parent/child indices have shifted).
			if i < len(toMove)-1 {
				currentBlocks, err = client.GetDocumentBlocks(documentID)
				if err != nil {
					output.Fatal("API_ERROR", fmt.Errorf("failed to refetch blocks after move %d: %w", i+1, err))
				}
			}
		}

		output.JSON(api.OutputDocumentMoveRange{
			Success:            true,
			DocumentRevisionID: lastRevision,
			Moved:              len(newIDs),
			NewBlockIDs:        newIDs,
		})
	},
}

// codeLanguageHelp returns a string listing code language IDs for the help text
func codeLanguageHelp() string {
	return "Common language IDs: 1=PlainText, 7=Bash, 8=C#, 9=C++, 10=C, 12=CSS, 22=Go, 24=HTML, 28=JSON, 29=Java, 30=JavaScript, 32=Kotlin, 49=Python, 52=Ruby, 53=Rust, 56=SQL, 61=Swift, 63=TypeScript, 67=YAML"
}

func init() {
	// Register subcommands
	docCmd.AddCommand(docGetCmd)
	docCmd.AddCommand(docBlocksCmd)
	docCmd.AddCommand(docListCmd)
	docCmd.AddCommand(docWikiCmd)
	docCmd.AddCommand(docWikiChildrenCmd)
	docCmd.AddCommand(docCommentsCmd)
	docCmd.AddCommand(docSearchCmd)
	docCmd.AddCommand(docImageCmd)
	docCmd.AddCommand(docImageInsertCmd)
	docCmd.AddCommand(docWikiSearchCmd)
	docCmd.AddCommand(docDownloadCmd)
	docCmd.AddCommand(docCreateCmd)
	docCmd.AddCommand(docAppendCmd)
	docCmd.AddCommand(docUploadCmd)
	docCmd.AddCommand(docInfoCmd)
	docCmd.AddCommand(docMkdirCmd)
	docCmd.AddCommand(docDeleteCmd)
	docCmd.AddCommand(docUpdateCmd)
	docCmd.AddCommand(docTrashCmd)
	docCmd.AddCommand(docRenameCmd)
	docCmd.AddCommand(docFindCmd)
	docCmd.AddCommand(docReplaceCmd)
	docCmd.AddCommand(docOutlineCmd)
	docCmd.AddCommand(docMoveCmd)
	docCmd.AddCommand(docMoveRangeCmd)

	// Flags for doc update
	docUpdateCmd.Flags().String("text", "", "Update block with text content")
	docUpdateCmd.Flags().String("heading", "", "Update block with heading content")
	docUpdateCmd.Flags().Int("level", 1, "Heading level 1-9 (used with --heading)")
	docUpdateCmd.Flags().String("code", "", "Update block with code content")
	docUpdateCmd.Flags().Int("language", 0, "Code language ID (used with --code). "+codeLanguageHelp())
	docUpdateCmd.Flags().String("bullet", "", "Update block with bullet content")
	docUpdateCmd.Flags().String("ordered", "", "Update block with ordered list content")
	docUpdateCmd.Flags().String("todo", "", "Update block with todo content")
	docUpdateCmd.Flags().Bool("json", false, "Read raw block JSON from stdin")

	// Flags for doc info
	docInfoCmd.Flags().String("type", "file", "Document type: doc, docx, sheet, bitable, folder, file, mindnote, slides, wiki")

	// Flags for doc mkdir
	docMkdirCmd.Flags().String("folder", "", "Parent folder token (default: root)")

	// Flags for doc upload
	docUploadCmd.Flags().String("folder", "", "Folder token to upload into (default: root)")

	// Flags for doc wiki-search
	docWikiSearchCmd.Flags().String("space-id", "", "Filter to specific wiki space ID")
	docWikiSearchCmd.Flags().String("node-id", "", "Search within a node and its children (requires --space-id)")

	// Flags for doc search
	docSearchCmd.Flags().StringSlice("owner", nil, "Filter by owner user ID (can be repeated)")
	docSearchCmd.Flags().StringSlice("chat", nil, "Filter by chat ID (can be repeated)")
	docSearchCmd.Flags().StringSlice("type", nil, "Filter by doc type: doc, sheet, slide, bitable, mindnote, file (can be repeated)")

	// Flags for doc image
	docImageCmd.Flags().StringP("output", "o", "", "Output file path (default: stdout)")
	docImageCmd.Flags().StringP("doc", "d", "", "Document ID (required for authentication)")

	// Flags for doc image-insert
	docImageInsertCmd.Flags().String("block-id", "", "Parent block ID (default: document root)")
	docImageInsertCmd.Flags().Int("index", -1, "Insertion index among the parent's children (default: end)")
	docImageInsertCmd.Flags().String("after", "", "Insert immediately after this block ID (mutually exclusive with --index)")
	docImageInsertCmd.Flags().Int("width", 0, "Image width in px (optional)")
	docImageInsertCmd.Flags().Int("height", 0, "Image height in px (optional)")

	// Flags for doc download
	docDownloadCmd.Flags().StringP("output", "o", "", "Output file path (default: original filename)")

	// Flags for doc create
	docCreateCmd.Flags().String("title", "", "Document title (required)")
	docCreateCmd.Flags().String("folder", "", "Folder token to create document in (default: root)")

	// Flags for doc append
	docAppendCmd.Flags().String("block-id", "", "Parent block ID (default: document root)")
	docAppendCmd.Flags().String("text", "", "Append a text block")
	docAppendCmd.Flags().String("heading", "", "Append a heading block")
	docAppendCmd.Flags().Int("level", 1, "Heading level 1-9 (used with --heading)")
	docAppendCmd.Flags().String("code", "", "Append a code block")
	docAppendCmd.Flags().Int("language", 0, "Code language ID (used with --code). "+codeLanguageHelp())
	docAppendCmd.Flags().StringArray("bullet", nil, "Append bullet list items (repeatable)")
	docAppendCmd.Flags().StringArray("ordered", nil, "Append ordered list items (repeatable)")
	docAppendCmd.Flags().String("todo", "", "Append a todo item")
	docAppendCmd.Flags().Bool("divider", false, "Append a divider")
	docAppendCmd.Flags().String("quote", "", "Append a quote block")
	docAppendCmd.Flags().Bool("json", false, "Read raw block JSON from stdin")
	docAppendCmd.Flags().Bool("markdown", false, "Read markdown from stdin and convert to blocks")
	docAppendCmd.Flags().Int("index", -1, "Insertion position (-1=end, 0=beginning)")
	docAppendCmd.Flags().String("link", "", "Hyperlink URL to apply to the text")
	docAppendCmd.Flags().String("after", "", "Insert after this block ID (mutually exclusive with --index)")
	docAppendCmd.Flags().StringArray("table-header", nil, "Table header cells (repeatable, one per column)")
	docAppendCmd.Flags().StringArray("table-row", nil, "Table row as pipe-separated cells: \"cell1|cell2|cell3\" (repeatable)")

	// Flags for doc update
	docUpdateCmd.Flags().String("link", "", "Hyperlink URL to apply to the text")

	// Flags for doc trash
	docTrashCmd.Flags().String("type", "docx", "Document type: doc, docx, sheet, bitable, folder, file, mindnote, slides")

	// Flags for doc rename
	docRenameCmd.Flags().String("type", "docx", "Document type: doc, docx, sheet, bitable, folder, file, mindnote, slides")
	docRenameCmd.Flags().String("title", "", "New title/name (required)")

	// Flags for doc find
	docFindCmd.Flags().Int("type", 0, "Filter by block type (e.g., 2=text, 12=bullet, 14=code, 30=embedded sheet)")
	docFindCmd.Flags().Bool("no-embeds", false, "Do not search embedded sheet cells")
	docGetCmd.Flags().Bool("no-embeds", false, "Do not append embedded sheet contents")
	docCommentsCmd.Flags().String("sort", "", "Sort order: doc (document order, unanchored last); default keeps API order")
	docCommentsCmd.Flags().String("id", "", "Show only this comment thread")
	docCommentsCmd.Flags().String("around", "", "Show this comment plus --context neighbours in document order")
	docCommentsCmd.Flags().Int("context", 3, "Comments before/after the --around target")

	// Flags for doc replace
	docReplaceCmd.Flags().String("text", "", "Replace with text block")
	docReplaceCmd.Flags().String("heading", "", "Replace with heading block")
	docReplaceCmd.Flags().Int("level", 1, "Heading level 1-9 (used with --heading)")
	docReplaceCmd.Flags().String("code", "", "Replace with code block")
	docReplaceCmd.Flags().Int("language", 0, "Code language ID (used with --code). "+codeLanguageHelp())
	docReplaceCmd.Flags().StringArray("bullet", nil, "Replace with bullet list items (repeatable)")
	docReplaceCmd.Flags().StringArray("ordered", nil, "Replace with ordered list items (repeatable)")
	docReplaceCmd.Flags().String("todo", "", "Replace with todo item")
	docReplaceCmd.Flags().Bool("divider", false, "Replace with divider")
	docReplaceCmd.Flags().String("quote", "", "Replace with quote block")
	docReplaceCmd.Flags().Bool("json", false, "Read raw block JSON from stdin")
	docReplaceCmd.Flags().Bool("markdown", false, "Read markdown from stdin and convert to blocks")
	docReplaceCmd.Flags().String("link", "", "Hyperlink URL to apply to the text")

	// Flags for doc move
	docMoveCmd.Flags().Int("index", -1, "Target position index")
	docMoveCmd.Flags().String("after", "", "Insert after this block ID (mutually exclusive with --index)")

	// Flags for doc move-range
	docMoveRangeCmd.Flags().Int("index", -1, "Target position index in the destination parent")
	docMoveRangeCmd.Flags().String("after", "", "Insert after this block ID (mutually exclusive with --index)")
}

// explainDownload403 replaces Lark's empty 403 body with the actual reason,
// using the Drive permission check. It returns only when it cannot tell.
func explainDownload403(client *api.Client, fileToken string, original error) {
	view, err := client.CheckFilePermission(fileToken, "file", "view")
	if err != nil {
		return
	}
	export, err := client.CheckFilePermission(fileToken, "file", "export")
	if err != nil {
		return
	}
	owner := view.OwnerID
	if owner == "" {
		owner = export.OwnerID
	}
	if owner != "" {
		if u, err := client.GetUser(owner, "open_id"); err == nil && u != nil && u.Name != "" {
			owner = u.Name
		}
	}
	code, msg := api.DownloadDeniedReason(view.Allowed, export.Allowed, owner)
	output.Fatal(code, fmt.Errorf("%s (%v)", msg, original))
}
