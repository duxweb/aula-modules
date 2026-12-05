package service

import (
	"net/url"
	"strings"
	"testing"
)

func TestValidateFetchURLBlocksSSRF(t *testing.T) {
	blocked := []string{
		"file:///etc/passwd",
		"ftp://example.com/a.txt",
		"http://localhost/secret",
		"http://127.0.0.1:8080/admin",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/internal",
		"http://192.168.1.1/router",
		"http://[::1]/local",
		"http://metadata.internal/token",
	}
	for _, raw := range blocked {
		if _, err := ValidateFetchURL(raw); err == nil {
			t.Errorf("expected URL %q to be blocked", raw)
		}
	}
	allowed := []string{
		"https://example.com/docs",
		"http://93.184.216.34/page",
	}
	for _, raw := range allowed {
		if _, err := ValidateFetchURL(raw); err != nil {
			t.Errorf("expected URL %q to be allowed, got %v", raw, err)
		}
	}
}

func TestExtractHTMLToMarkdownArticle(t *testing.T) {
	raw := []byte(`<!DOCTYPE html>
<html lang="en">
<head>
  <title>Aula Knowledge Guide</title>
  <style>.nav { color: red; }</style>
</head>
<body>
  <nav><ul><li>Home</li><li>Pricing</li><li>Sign In</li></ul></nav>
  <aside>Advertisement banner click here</aside>
  <main>
    <article>
      <h1>Getting Started with Aula</h1>
      <p>Aula provides a modular Go admin framework with built-in full-text knowledge indexing for AI assistants.</p>
      <h2>Supported Formats</h2>
      <p>Read the <a href="/guide/chunking">chunking documentation</a> for detailed tuning options.</p>
      <table>
        <thead><tr><th>Format</th><th>Support</th></tr></thead>
        <tbody>
          <tr><td>Markdown</td><td>Native</td></tr>
          <tr><td>Excel QA</td><td>Structured</td></tr>
        </tbody>
      </table>
      <h2>Example Code</h2>
      <pre><code class="language-go">fmt.Println("hello aula")</code></pre>
    </article>
  </main>
  <footer>Copyright 2026 Example Corp. All rights reserved.</footer>
  <script>window.__tracker = true;</script>
</body>
</html>`)

	pageURL, _ := url.Parse("https://docs.example.com/intro")
	title, md, err := ExtractHTMLToMarkdown(raw, pageURL)
	if err != nil {
		t.Fatalf("ExtractHTMLToMarkdown returned error: %v", err)
	}
	if !strings.Contains(title, "Aula Knowledge Guide") && !strings.Contains(title, "Getting Started") {
		t.Errorf("unexpected title: %q", title)
	}
	if strings.Contains(md, "Advertisement banner") || strings.Contains(md, "__tracker") {
		t.Errorf("expected boilerplate/script to be stripped, got:\n%s", md)
	}
	for _, want := range []string{
		"Supported Formats",
		"https://docs.example.com/guide/chunking",
		"| Markdown |",
		"| Excel QA |",
		`fmt.Println("hello aula")`,
	} {
		if !strings.Contains(md, want) {
			t.Errorf("expected markdown to contain %q, got:\n%s", want, md)
		}
	}
}

func TestExtractHTMLToMarkdownFallback(t *testing.T) {
	raw := []byte(`<html><body><h2>FAQ</h2><p>Quick answer for knowledge base.</p></body></html>`)
	_, md, err := ExtractHTMLToMarkdown(raw, nil)
	if err != nil {
		t.Fatalf("expected fallback extraction to succeed, got %v", err)
	}
	if !strings.Contains(md, "FAQ") || !strings.Contains(md, "Quick answer") {
		t.Errorf("unexpected fallback markdown: %q", md)
	}
}

func TestExtractHTMLToMarkdownJSShell(t *testing.T) {
	raw := []byte(`<!DOCTYPE html>
<html>
<head><title>SPA App</title></head>
<body>
  <div id="root"></div>
  <noscript>You need to enable JavaScript to run this app.</noscript>
  <script src="/static/bundle.js"></script>
</body>
</html>`)
	_, _, err := ExtractHTMLToMarkdown(raw, nil)
	if err == nil {
		t.Fatal("expected error for JS-only SPA shell, got nil")
	}
	if !strings.Contains(err.Error(), "JavaScript") {
		t.Errorf("expected JavaScript hint in error, got: %v", err)
	}
}
