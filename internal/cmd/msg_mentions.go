package cmd

import (
	"fmt"
	"os"
	"strings"
)

// @{...} mentions in `lark msg send` and `lark msg edit`.
//
// Lark's post "at" element only understands an open_id (or "all"). Anything
// else is accepted by the send API and rendered as an empty mention, so the
// recipient is never notified and nothing reports the failure. To avoid that,
// the token between the braces is resolved to an open_id before the message is
// built:
//
//	@{ou_xxx}          used as is (open_id, also "all" and legacy user_id)
//	@{priya@example.com} email, looked up in the tenant directory
//	@{Priya Nair}      display name, which must identify exactly one person
//
// A token that cannot be resolved stops the command before anything is sent.
// buildMarkdownPostContentWithImages refuses any mention that is still not an
// open_id, as a last line of defence for callers that skip the resolver.

// resolvedMention records how one @{...} token was resolved.
type resolvedMention struct {
	Input      string `json:"input"`
	ResolvedBy string `json:"resolved_by"` // open_id, all, email, name
	OpenID     string `json:"open_id"`
	Name       string `json:"name,omitempty"`
	Email      string `json:"email,omitempty"`
}

// isMentionID reports whether token can be sent as an "at" user_id unchanged.
func isMentionID(token string) bool {
	return token == "all" ||
		strings.HasPrefix(token, "ou_") ||
		strings.HasPrefix(token, "on_") ||
		opaqueIDPattern.MatchString(token)
}

// mentionTokens returns the byte ranges of each @{...} in text, using the same
// rule as parseMarkdownLine: the token ends at the first closing brace.
func mentionTokens(text string) (spans [][2]int, tokens []string) {
	for i := 0; i < len(text); {
		if strings.HasPrefix(text[i:], "@{") {
			if closing := strings.Index(text[i+2:], "}"); closing >= 0 {
				end := i + 2 + closing + 1
				spans = append(spans, [2]int{i, end})
				tokens = append(tokens, text[i+2:end-1])
				i = end
				continue
			}
		}
		i++
	}
	return spans, tokens
}

func mentionError(code, token, format string, args ...interface{}) *recipientError {
	return &recipientError{Code: code, Message: fmt.Sprintf("mention @{%s}: ", token) + fmt.Sprintf(format, args...)}
}

// resolveMentions rewrites every @{email} and @{name} in text to @{open_id}
// and reports what each token became. It performs read-only lookups only. The
// first token that cannot be resolved aborts with a *recipientError.
func resolveMentions(dir recipientDirectory, text string) (string, []resolvedMention, error) {
	spans, tokens := mentionTokens(text)
	if len(spans) == 0 {
		return text, nil, nil
	}
	cache := map[string]resolvedMention{}
	var mentions []resolvedMention
	var out strings.Builder
	last := 0
	for idx, span := range spans {
		raw := tokens[idx]
		token := strings.TrimSpace(raw)
		m, ok := cache[token]
		if !ok {
			var err error
			m, err = resolveMentionToken(dir, token)
			if err != nil {
				return "", nil, err
			}
			cache[token] = m
			mentions = append(mentions, m)
		}
		out.WriteString(text[last:span[0]])
		out.WriteString("@{" + m.OpenID + "}")
		last = span[1]
	}
	out.WriteString(text[last:])
	return out.String(), mentions, nil
}

func resolveMentionToken(dir recipientDirectory, token string) (resolvedMention, error) {
	switch {
	case token == "":
		return resolvedMention{}, &recipientError{Code: "MENTION_EMPTY", Message: "mention @{} is empty; put an ou_ open_id, an email or a person's name inside the braces"}
	case token == "all":
		return resolvedMention{Input: token, ResolvedBy: "all", OpenID: token}, nil
	case isMentionID(token):
		return resolvedMention{Input: token, ResolvedBy: "open_id", OpenID: token}, nil
	case strings.Contains(token, "@"):
		openID, err := dir.OpenIDByEmail(token)
		if err != nil {
			return resolvedMention{}, mentionError("API_ERROR", token, "email lookup failed: %v", err)
		}
		if openID == "" {
			return resolvedMention{}, mentionError("MENTION_NOT_FOUND", token, "no Lark user has this email in this tenant; use an ou_ open_id or check the address")
		}
		m := resolvedMention{Input: token, ResolvedBy: "email", OpenID: openID, Email: token}
		if u, err := dir.User(openID); err == nil && u != nil {
			m.Name = u.Name
		}
		return m, nil
	}
	p, err := resolvePersonByNameFor(dir, token, "@{...}")
	if err != nil {
		if re, ok := err.(*recipientError); ok {
			code := re.Code
			switch code {
			case "AMBIGUOUS_RECIPIENT":
				code = "AMBIGUOUS_MENTION"
			case "RECIPIENT_NOT_FOUND":
				code = "MENTION_NOT_FOUND"
			}
			return resolvedMention{}, &recipientError{Code: code, Message: fmt.Sprintf("mention @{%s}: %s", token, re.Message), Candidates: re.Candidates}
		}
		return resolvedMention{}, err
	}
	return resolvedMention{Input: token, ResolvedBy: "name", OpenID: p.OpenID, Name: p.Name, Email: p.Email}, nil
}

// resolveMessageMentions resolves the mentions in text for a real send or edit.
// It exits with a structured error when one cannot be resolved, before any
// message is sent. Resolved email and name mentions are noted on stderr.
func resolveMessageMentions(dir recipientDirectory, text string) string {
	if !strings.Contains(text, "@{") {
		return text
	}
	resolved, mentions, err := resolveMentions(dir, text)
	if err != nil {
		fatalRecipientError(err)
	}
	for _, m := range mentions {
		if m.ResolvedBy == "email" || m.ResolvedBy == "name" {
			fmt.Fprintf(os.Stderr, "note: @{%s} resolved to %s <%s> (%s)\n", m.Input, m.Name, m.Email, m.OpenID)
		}
	}
	return resolved
}

// checkMentionElements fails when a parsed @{...} would be sent as an empty or
// unknown mention.
func checkMentionElements(elements []postElement) error {
	for _, e := range elements {
		if e.tag != "at" {
			continue
		}
		if !isMentionID(e.userID) {
			return fmt.Errorf("mention @{%s} is not an open_id (ou_...); Lark would render it as an empty mention. Use an email or exact name with `lark msg send`/`edit`, which resolve it, or an ou_ id", e.userID)
		}
	}
	return nil
}
