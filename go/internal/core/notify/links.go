package notify

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"text/template/parse"
)

// isLinkKey: data fields that carry a link or a secret token (reset_url, invite_url, link, token, ...).
func isLinkKey(k string) bool {
	k = strings.ToLower(k)
	return strings.Contains(k, "url") || strings.Contains(k, "link") || strings.Contains(k, "token")
}

// CheckTemplateLinkUsage enforces SEC-26 on an email template's source (EXT3 H2). A link/token field may only be
// printed as a complete standalone value: `{{.reset_url}}` with no function, pipe or variable, preceded by the
// start of the text, whitespace, a quote, '>' or '(' and followed by the end, whitespace, a quote, '<', ')' or
// sentence punctuation. Otherwise a template could prefix it with a schemeless host (`www.evil.example/r?u=`),
// re-encode it (`| urlquery`) or smuggle it through `{{.}}`, `{{$}}`, index or printf. `{{.}}` and `{{$}}` (the
// whole data map) are refused altogether.
func CheckTemplateLinkUsage(tpl string) error {
	if !strings.Contains(tpl, "{{") {
		return nil
	}
	t := parse.New("email")
	t.Mode = parse.SkipFuncCheck
	trees := map[string]*parse.Tree{}
	if _, err := t.Parse(tpl, "", "", trees); err != nil {
		return fmt.Errorf("template: %w", err)
	}
	for _, tr := range trees {
		if tr == nil || tr.Root == nil {
			continue
		}
		prev := "" // output immediately before the current node; "\x00" = unknown (an action)
		if err := walkTemplate(tr.Root, &prev); err != nil {
			return err
		}
	}
	return nil
}

const unknownOut = "\x00"

func walkTemplate(list *parse.ListNode, prev *string) error {
	if list == nil {
		return nil
	}
	for i, n := range list.Nodes {
		switch n := n.(type) {
		case *parse.TextNode:
			if len(n.Text) > 0 {
				*prev = string(n.Text)
			}
		case *parse.ActionNode:
			if err := checkPipe(n.Pipe); err != nil {
				return err
			}
			if !mentionsLink(n.Pipe) {
				*prev = unknownOut
				continue
			}
			if !plainField(n.Pipe) {
				return errors.New("link/token field must be printed as {{.field}} without functions, pipes or variables (SEC-26)")
			}
			if !okBefore(*prev) {
				return errors.New("link/token field must not be glued to preceding text (SEC-26)")
			}
			next := ""
			if i+1 < len(list.Nodes) {
				if tn, ok := list.Nodes[i+1].(*parse.TextNode); ok {
					next = string(tn.Text)
				} else {
					next = unknownOut
				}
			}
			if !okAfter(next) {
				return errors.New("link/token field must not be glued to following text (SEC-26)")
			}
			*prev = unknownOut
		case *parse.IfNode:
			if err := walkBranch(n.Pipe, n.List, n.ElseList, prev); err != nil {
				return err
			}
		case *parse.RangeNode:
			if err := walkBranch(n.Pipe, n.List, n.ElseList, prev); err != nil {
				return err
			}
		case *parse.WithNode:
			if err := walkBranch(n.Pipe, n.List, n.ElseList, prev); err != nil {
				return err
			}
		case *parse.TemplateNode:
			if n.Pipe != nil {
				if err := checkPipe(n.Pipe); err != nil {
					return err
				}
				if mentionsLink(n.Pipe) {
					return errors.New("link/token field may not be passed to a template (SEC-26)")
				}
			}
			*prev = unknownOut
		case *parse.CommentNode:
		default:
			*prev = unknownOut
		}
	}
	return nil
}

func walkBranch(pipe *parse.PipeNode, list, elseList *parse.ListNode, prev *string) error {
	if err := checkPipe(pipe); err != nil {
		return err
	}
	if mentionsLink(pipe) {
		return errors.New("link/token field may only be printed, not used in if/with/range (SEC-26)")
	}
	before := *prev
	if err := walkTemplate(list, prev); err != nil {
		return err
	}
	*prev = before
	if err := walkTemplate(elseList, prev); err != nil {
		return err
	}
	*prev = unknownOut
	return nil
}

// checkPipe refuses printing the whole data map: {{.}} / {{$}} anywhere (also as a function argument).
func checkPipe(p *parse.PipeNode) error {
	if p == nil {
		return nil
	}
	for _, c := range p.Cmds {
		for _, a := range c.Args {
			switch a := a.(type) {
			case *parse.DotNode:
				return errors.New("{{.}} is not allowed in email templates (SEC-26)")
			case *parse.VariableNode:
				if len(a.Ident) == 1 && a.Ident[0] == "$" {
					return errors.New("{{$}} is not allowed in email templates (SEC-26)")
				}
			case *parse.PipeNode:
				if err := checkPipe(a); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// mentionsLink: the pipeline refers to a link/token field in any way (field, chain, variable, string key).
func mentionsLink(p *parse.PipeNode) bool {
	if p == nil {
		return false
	}
	for _, c := range p.Cmds {
		for _, a := range c.Args {
			var idents []string
			switch a := a.(type) {
			case *parse.FieldNode:
				idents = a.Ident
			case *parse.VariableNode:
				idents = a.Ident
			case *parse.ChainNode:
				idents = a.Field
			case *parse.StringNode:
				idents = []string{a.Text}
			case *parse.PipeNode:
				if mentionsLink(a) {
					return true
				}
			}
			for _, id := range idents {
				if isLinkKey(id) {
					return true
				}
			}
		}
	}
	return false
}

func plainField(p *parse.PipeNode) bool {
	if len(p.Decl) > 0 || len(p.Cmds) != 1 || len(p.Cmds[0].Args) != 1 {
		return false
	}
	f, ok := p.Cmds[0].Args[0].(*parse.FieldNode)
	return ok && len(f.Ident) == 1
}

func okBefore(prev string) bool {
	if prev == "" {
		return true
	}
	if prev == unknownOut {
		return false
	}
	c := prev[len(prev)-1]
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '"' || c == '\'' || c == '>' || c == '('
}

func okAfter(next string) bool {
	if next == "" {
		return true
	}
	if next == unknownOut {
		return false
	}
	return strings.ContainsRune(" \t\r\n\"'<).,;!?", rune(next[0]))
}

// hostLikeRe finds schemeless host references such as www.evil.example/ or evil.example:8080/ (EXT3 H2).
var hostLikeRe = regexp.MustCompile(`(?i)((?:[a-z0-9-]+\.)+[a-z][a-z0-9-]*)(?::[0-9]+)?/`)

// foreignHostLike returns a schemeless host-like token of text that is not app.base_url's host ("" if none).
// Matches inside absolute URLs (already checked) and after a single '/' (a path segment) are ignored.
func foreignHostLike(text string, bu *url.URL) string {
	abs := absURLRe.FindAllStringIndex(text, -1)
	inAbs := func(i int) bool {
		for _, s := range abs {
			if i >= s[0] && i < s[1] {
				return true
			}
		}
		return false
	}
	for _, m := range hostLikeRe.FindAllStringSubmatchIndex(text, -1) {
		start := m[2]
		if inAbs(start) {
			continue
		}
		if start > 0 {
			c := text[start-1]
			if c == '.' || c == '-' || c == '_' || c == '@' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
				continue // part of a longer token (e-mail address, word)
			}
			if c == '/' && (start < 2 || text[start-2] != '/') {
				continue // a path segment, not //host
			}
		}
		host := text[m[2]:m[3]]
		if !strings.EqualFold(host, bu.Hostname()) {
			return host
		}
	}
	return ""
}
