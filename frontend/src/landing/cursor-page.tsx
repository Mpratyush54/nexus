import { ArrowLeft, ArrowRight, ChevronDown, Download } from 'lucide-react'
import type { ReactNode } from 'react'
import { CURSOR_PAGE_PATH, DEMO_PATH, DOWNLOAD_URL, MAC_DOWNLOAD_URL, MEMORY_PAGE_PATH } from './content'
import { DataBox } from './LandingPage'
import { StaticHeader } from './legal'
import { SiteFooter } from './SiteFooter'

/*
 * /cursor-vs-claude-code: what each tool is, where it runs, how each keeps
 * instructions and memory, when to pick which, and how to use both on one
 * project. Rendered to static HTML by scripts/prerender.tsx (no React in the
 * browser), like /claude-code-memory.
 *
 * Every claim about Cursor (now Grok Build) or Claude Code comes from that
 * product's own pages, read on CURSOR_PAGE_CHECKED (links in SOURCES). Where a
 * page says nothing, the table says so. Claims about Nexus come from the
 * homepage, /privacy and llms.txt only. Cursor's docs and pricing moved to
 * grok.com on 30 November 2026; re-check SOURCES before editing.
 */

export { CURSOR_PAGE_PATH }
// ≤60 and ≤160 characters (tests/landing.test.tsx checks both).
export const CURSOR_PAGE_TITLE = 'Cursor vs Claude Code: when to use each, and both'
export const CURSOR_PAGE_DESCRIPTION =
  'Cursor (now Grok Build) vs Claude Code: where each runs, models, rules files, MCP and price, when to pick each, and how to use both on one project.'
export const CURSOR_PAGE_H1 = 'Cursor vs Claude Code: when to use each, and how to use both'
// The day the facts below were last checked against their sources.
export const CURSOR_PAGE_CHECKED = '19 December 2026'
export const CURSOR_PAGE_MODIFIED_ISO = '2026-12-19'

export const SOURCES = {
  cursorHome: 'https://cursor.com/',
  rename: 'https://grok.com/news/cursor-is-now-grok-build',
  rules: 'https://docs.grok.com/build/agents-window/rules',
  mcp: 'https://docs.grok.com/build/agents-window/mcp',
  terminal: 'https://docs.grok.com/build/overview',
  grokPricing: 'https://grok.com/pricing',
  claudeOverview: 'https://code.claude.com/docs/en/overview',
  claudeVsCode: 'https://code.claude.com/docs/en/vs-code',
  claudeMemory: 'https://code.claude.com/docs/en/memory',
  claudePricing: 'https://claude.com/pricing',
}

// The opening answer: plain text, first on the page, also the Article description.
export const CURSOR_PAGE_LEDE =
  'Cursor is an AI code editor that lets you choose models from several labs; since 30 November 2026 it is called Grok Build. Claude Code is Anthropic’s coding agent: it runs in your terminal, in your editor (Cursor included), in a desktop app and in the browser, using Claude models. Pick Cursor if you want to work inside an editor and switch between models. Pick Claude Code if you want an agent you can script, run in CI and start from any of those places. Many developers use both, and what they don’t share by default is memory.'

export const COMPARE_COLUMNS = ['Cursor (now Grok Build)', 'Claude Code'] as const

export const COMPARE_ROWS: { row: string; cells: [string, string] }[] = [
  {
    row: 'What it is',
    cells: [
      'An AI code editor (IDE) with a built-in agent. It is now the Grok Build desktop app, with a companion terminal app run as the grok command.',
      'Anthropic’s agentic coding tool. It reads your codebase, edits files, runs commands and works with git.',
    ],
  },
  {
    row: 'Where it runs',
    cells: [
      'The desktop app (the homepage offers a macOS download). The grok terminal app runs on macOS and Linux, and on Windows through PowerShell or WSL. Agents can also work in Slack and review pull requests in GitHub.',
      'A terminal CLI (macOS, Linux, WSL and Windows), an extension for VS Code and editors built on it (Cursor included), a JetBrains plugin, a desktop app for macOS and Windows, and the browser at claude.ai/code.',
    ],
  },
  {
    row: 'Models',
    cells: [
      'Models from OpenAI, Anthropic, Gemini, SpaceXAI and Cursor. In Grok Build, third-party models are billed separately, at API list prices.',
      'Claude models, through Anthropic or through Amazon Bedrock, Google Cloud or Microsoft Foundry.',
    ],
  },
  {
    row: 'Project instructions',
    cells: [
      'Project rules in .cursor/rules (.mdc files, kept in version control), AGENTS.md in the project root and subfolders, and global User Rules.',
      'CLAUDE.md files, or a repository’s AGENTS.md in place of CLAUDE.md. Skills and hooks for repeatable workflows.',
    ],
  },
  {
    row: 'Memory between sessions',
    cells: [
      'Not stated. The rules docs describe rules as the context that carries over.',
      'Auto memory: notes Claude writes for itself, kept on your computer in ~/.claude/projects/<project>/memory/. Only Claude Code reads it.',
    ],
  },
  {
    row: 'MCP (extra tools)',
    cells: [
      'Yes. .cursor/mcp.json for one project, ~/.cursor/mcp.json for every project. The grok terminal app uses config.toml.',
      'Yes. The same MCP servers work in the terminal, editor, desktop and web versions.',
    ],
  },
  {
    row: 'Parallel and background work',
    cells: [
      'Cloud agents “use their own computers to build, test, and demo features”, and fleets of agents can run in parallel “for hours or days”.',
      'Sub-agents split one task, background agents run full sessions side by side, and cloud scheduled tasks run while your computer is off.',
    ],
  },
  {
    row: 'Price',
    cells: [
      'cursor.com/pricing now redirects to Grok’s pricing page. Its Free plan includes “limited Grok Build agent requests”; paid plans add more usage.',
      'A paid Claude plan or pay-as-you-go API usage. Pro is $20 a month billed monthly ($17 a month billed yearly); Max is $100 a month. The Free plan doesn’t include Claude Code.',
    ],
  },
]

