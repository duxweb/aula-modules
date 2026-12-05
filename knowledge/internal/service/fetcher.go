package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/base"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/commonmark"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/strikethrough"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/table"
	"github.com/duxweb/aula"
	trafilatura "github.com/markusmobius/go-trafilatura"
	"golang.org/x/net/html"
)

const maxWebFetchBytes = 5 << 20 // 5 MiB

// ValidateFetchURL rejects non-HTTP(S) schemes and private/loopback/link-local hosts.
func ValidateFetchURL(rawURL string) (*url.URL, error) {
	return aula.ValidatePublicURL(rawURL)
}

func safeHTTPClient() *http.Client {
	return aula.SafeHTTPClient()
}

func fetchStaticHTML(ctx context.Context, parsed *url.URL) (string, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; Aula-Knowledge-Bot/1.0)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/markdown,text/plain;q=0.9,*/*;q=0.1")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	resp, err := safeHTTPClient().Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", nil, fmt.Errorf("fetch failed with HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxWebFetchBytes+1))
	if err != nil {
		return "", nil, err
	}
	if len(body) > maxWebFetchBytes {
		return "", nil, errors.New("page exceeds 5 MiB size limit")
	}
	return strings.ToLower(resp.Header.Get("Content-Type")), body, nil
}

// FetchWebPage fetches a public web page safely and extracts clean AI-ready Markdown.
func FetchWebPage(ctx context.Context, rawURL string) (string, string, error) {
	parsed, err := ValidateFetchURL(rawURL)
	if err != nil {
		return "", "", err
	}
	ct, body, err := fetchStaticHTML(ctx, parsed)
	if err != nil {
		return "", "", err
	}
	if strings.Contains(ct, "text/plain") || strings.Contains(ct, "text/markdown") {
		title := strings.TrimSuffix(parsed.Host+parsed.Path, "/")
		return title, string(body), nil
	}
	title, md, err := ExtractHTMLToMarkdown(body, parsed)
	if err != nil {
		return "", "", err
	}
	if title == "" {
		title = strings.TrimSuffix(parsed.Host+parsed.Path, "/")
	}
	return title, md, nil
}

func newMarkdownConverter() *converter.Converter {
	return converter.NewConverter(
		converter.WithPlugins(
			base.NewBasePlugin(),
			commonmark.NewCommonmarkPlugin(),
			table.NewTablePlugin(table.WithHeaderPromotion(true)),
			strikethrough.NewStrikethroughPlugin(),
		),
	)
}

// ExtractHTMLToMarkdown extracts main article content using go-trafilatura and converts it
// to clean GFM Markdown via html-to-markdown/v2, falling back to cleaned full-body conversion.
func ExtractHTMLToMarkdown(raw []byte, pageURL *url.URL) (string, string, error) {
	conv := newMarkdownConverter()
	var convOpts []converter.ConvertOptionFunc
	if pageURL != nil && pageURL.Scheme != "" && pageURL.Host != "" {
		convOpts = append(convOpts, converter.WithDomain(pageURL.Scheme+"://"+pageURL.Host))
	}

	var title string
	var md string

	res, err := trafilatura.Extract(bytes.NewReader(raw), trafilatura.Options{
		OriginalURL:     pageURL,
		EnableFallback:  true,
		ExcludeComments: true,
		ExcludeTables:   false,
		IncludeLinks:    true,
	})
	if err == nil && res != nil {
		title = strings.TrimSpace(res.Metadata.Title)
		if res.ContentNode != nil {
			if out, convErr := conv.ConvertNode(res.ContentNode, convOpts...); convErr == nil {
				md = string(out)
			}
		}
		if strings.TrimSpace(md) == "" && strings.TrimSpace(res.ContentText) != "" {
			md = res.ContentText
		}
	}

	if title == "" {
		title = extractHTMLTitle(raw)
	}

	if strings.TrimSpace(md) == "" {
		if fallback, fbErr := fallbackHTMLToMarkdown(raw, conv, convOpts); fbErr == nil {
			md = fallback
		}
	}

	md = cleanText(md, true)
	if strings.TrimSpace(md) == "" || isOnlyJSNotice(raw, md) {
		if looksLikeJSShell(raw) || isOnlyJSNotice(raw, md) {
			return title, "", errors.New("page appears to require JavaScript rendering; no static text content found")
		}
		return title, "", errors.New("no readable text extracted from page")
	}
	return title, md, nil
}

func extractHTMLTitle(raw []byte) string {
	doc, err := html.Parse(bytes.NewReader(raw))
	if err != nil {
		return ""
	}
	var title string
	var find func(*html.Node)
	find = func(n *html.Node) {
		if title != "" {
			return
		}
		if n.Type == html.ElementNode && n.Data == "title" && n.FirstChild != nil {
			title = strings.TrimSpace(n.FirstChild.Data)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			find(c)
		}
	}
	find(doc)
	return title
}

func fallbackHTMLToMarkdown(raw []byte, conv *converter.Converter, convOpts []converter.ConvertOptionFunc) (string, error) {
	doc, err := html.Parse(bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	skipTags := map[string]bool{
		"script": true, "style": true, "noscript": true, "svg": true,
		"nav": true, "footer": true, "aside": true, "iframe": true, "head": true,
	}
	var prune func(*html.Node)
	prune = func(n *html.Node) {
		for c := n.FirstChild; c != nil; {
			next := c.NextSibling
			if c.Type == html.ElementNode && skipTags[c.Data] {
				n.RemoveChild(c)
			} else {
				prune(c)
			}
			c = next
		}
	}
	prune(doc)
	out, err := conv.ConvertNode(doc, convOpts...)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func isOnlyJSNotice(raw []byte, md string) bool {
	trimmed := strings.TrimSpace(md)
	if trimmed == "" || len([]rune(trimmed)) > 200 {
		return false
	}
	if !looksLikeJSShell(raw) {
		return false
	}
	lower := strings.ToLower(trimmed)
	for _, phrase := range []string{
		"enable javascript",
		"javascript is required",
		"javascript to run",
		"requires javascript",
		"需要启用 javascript",
		"开启 javascript",
	} {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

func looksLikeJSShell(raw []byte) bool {
	lower := strings.ToLower(string(raw))
	markers := []string{
		`id="root"`, `id='root'`,
		`id="app"`, `id='app'`,
		`id="__next"`, `id="__nuxt"`,
		`enable javascript`, `javascript is required`, `javascript to run`, `需要启用 javascript`, `开启 javascript`,
	}
	for _, m := range markers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}

// htmlFileParser implements rag.Parser for uploaded .html/.htm files using ExtractHTMLToMarkdown.
type htmlFileParser struct{}

func (htmlFileParser) Parse(_ context.Context, _ string, data []byte) (string, error) {
	title, md, err := ExtractHTMLToMarkdown(data, nil)
	if err != nil {
		return "", err
	}
	if title != "" && !strings.HasPrefix(strings.TrimSpace(md), "#") {
		return "# " + title + "\n\n" + md, nil
	}
	return md, nil
}
