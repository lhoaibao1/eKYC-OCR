package server

import (
	"bytes"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Campaign content is written in a rich-text editor (owner, 2026-09-30: images, links, tables / boxes, alignment).
// What comes back is HTML, so it is rebuilt from an allow-list before it is stored: only formatting tags, links to
// http(s)/mailto/in-app addresses, images from our own store or https, and text-align. Scripts, event handlers,
// styles other than alignment, iframes and anything unknown are dropped (their text is kept).

var richAllowed = map[atom.Atom]map[string]bool{
	atom.P: {"style": true}, atom.Br: {}, atom.Strong: {}, atom.B: {}, atom.Em: {}, atom.I: {}, atom.U: {}, atom.S: {},
	atom.H2: {"style": true}, atom.H3: {"style": true}, atom.H4: {"style": true},
	atom.Ul: {}, atom.Ol: {"start": true}, atom.Li: {"style": true}, atom.Blockquote: {}, atom.Hr: {},
	atom.A: {"href": true, "target": true, "rel": true}, atom.Img: {"src": true, "alt": true, "title": true},
	atom.Table: {}, atom.Colgroup: {}, atom.Col: {}, atom.Thead: {}, atom.Tbody: {}, atom.Tr: {},
	atom.Th: {"colspan": true, "rowspan": true, "style": true}, atom.Td: {"colspan": true, "rowspan": true, "style": true},
	atom.Code: {}, atom.Pre: {}, atom.Mark: {},
}

var (
	alignOnly = regexp.MustCompile(`^\s*text-align:\s*(left|center|right|justify)\s*;?\s*$`)
	smallInt  = regexp.MustCompile(`^[1-9][0-9]?$`)
)

func safeHref(v string) bool {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "//") {
		return true
	}
	u, err := url.Parse(v)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http" || u.Scheme == "mailto") && (u.Scheme == "mailto" || u.Host != "")
}

func safeImg(v string) bool {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "/api/v1/campaign-art/") {
		return true
	}
	u, err := url.Parse(v)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

func isRichHTML(s string) bool { return strings.HasPrefix(strings.TrimSpace(s), "<") }

// sanitizeRich returns the allowed part of s. Plain text (older content) is returned unchanged.
func sanitizeRich(s string) string {
	if !isRichHTML(s) {
		return s
	}
	ctx := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(s), ctx)
	if err != nil {
		return ""
	}
	var buf bytes.Buffer
	for _, n := range nodes {
		writeRich(&buf, n)
	}
	return strings.TrimSpace(buf.String())
}

func writeRich(buf *bytes.Buffer, n *html.Node) {
	switch n.Type {
	case html.TextNode:
		buf.WriteString(html.EscapeString(n.Data))
		return
	case html.ElementNode:
	default:
		return
	}
	if n.DataAtom == atom.Script || n.DataAtom == atom.Style || n.DataAtom == atom.Iframe || n.DataAtom == atom.Object || n.DataAtom == atom.Embed {
		return // dropped with their content
	}
	allowed, ok := richAllowed[n.DataAtom]
	if !ok { // unknown wrapper: keep what is inside
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			writeRich(buf, c)
		}
		return
	}
	var attrs []html.Attribute
	for _, a := range n.Attr {
		k := strings.ToLower(a.Key)
		if !allowed[k] {
			continue
		}
		switch k {
		case "style":
			if !alignOnly.MatchString(a.Val) {
				continue
			}
		case "href":
			if !safeHref(a.Val) {
				continue
			}
		case "src":
			if !safeImg(a.Val) {
				continue
			}
		case "target":
			a.Val = "_blank"
		case "rel":
			a.Val = "noopener noreferrer nofollow"
		case "colspan", "rowspan", "start":
			if !smallInt.MatchString(a.Val) {
				continue
			}
		}
		attrs = append(attrs, html.Attribute{Key: k, Val: a.Val})
	}
	if n.DataAtom == atom.Img {
		hasSrc := false
		for _, a := range attrs {
			hasSrc = hasSrc || a.Key == "src"
		}
		if !hasSrc {
			return
		}
	}
	if n.DataAtom == atom.A {
		attrs = append(attrs, html.Attribute{Key: "rel", Val: "noopener noreferrer nofollow"})
	}
	buf.WriteByte('<')
	buf.WriteString(n.DataAtom.String())
	seen := map[string]bool{}
	for _, a := range attrs {
		if seen[a.Key] {
			continue
		}
		seen[a.Key] = true
		buf.WriteByte(' ')
		buf.WriteString(a.Key)
		buf.WriteString(`="`)
		buf.WriteString(html.EscapeString(a.Val))
		buf.WriteByte('"')
	}
	buf.WriteByte('>')
	if n.DataAtom == atom.Br || n.DataAtom == atom.Hr || n.DataAtom == atom.Img || n.DataAtom == atom.Col {
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		writeRich(buf, c)
	}
	buf.WriteString("</")
	buf.WriteString(n.DataAtom.String())
	buf.WriteByte('>')
}

// uploadContentImage: POST /campaigns/{id}/content-image (multipart "file") — one picture for the content editor.
func (s *Server) uploadContentImage(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	if _, ok := s.campaignForOffer(w, r); !ok || !s.parseArtForm(w, r) {
		return
	}
	files := r.MultipartForm.File["file"]
	if len(files) != 1 {
		platformhttp.WriteError(w, r, http.StatusBadRequest, "validation", "send one image")
		return
	}
	art, _, err := s.storeArt(files[0], false)
	if err != nil {
		artError(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, map[string]string{"url": art.URL})
}
