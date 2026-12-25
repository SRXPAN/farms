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
      --bg: #F3F5F8;
      --surface: #FFFFFF;
      --surface-hover: #EAEEF3;
      --surface-lead: #F8FCFD;
      --text: #14171D;
      --muted: #525E70;
      --border: #DFE4EC;
      --border-strong: #C6CFD9;
      --accent: #0E7490;
      --accent-ink: #0B5E75;
      --accent-soft: #E3F3F7;
      --focus: #0E7490;
      --shadow: 0 1px 2px rgb(16 20 28 / 4%), 0 4px 12px rgb(16 20 28 / 4%);
      --shadow-lead: 0 2px 6px rgb(14 116 144 / 8%), 0 8px 20px rgb(16 20 28 / 6%);
    }
    @media (prefers-color-scheme: dark) {
      :root {
        --bg: #13161C;
        --surface: #1B1F27;
        --surface-hover: #232833;
        --surface-lead: #19262E;
        --text: #EDF0F5;
        --muted: #98A3B3;
        --border: #29303B;
        --border-strong: #394352;
        --accent: #5ED3DF;
        --accent-ink: #5ED3DF;
        --accent-soft: #142F38;
        --focus: #5ED3DF;
        --shadow: 0 1px 2px rgb(0 0 0 / 28%), 0 4px 14px rgb(0 0 0 / 24%);
        --shadow-lead: 0 2px 8px rgb(0 0 0 / 34%), 0 8px 22px rgb(94 211 223 / 8%);
      }
    }
    *, *::before, *::after { box-sizing: border-box; }
    body {
      margin: 0;
      min-height: 100vh;
      min-height: 100dvh;
      background-color: var(--bg);
      background-image: radial-gradient(640px 260px at 50% 0, color-mix(in srgb, var(--accent) 8%, transparent), transparent 70%);
      color: var(--text);
      font-family: system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
      font-size: 1rem;
      font-variant-numeric: tabular-nums;
      line-height: 1.5;
      -webkit-font-smoothing: antialiased;
      display: flex;
      justify-content: center;
      padding: clamp(1.5rem, 5vw, 3rem) 1rem 2.25rem;
    }
    main {
      width: 100%;
      max-width: 520px;
      display: flex;
      flex-direction: column;
      align-items: center;
    }
    header {
      width: 100%;
      text-align: center;
      margin-bottom: 1.75rem;
    }
    .avatar {
      width: 64px;
      height: 64px;
      margin: 0 auto 0.9rem;
      border-radius: 16px;
      background: linear-gradient(180deg, var(--surface) 0%, var(--accent-soft) 100%);
      border: 1px solid color-mix(in srgb, var(--accent) 30%, var(--border-strong));
      box-shadow: var(--shadow);
      color: var(--accent-ink);
      display: flex;
      align-items: center;
      justify-content: center;
      font-size: 1.5rem;
      font-weight: 700;
      letter-spacing: -0.025em;
    }
    h1 {
      margin: 0;
      font-size: clamp(1.5rem, 3.2vw, 1.875rem);
      font-weight: 700;
      line-height: 1.15;
      letter-spacing: -0.025em;
      overflow-wrap: anywhere;
    }
    .niche {
      margin: 0.45rem auto 0;
      max-width: 46ch;
      color: var(--muted);
      font-size: 0.875rem;
      line-height: 1.45;
      overflow-wrap: anywhere;
    }
    .links-nav {
      width: 100%;
    }
    .links {
      list-style: none;
      margin: 0;
      padding: 0;
      width: 100%;
      display: flex;
      flex-direction: column;
      gap: 0.75rem;
    }
    .card {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 0.875rem;
      width: 100%;
      min-height: 56px;
      padding: 0.9rem 1.05rem;
      background-color: var(--surface);
      border: 1px solid var(--border);
      border-radius: 12px;
      box-shadow: var(--shadow);
      color: inherit;
      text-decoration: none;
      transition: transform 160ms cubic-bezier(0.22, 1, 0.36, 1), background-color 160ms cubic-bezier(0.22, 1, 0.36, 1), border-color 160ms cubic-bezier(0.22, 1, 0.36, 1);
    }
    .card:hover {
      background-color: var(--surface-hover);
      border-color: var(--border-strong);
      transform: translateY(-1px);
    }
    .card:active {
      transform: translateY(0);
    }
    .card:focus-visible {
      outline: 2px solid var(--focus);
      outline-offset: 2px;
    }
    li:first-child .card {
      background-color: var(--surface-lead);
      border-color: color-mix(in srgb, var(--accent) 44%, var(--border));
      box-shadow: var(--shadow-lead);
    }
    li:first-child .card:hover {
      background-color: var(--accent-soft);
      border-color: var(--accent);
    }
    .card-body {
      flex: 1 1 auto;
      min-width: 0;
    }
    .card-top {
      display: flex;
      align-items: baseline;
      justify-content: space-between;
      flex-wrap: wrap;
      gap: 0.35rem 0.65rem;
    }
    .card-title {
      font-weight: 600;
      font-size: 1rem;
      line-height: 1.35;
      overflow-wrap: anywhere;
    }
    .badge {
      flex-shrink: 0;
      padding: 0.1rem 0.45rem;
      border-radius: 5px;
      background: var(--accent-soft);
      border: 1px solid color-mix(in srgb, var(--accent) 22%, transparent);
      color: var(--accent-ink);
      font-size: 0.8125rem;
      font-weight: 600;
      line-height: 1.3;
    }
    .card-desc {
      margin: 0.3rem 0 0;
      color: var(--muted);
      font-size: 0.875rem;
      line-height: 1.45;
      overflow-wrap: anywhere;
    }
    .card-arrow {
      flex-shrink: 0;
      color: var(--muted);
      display: inline-flex;
      align-items: center;
      transition: transform 160ms cubic-bezier(0.22, 1, 0.36, 1), color 160ms cubic-bezier(0.22, 1, 0.36, 1);
    }
    li:first-child .card .card-arrow,
    .card:hover .card-arrow {
      color: var(--accent-ink);
    }
    .card:hover .card-arrow {
      transform: translateX(2px);
    }
    .empty {
      color: var(--muted);
      font-size: 0.875rem;
      text-align: center;
      margin: 1.5rem 0;
    }
    footer {
      margin-top: 2rem;
      color: var(--muted);
      font-size: 0.8125rem;
      text-align: center;
    }
    @media (max-width: 420px) {
      body { padding: 1.25rem 0.875rem 2rem; }
      .card { padding: 0.85rem 0.95rem; gap: 0.75rem; }
    }
    @media (prefers-reduced-motion: reduce) {
      *, *::before, *::after {
        transition-duration: 0.001ms !important;
        animation-duration: 0.001ms !important;
      }
      .card:hover,
      .card:hover .card-arrow {
        transform: none;
      }
    }
  </style>
</head>
<body>
  <main data-brand="{{.BrandSlug}}">
    <header>
      <div class="avatar" aria-hidden="true">{{.Initial}}</div>
      <h1>{{.BrandName}}</h1>
      {{if .Niche}}<p class="niche">{{.Niche}}</p>{{end}}
    </header>
    {{if .Offers}}
    <nav class="links-nav" aria-label="{{.BrandName}} links">
      <ul class="links">
        {{range .Offers}}
        <li>
          <a class="card" href="{{.URL}}" target="_blank" rel="noopener noreferrer sponsored">
            <div class="card-body">
              <div class="card-top">
                <span class="card-title">{{.Title}}</span>
                {{if .Badge}}<span class="badge">{{.Badge}}</span>{{end}}
              </div>
              {{if .Description}}<p class="card-desc">{{.Description}}</p>{{end}}
            </div>
            <span class="card-arrow" aria-hidden="true"><svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><path d="M6 3.5L10.5 8L6 12.5"/></svg></span>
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
