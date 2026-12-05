package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
)

const maxWebFetchBytes = 5 << 20 // 5 MiB

// ValidateFetchURL rejects non-HTTP(S) schemes and private/loopback/link-local hosts.
func ValidateFetchURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("invalid url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("only http and https URLs are allowed")
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return nil, errors.New("url host is required")
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return nil, errors.New("private or local hosts are not allowed")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if isBlockedAddr(addr) {
			return nil, errors.New("private or loopback IP addresses are not allowed")
		}
	}
	return u, nil
}

func isBlockedAddr(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified()
}

func safeHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, errors.New("host resolved to no IP addresses")
			}
			for _, ip := range ips {
				if isBlockedAddr(ip) {
					return nil, errors.New("target resolved to a blocked private or loopback IP")
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
		},
	}
	return &http.Client{
		Timeout:   15 * time.Second,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if _, err := ValidateFetchURL(req.URL.String()); err != nil {
				return err
			}
			return nil
		},
	}
}

// FetchWebPage fetches a public web page safely and extracts clean Markdown preserving headings.
func FetchWebPage(ctx context.Context, rawURL string) (string, string, error) {
	parsed, err := ValidateFetchURL(rawURL)
	if err != nil {
		return "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", "Aula-Knowledge-Bot/1.0")
	req.Header.Set("Accept", "text/html, text/markdown, text/plain;q=0.9, */*;q=0.1")

	resp, err := safeHTTPClient().Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("fetch failed with HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxWebFetchBytes+1))
	if err != nil {
		return "", "", err
	}
	if len(body) > maxWebFetchBytes {
		return "", "", errors.New("page exceeds 5 MiB size limit")
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/plain") || strings.Contains(ct, "text/markdown") {
		title := parsed.Host + parsed.Path
		return strings.TrimSuffix(title, "/"), string(body), nil
	}
	title, md := htmlToMarkdown(body)
	if title == "" {
		title = parsed.Host + parsed.Path
	}
	if strings.TrimSpace(md) == "" {
		return "", "", errors.New("no readable text extracted from page")
	}
	return title, md, nil
}

func htmlToMarkdown(raw []byte) (string, string) {
	doc, err := html.Parse(strings.NewReader(string(raw)))
	if err != nil {
		return "", strings.TrimSpace(string(raw))
	}
	var title string
	var b strings.Builder

	skipTags := map[string]bool{
		"script": true, "style": true, "noscript": true, "svg": true,
		"nav": true, "footer": true, "aside": true, "iframe": true, "head": true,
	}

	var findTitle func(*html.Node)
	findTitle = func(n *html.Node) {
		if title != "" {
			return
		}
		if n.Type == html.ElementNode && n.Data == "title" && n.FirstChild != nil {
			title = strings.TrimSpace(n.FirstChild.Data)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			findTitle(c)
		}
	}
	findTitle(doc)

	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && skipTags[n.Data] {
			return
		}
		if n.Type == html.TextNode {
			t := strings.Join(strings.Fields(n.Data), " ")
			if t != "" {
				if b.Len() > 0 {
					last := b.String()[b.Len()-1]
					if last != '\n' && last != ' ' {
						b.WriteByte(' ')
					}
				}
				b.WriteString(t)
			}
			return
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "h1", "h2", "h3", "h4", "h5", "h6":
				lvl := int(n.Data[1] - '0')
				b.WriteString("\n\n" + strings.Repeat("#", lvl) + " ")
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c)
				}
				b.WriteString("\n\n")
				return
			case "p", "div", "section", "article", "tr":
				b.WriteString("\n")
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c)
				}
				b.WriteString("\n")
				return
			case "li":
				b.WriteString("\n- ")
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c)
				}
				return
			case "br":
				b.WriteByte('\n')
				return
			case "pre":
				b.WriteString("\n```\n")
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c)
				}
				b.WriteString("\n```\n")
				return
			case "blockquote":
				b.WriteString("\n> ")
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c)
				}
				b.WriteString("\n")
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return title, cleanText(b.String(), true)
}
