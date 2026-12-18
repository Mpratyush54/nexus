/*
 * Post-build: render the landing page to static HTML inside dist/index.html so
 * crawlers and first paint get real content without running JavaScript.
 * Also adds the landing stylesheet, font preload and JSON-LD, and writes the
 * static legal pages (dist/privacy.html, dist/terms.html) and the Claude Code
 * memory guide (dist/claude-code-memory.html).
 */
import { existsSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { DESCRIPTION, DOWNLOAD_URL, FAQ, FEATURES, GITHUB_URL, LATEST_VERSION, SITE_URL } from '../src/landing/content'
import { LandingPage } from '../src/landing/LandingPage'
import { LEGAL_META, LegalPage, type LegalKind } from '../src/landing/legal'
import {
  MEMORY_FAQ,
  MEMORY_PAGE_DESCRIPTION,
  MEMORY_PAGE_H1,
  MEMORY_PAGE_MODIFIED_ISO,
  MEMORY_PAGE_PATH,
  MEMORY_PAGE_TITLE,
  MemoryPage,
} from '../src/landing/memory-page'

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const dist = path.join(root, 'dist')
const htmlPath = path.join(dist, 'index.html')
const shellPath = path.join(dist, 'spa.html')
const manifestPath = path.join(dist, '.vite', 'manifest.json')

type Chunk = { file: string; css?: string[]; imports?: string[]; isDynamicEntry?: boolean }
const manifest = JSON.parse(readFileSync(manifestPath, 'utf8')) as Record<string, Chunk>
const boot = manifest['src/landing/boot.ts']
if (!boot?.css?.length) throw new Error('prerender: landing boot chunk or its CSS is missing from the Vite manifest')

const fontFile = readdirSync(path.join(dist, 'assets')).find((f) => /^bricolage-grotesque-latin-wght-normal.*\.woff2$/.test(f))
if (!fontFile) throw new Error('prerender: display font not found in dist/assets')

const head = [
  `<link rel="preload" href="/assets/${fontFile}" as="font" type="font/woff2" crossorigin>`,
  ...boot.css.map((c) => `<link rel="stylesheet" href="/${c}">`),
  `<link rel="modulepreload" href="/${boot.file}">`,
]

const org = { '@type': 'Organization', '@id': `${SITE_URL}/#org`, name: 'Nexus', url: `${SITE_URL}/`, logo: `${SITE_URL}/pwa-512.png`, sameAs: [GITHUB_URL] }
const jsonLd = {
  '@context': 'https://schema.org',
  '@graph': [
    org,
    { '@type': 'WebSite', '@id': `${SITE_URL}/#website`, url: `${SITE_URL}/`, name: 'Nexus', publisher: { '@id': org['@id'] } },
    {
      '@type': 'SoftwareApplication',
      name: 'Nexus',
      description: DESCRIPTION,
      url: `${SITE_URL}/`,
      downloadUrl: DOWNLOAD_URL,
      operatingSystem: 'Windows, macOS',
      softwareVersion: LATEST_VERSION,
      featureList: FEATURES,
      applicationCategory: 'DeveloperApplication',
      image: `${SITE_URL}/og/nexus-og.png`,
      offers: { '@type': 'Offer', price: '0', priceCurrency: 'USD', description: 'Free plan' },
      publisher: { '@id': org['@id'] },
    },
    {
      '@type': 'FAQPage',
      mainEntity: FAQ.map((f) => ({ '@type': 'Question', name: f.q, acceptedAnswer: { '@type': 'Answer', text: f.a } })),
    },
  ],
}
// Keep "</script>" sequences out of the inline JSON.
head.push(`<script type="application/ld+json">${JSON.stringify(jsonLd).replace(/</g, '\u003c')}</script>`)

const markup = renderToStaticMarkup(createElement(LandingPage))
let html = readFileSync(htmlPath, 'utf8')
if (!html.includes('<div id="root"></div>')) throw new Error('prerender: #root placeholder not found')
// Keep the plain SPA shell (empty #root, no landing CSS or markup) for app
// routes. deploy/deploy-frontend.sh uploads it under each client route and as
// the S3 error document, so /app, /login, ... never carry the landing page.
writeFileSync(shellPath, html)
html = html.replace('</head>', `    ${head.join('\n    ')}\n  </head>`).replace('<div id="root"></div>', `<div id="root">${markup}</div>`)
writeFileSync(htmlPath, html)

// Static legal pages: the landing stylesheet (dark only, like the landing)
// and its small script (sticky nav only here), no React. deploy/deploy-frontend.sh uploads each one
// under its extensionless path (/privacy, /terms).
const esc = (t: string) => t.replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;')
const ldScript = (data: unknown) => `<script type="application/ld+json">${JSON.stringify(data).replace(/</g, '\\u003c')}</script>`

// One static page: the landing stylesheet (dark only, like the landing) and its
// small script (sticky nav, OS-aware download), no React.
function staticPage(o: { url: string; title: string; description: string; ogType: string; extraHead?: string[]; comment?: string; body: string }) {
  return `<!doctype html>
<html lang="en" class="nx-home">
  <head>
    <meta charset="UTF-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1.0, viewport-fit=cover" />
    <title>${esc(o.title)}</title>
    <meta name="description" content="${esc(o.description)}" />
    <link rel="canonical" href="${o.url}" />
    <meta name="robots" content="index, follow, max-image-preview:large" />
    <meta name="theme-color" content="#0c0e0d" />
    <meta name="color-scheme" content="dark" />
    <link rel="icon" type="image/svg+xml" href="/favicon.svg" />
    <link rel="icon" type="image/x-icon" href="/brand/nexus.ico" sizes="any" />
    <link rel="apple-touch-icon" href="/pwa-192.png" />
    <meta property="og:type" content="${o.ogType}" />
    <meta property="og:site_name" content="Nexus" />
    <meta property="og:url" content="${o.url}" />
    <meta property="og:title" content="${esc(o.title)}" />
    <meta property="og:description" content="${esc(o.description)}" />
    <meta property="og:image" content="${SITE_URL}/og/nexus-og.png" />
    <meta name="twitter:card" content="summary_large_image" />
    <meta name="twitter:title" content="${esc(o.title)}" />
    <meta name="twitter:description" content="${esc(o.description)}" />
    <meta name="twitter:image" content="${SITE_URL}/og/nexus-og.png" />
    ${[...head.filter((h) => !h.includes('ld+json')), ...(o.extraHead ?? [])].join('\n    ')}
  </head>
  <body>
    ${o.comment ? `${o.comment}\n    ` : ''}${o.body}
    <script type="module" src="/${boot.file}"></script>
  </body>
</html>
`
}

// Static legal pages. deploy/deploy-frontend.sh uploads each one under its
// extensionless path (/privacy, /terms); Caddy finds <path>.html itself.
const written: string[] = []
for (const kind of ['privacy', 'terms'] as LegalKind[]) {
  const meta = LEGAL_META[kind]
  const page = staticPage({
    url: `${SITE_URL}${meta.path}`,
    title: meta.title,
    description: meta.description,
    ogType: 'website',
    comment: `<!-- OWNER REVIEW REQUIRED: this ${meta.heading} is a plain-language draft written from what the code does. The owner must review the text (and have it checked if needed) before launch. Source: frontend/src/landing/legal.tsx -->`,
    body: renderToStaticMarkup(createElement(LegalPage, { kind })),
  })
  const out = path.join(dist, `${kind}.html`)
  writeFileSync(out, page)
  written.push(path.relative(root, out))
}

// The Claude Code memory guide (/claude-code-memory), with TechArticle,
// FAQPage and breadcrumb structured data.
{
  const url = `${SITE_URL}${MEMORY_PAGE_PATH}`
  const publisher = { '@type': 'Organization', name: 'Neural Nexus', url: `${SITE_URL}/`, logo: `${SITE_URL}/pwa-512.png` }
  const ld = {
    '@context': 'https://schema.org',
    '@graph': [
      {
        '@type': 'TechArticle',
        '@id': `${url}#article`,
        headline: MEMORY_PAGE_H1,
        name: MEMORY_PAGE_TITLE,
        description: MEMORY_PAGE_DESCRIPTION,
        url,
        mainEntityOfPage: url,
        inLanguage: 'en',
        image: `${SITE_URL}/og/nexus-og.png`,
        datePublished: MEMORY_PAGE_MODIFIED_ISO,
        dateModified: MEMORY_PAGE_MODIFIED_ISO,
        author: publisher,
        publisher,
        about: ['Claude Code memory', 'MCP memory server'],
      },
      {
        '@type': 'FAQPage',
        mainEntity: MEMORY_FAQ.map((f) => ({ '@type': 'Question', name: f.q, acceptedAnswer: { '@type': 'Answer', text: f.a } })),
      },
      {
        '@type': 'BreadcrumbList',
        itemListElement: [
          { '@type': 'ListItem', position: 1, name: 'Nexus', item: `${SITE_URL}/` },
          { '@type': 'ListItem', position: 2, name: 'Claude Code memory', item: url },
        ],
      },
    ],
  }
  const page = staticPage({
    url,
    title: MEMORY_PAGE_TITLE,
    description: MEMORY_PAGE_DESCRIPTION,
    ogType: 'article',
    extraHead: [`<meta property="article:modified_time" content="${MEMORY_PAGE_MODIFIED_ISO}" />`, ldScript(ld)],
    body: renderToStaticMarkup(createElement(MemoryPage)),
  })
  const out = path.join(dist, `${MEMORY_PAGE_PATH.slice(1)}.html`)
  writeFileSync(out, page)
  written.push(path.relative(root, out))
}

// The manifest is a build artefact only; don't publish it.
if (existsSync(path.dirname(manifestPath))) rmSync(path.dirname(manifestPath), { recursive: true, force: true })
console.log(`prerender: wrote ${path.relative(root, htmlPath)} (${(html.length / 1024).toFixed(1)} kB), ${path.relative(root, shellPath)} and ${written.join(', ')}`)
