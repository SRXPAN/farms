package biopage

import "html/template"

// pageData holds sanitized, template-ready fields for a brand's bio page.
// html/template automatically escapes every string field in HTML and attribute contexts.
type pageData struct {
	Language  string
	BrandName string
	BrandSlug string
	Niche     string
	Initial   string
	Year      int
	Offers    []offerView
}

type offerView struct {
	Title       string
	Description string
	URL         string
	Badge       string
}

var pageTmpl = template.Must(template.New("biopage").Parse(`<!DOCTYPE html>
<html lang="{{.Language}}">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <meta name="color-scheme" content="light dark">
  <meta name="referrer" content="no-referrer-when-downgrade">
  <title>{{.BrandName}}</title>
  <style>
    :root {
      --bg: #f6f7f9;
      --surface: #ffffff;
      --surface-hover: #f0f3f7;
      --text: #111827;
      --muted: #4b5563;
      --border: #e5e7eb;
      --accent: #111827;
      --accent-text: #ffffff;
      --badge-bg: #eef2ff;
      --badge-text: #3730a3;
      --shadow: 0 2px 8px rgba(17, 24, 39, 0.06);
    }
    @media (prefers-color-scheme: dark) {
      :root {
        --bg: #0b0f17;
        --surface: #131a26;
        --surface-hover: #1b2434;
        --text: #f3f4f6;
        --muted: #9ca3af;
        --border: #263145;
        --accent: #f3f4f6;
        --accent-text: #0b0f17;
        --badge-bg: #1e293b;
        --badge-text: #93c5fd;
        --shadow: 0 2px 10px rgba(0, 0, 0, 0.35);
      }
    }
    *, *::before, *::after { box-sizing: border-box; }
    body {
      margin: 0;
      min-height: 100vh;
      background: var(--bg);
      color: var(--text);
      font-family: system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
      line-height: 1.5;
      display: flex;
      justify-content: center;
      padding: 2rem 1rem 2.5rem;
    }
    main {
      width: 100%;
      max-width: 540px;
      display: flex;
      flex-direction: column;
      align-items: center;
    }
    header {
      text-align: center;
      margin-bottom: 1.5rem;
    }
    .avatar {
      width: 72px;
      height: 72px;
      margin: 0 auto 0.85rem;
      border-radius: 50%;
      background: var(--accent);
      color: var(--accent-text);
      display: flex;
      align-items: center;
      justify-content: center;
      font-size: 1.75rem;
      font-weight: 700;
      letter-spacing: -0.02em;
    }
    h1 {
      margin: 0;
      font-size: 1.5rem;
      font-weight: 700;
      letter-spacing: -0.01em;
    }
    .niche {
      margin: 0.3rem 0 0;
      color: var(--muted);
      font-size: 0.95rem;
    }
    .links {
      list-style: none;
      margin: 0;
      padding: 0;
      width: 100%;
      display: flex;
      flex-direction: column;
      gap: 0.85rem;
    }
    .card {
      display: block;
      width: 100%;
      min-height: 52px;
      padding: 0.95rem 1.15rem;
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: 14px;
      box-shadow: var(--shadow);
      color: inherit;
      text-decoration: none;
      transition: transform 0.12s ease, background-color 0.12s ease;
    }
    .card:hover { background: var(--surface-hover); transform: translateY(-1px); }
    .card:focus-visible { outline: 3px solid var(--badge-text); outline-offset: 2px; }
    .card-top { display: flex; align-items: center; justify-content: space-between; gap: 0.75rem; }
    .card-title { font-weight: 600; font-size: 1rem; overflow-wrap: anywhere; }
    .badge {
      flex-shrink: 0;
      padding: 0.18rem 0.55rem;
      border-radius: 999px;
      background: var(--badge-bg);
      color: var(--badge-text);
      font-size: 0.75rem;
      font-weight: 600;
    }
    .card-desc { margin: 0.35rem 0 0; color: var(--muted); font-size: 0.88rem; overflow-wrap: anywhere; }
    .empty { color: var(--muted); font-size: 0.95rem; text-align: center; margin: 1.5rem 0; }
    footer { margin-top: 2rem; color: var(--muted); font-size: 0.8rem; text-align: center; }
  </style>
</head>
<body>
  <main>
    <header>
      <div class="avatar" aria-hidden="true">{{.Initial}}</div>
      <h1>{{.BrandName}}</h1>
      {{if .Niche}}<p class="niche">{{.Niche}}</p>{{end}}
    </header>
    {{if .Offers}}
    <nav aria-label="{{.BrandName}} links" style="width:100%">
      <ul class="links">
        {{range .Offers}}
        <li>
          <a class="card" href="{{.URL}}" target="_blank" rel="noopener noreferrer sponsored">
            <div class="card-top">
              <span class="card-title">{{.Title}}</span>
              {{if .Badge}}<span class="badge">{{.Badge}}</span>{{end}}
            </div>
            {{if .Description}}<p class="card-desc">{{.Description}}</p>{{end}}
          </a>
        </li>
        {{end}}
      </ul>
    </nav>
    {{else}}
    <p class="empty">No active links available yet.</p>
    {{end}}
    <footer>&copy; {{.Year}} {{.BrandName}}</footer>
  </main>
</body>
</html>
`))