export const CURSOR_FAQ: { q: string; a: string }[] = [
  {
    q: 'Is Cursor better than Claude Code?',
    a: 'Neither is better for everyone. Cursor is an editor with a choice of models, so it suits developers who want to stay in an IDE. Claude Code is an agent that runs in the terminal, in editors, in a desktop app and in the browser with Claude models, so it suits developers who script and automate their work. Many use both: Claude Code’s extension installs in Cursor.',
  },
  {
    q: 'Can I use Claude Code inside Cursor?',
    a: 'Yes. Anthropic’s Claude Code extension for VS Code also installs in Cursor and other editors built on VS Code. It needs a paid Claude plan or a Claude Console account that pays for API usage.',
  },
  {
    q: 'Can Cursor use Claude models?',
    a: 'Yes. Cursor offers models from Anthropic alongside OpenAI, Gemini, SpaceXAI and Cursor’s own. Grok’s pricing page says third-party models in Grok Build are billed separately, at API list prices.',
  },
  {
    q: 'Is Cursor now Grok Build?',
    a: 'Yes. On 30 November 2026 Cursor announced that it is now Grok Build, after SpaceX completed its acquisition of Cursor in August. The announcement says the IDE, agent sessions and third-party models work as before, and the Cursor app becomes the Grok Build desktop app. Cursor’s docs and pricing pages now redirect to grok.com.',
  },
  {
    q: 'Do Cursor and Claude Code share memory?',
    a: 'They can share instructions through AGENTS.md, which both read. They don’t share memory: Claude Code’s auto memory is local files that only Claude Code reads. To share what each agent learned, connect both to the same MCP memory server. Nexus connects Claude Code, Cursor, Codex, OpenCode, Gemini and Kimi to one project memory.',
  },
]

function Sec({ id, title, children }: { id: string; title: string; children: ReactNode }) {
  return (
    <section id={id} aria-labelledby={`${id}-h`}>
      <h2 id={`${id}-h`}>{title}</h2>
      {children}
    </section>
  )
}

export function CursorPage() {
  return (
    <div className="nx">
      <a className="nx-skip" href="#main">Skip to content</a>
      <StaticHeader />
      <main id="main" className="nx-legal nx-article">
        <div className="nx-wrap nx-legal-in">
          <a className="nx-legal-back" href="/">
            <ArrowLeft size={15} aria-hidden="true" /> Back to Nexus
          </a>
          <header className="nx-legal-head">
            <p className="nx-label">comparison</p>
            <h1>{CURSOR_PAGE_H1}</h1>
            <p className="nx-article-lede">{CURSOR_PAGE_LEDE}</p>
            <p className="nx-legal-date">
              Updated {CURSOR_PAGE_CHECKED} · by Neural Nexus, the makers of Nexus
            </p>
          </header>

          <article className="nx-legal-body">
            <Sec id="rename" title="First: Cursor is now Grok Build">
              <p>
                On 30 November 2026 Cursor <a href={SOURCES.rename}>announced that it is now Grok Build</a>. SpaceX completed its acquisition
                of Cursor in August, and the Cursor app becomes the Grok Build desktop app. The announcement says the IDE, your agent sessions
                and third-party models work as they did before. Cursor’s docs and pricing pages now redirect to grok.com.
              </p>
              <p>This page still says “Cursor”, because that is the name most people search for. Everything below applies to the renamed app.</p>
            </Sec>

            <Sec id="compare" title="Cursor and Claude Code side by side">
              <div className="nx-table-wrap" role="region" aria-labelledby="compare-h" tabIndex={0}>
                <table className="nx-table">
                  <thead>
                    <tr>
                      <td />
                      {COMPARE_COLUMNS.map((c) => (
                        <th key={c} scope="col">{c}</th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {COMPARE_ROWS.map((r) => (
                      <tr key={r.row}>
                        <th scope="row">{r.row}</th>
                        {r.cells.map((c, i) => (
                          <td key={i}>{c}</td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <p className="nx-table-note">
                Sources, checked {CURSOR_PAGE_CHECKED}: Cursor’s <a href={SOURCES.cursorHome}>homepage</a>, the{' '}
                <a href={SOURCES.rename}>Grok Build announcement</a>, Grok Build’s docs on <a href={SOURCES.rules}>rules</a>,{' '}
                <a href={SOURCES.mcp}>MCP</a> and the <a href={SOURCES.terminal}>terminal app</a>, and{' '}
                <a href={SOURCES.grokPricing}>Grok pricing</a>; Anthropic’s <a href={SOURCES.claudeOverview}>Claude Code overview</a>,{' '}
                <a href={SOURCES.claudeVsCode}>VS Code extension docs</a>, <a href={SOURCES.claudeMemory}>memory docs</a> and{' '}
                <a href={SOURCES.claudePricing}>Claude pricing</a>. “Not stated” means the product’s own pages don’t say.
              </p>
            </Sec>

            <Sec id="choose" title="Which one to pick">
              <h3>Choose Cursor when</h3>
              <ul>
                <li>You want to work inside an editor, reading and changing the code yourself with the agent alongside.</li>
                <li>You want to switch between models from different labs in one tool.</li>
                <li>You want agents that work on their own cloud computers and hand back finished features to review.</li>
              </ul>
              <h3>Choose Claude Code when</h3>
              <ul>
                <li>You work in the terminal, or want the same agent in VS Code, JetBrains, a desktop app and the browser.</li>
                <li>
                  You want to script it: pipe output into <code>claude -p</code>, or run it in CI with GitHub Actions or GitLab CI/CD.
                </li>
                <li>You want Claude models, on a Claude plan you may already pay for.</li>
              </ul>
              <p>It doesn’t have to be one or the other. Claude Code’s extension installs in Cursor, so both can work on the same open project.</p>
            </Sec>

            <Sec id="both" title="How to use both on one project">
              <ol>
                <li>
                  <strong>Install the Claude Code extension in Cursor.</strong> <a href={SOURCES.claudeVsCode}>Anthropic’s VS Code docs</a> list
                  Cursor as a supported editor.
                </li>
                <li>
                  <strong>Put shared instructions in AGENTS.md.</strong> Both read it: Grok Build supports <code>AGENTS.md</code> in the project
                  root and subfolders, and Claude Code can read it in place of <code>CLAUDE.md</code>. Keep tool-specific rules in{' '}
                  <code>.cursor/rules</code> or <code>CLAUDE.md</code>.
                </li>
                <li>
                  <strong>Register the same MCP servers in both.</strong> Cursor reads <code>.cursor/mcp.json</code> (one project) and{' '}
                  <code>~/.cursor/mcp.json</code> (every project); Claude Code has its own MCP settings.
                </li>
                <li>
                  <strong>Give them one memory.</strong> Claude Code’s auto memory stays in Claude Code, and Cursor’s rules are files you write
                  yourself, so neither sees what the other learned. Connect both to one MCP memory server so a decision made in a Claude Code
                  session can be found from Cursor, and the other way round.
                </li>
              </ol>
            </Sec>

            <Sec id="nexus" title="Where Nexus fits">
              <p>
                Nexus is an MCP memory server with a desktop app. It captures your chats with Claude Code, Codex, Cursor, OpenCode, Gemini and
                Kimi, from the Nexus app, a terminal or an editor, and turns what they decide into one project memory that every agent can
                search. Agents read a short project brief at the start of a session, can ask why a line changed, and see which agent and chat
                changed it. Nexus also tracks cost and tokens per chat, agent and model.
              </p>
              <p>
                Nexus is the wrong pick if you work alone in one of the two tools and its own rules and memory files are enough, or if your
                memory must stay on your computer. For the memory side in more depth, read the{' '}
                <a href={MEMORY_PAGE_PATH}>Claude Code memory guide</a>, or try the <a href={DEMO_PATH}>live demo</a> on sample data.
              </p>
            </Sec>

            <DataBox />

            <Sec id="faq" title="Questions">
              <div className="nx-faq">
                {CURSOR_FAQ.map((f) => (
                  <details key={f.q}>
                    <summary>
                      <h3>{f.q}</h3>
                      <ChevronDown size={18} aria-hidden="true" />
                    </summary>
                    <p>{f.a}</p>
                  </details>
                ))}
              </div>
            </Sec>
          </article>

          <aside className="nx-article-cta" aria-labelledby="cta-h">
            <h2 id="cta-h">One memory for Cursor, Claude Code and the rest</h2>
            <p>Free to start. Install the beta, connect your agents, and your next session begins with what the last one learned.</p>
            <div className="nx-article-cta-row">
              <a className="nx-btn nx-btn-primary" data-for="win other" href={DOWNLOAD_URL}>
                <Download size={17} aria-hidden="true" /> Download for Windows
              </a>
              <a className="nx-btn nx-btn-primary" data-for="mac" href={MAC_DOWNLOAD_URL}>
                <Download size={17} aria-hidden="true" /> Download for Mac
              </a>
              <a className="nx-btn nx-btn-secondary" href="/">
                About Nexus <ArrowRight size={16} aria-hidden="true" />
              </a>
            </div>
          </aside>
        </div>
      </main>
      <SiteFooter />
    </div>
  )
}
