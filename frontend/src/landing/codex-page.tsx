import { ArrowLeft, ArrowRight, ChevronDown, Download } from 'lucide-react'
import type { ReactNode } from 'react'
import { CODEX_PAGE_PATH, CURSOR_PAGE_PATH, DEMO_PATH, DOWNLOAD_URL, MAC_DOWNLOAD_URL, MEMORY_PAGE_PATH } from './content'
import { DataBox } from './LandingPage'
import { StaticHeader } from './legal'
import { SiteFooter } from './SiteFooter'

/*
 * /codex-vs-claude-code: what each tool is, where it runs, how each keeps
 * instructions and memory, when to pick which, and how to use both on one
 * project. Rendered to static HTML by scripts/prerender.tsx (no React in the
 * browser), like /cursor-vs-claude-code.
 *
 * Every claim about Codex or Claude Code comes from that product's own pages,
 * read on CODEX_PAGE_CHECKED (links in SOURCES). Codex's docs moved from
 * developers.openai.com/codex to learn.chatgpt.com/docs (308 redirects); its
 * pages publish Markdown copies at <url>.md. Claims about Nexus come from the
 * homepage, /privacy and llms.txt only. Re-check SOURCES before editing, and
 * don't add model version names: both products change them often.
 */

export { CODEX_PAGE_PATH }
// ≤60 and ≤160 characters (tests/landing.test.tsx checks both).
export const CODEX_PAGE_TITLE = 'Codex vs Claude Code: when to use each, and both'
export const CODEX_PAGE_DESCRIPTION =
  'OpenAI Codex vs Claude Code: where each runs, models, AGENTS.md, memory, MCP and price, when to pick each, and how to use both on one project.'
export const CODEX_PAGE_H1 = 'Codex vs Claude Code: when to use each, and how to use both'
// The day the facts below were last checked against their sources.
export const CODEX_PAGE_CHECKED = '23 December 2026'
export const CODEX_PAGE_MODIFIED_ISO = '2026-12-23'

export const SOURCES = {
  codexDocs: 'https://learn.chatgpt.com/docs',
  codexCli: 'https://learn.chatgpt.com/docs/cli',
  codexIde: 'https://learn.chatgpt.com/docs/ide',
  codexCloud: 'https://learn.chatgpt.com/docs/cloud',
  codexAgentsMd: 'https://learn.chatgpt.com/docs/agent-configuration/agents-md',
  codexMemories: 'https://learn.chatgpt.com/docs/customization/memories',
  codexMcp: 'https://learn.chatgpt.com/docs/extend/mcp',
  codexPricing: 'https://learn.chatgpt.com/docs/pricing',
  claudeOverview: 'https://code.claude.com/docs/en/overview',
  claudeMemory: 'https://code.claude.com/docs/en/memory',
  claudeMcp: 'https://code.claude.com/docs/en/mcp',
  claudePricing: 'https://claude.com/pricing',
}

// The opening answer: plain text, first on the page, also the Article description.
export const CODEX_PAGE_LEDE =
  'Codex is OpenAI’s coding agent: it runs in a terminal CLI, in editors, in the ChatGPT desktop app and in the cloud, using OpenAI’s models, and comes with ChatGPT plans. Claude Code is Anthropic’s coding agent: it runs in your terminal, in editors, in a desktop app and in the browser, using Claude models. Both read AGENTS.md and both connect to MCP servers, so moving between them is easier than it looks. Pick Codex if you already pay for ChatGPT or want OpenAI’s models. Pick Claude Code if you want Claude models on a Claude plan. Many developers use both, and what they don’t share by default is memory.'

export const COMPARE_COLUMNS = ['Codex (OpenAI)', 'Claude Code (Anthropic)'] as const

export const COMPARE_ROWS: { row: string; cells: [string, string] }[] = [
  {
    row: 'What it is',
    cells: [
      'OpenAI’s coding agent. It inspects code, edits files, runs your local tools and reviews changes. In the ChatGPT app you choose Codex in the sidebar for coding tasks.',
      'Anthropic’s agentic coding tool. It reads your codebase, edits files, runs commands and works with git.',
    ],
  },
  {
    row: 'Where it runs',
    cells: [
      'The Codex CLI (installers for macOS, Linux and Windows, or npm and Homebrew), an extension for VS Code, Cursor and Windsurf, Xcode and JetBrains integrations, the ChatGPT desktop app, and Codex cloud from the web, desktop or mobile app.',
      'A terminal CLI (macOS, Linux, WSL and Windows), an extension for VS Code and editors built on it, a JetBrains plugin, a desktop app for macOS and Windows (Linux in beta), and the browser at claude.ai/code.',
    ],
  },
  {
    row: 'Models',
    cells: [
      'OpenAI models, chosen with /model in the CLI. Which ones you get depends on your ChatGPT plan, or on your key if you sign in with an API key.',
      'Claude models, through Anthropic. The CLI, VS Code and JetBrains versions can also use third-party cloud providers.',
    ],
  },
  {
    row: 'Project instructions',
    cells: [
      'AGENTS.md: a global file in ~/.codex, then one per folder from the project root down to where you work. AGENTS.override.md takes precedence; 32 KiB combined by default. Skills for repeatable instructions.',
      'CLAUDE.md files. With no CLAUDE.md, Claude Code reads the repository’s AGENTS.md instead, or a CLAUDE.md can import it. Skills and hooks for repeatable workflows.',
    ],
  },
  {
    row: 'Memory between sessions',
    cells: [
      'Memories, off by default: Codex turns useful context from earlier chats into local files under ~/.codex. ChatGPT on the web uses ChatGPT memory, not this store.',
      'Auto memory, on by default: notes Claude writes for itself, kept on your computer in ~/.claude/projects/<project>/memory/. Only Claude Code reads it.',
    ],
  },
  {
    row: 'MCP (extra tools)',
    cells: [
      'Yes. codex mcp add, or [mcp_servers] in ~/.codex/config.toml or a project’s .codex/config.toml. The desktop app, CLI and IDE extension share this configuration.',
      'Yes. claude mcp add, or a project’s .mcp.json. The same MCP servers work in the terminal, editor, desktop and web versions.',
    ],
  },
  {
    row: 'Parallel and background work',
    cells: [
      'Cloud tasks each get their own workspace and keep working while your computer is asleep. The CLI can hand focused work to specialized agents.',
      'Sub-agents split one task, background agents run full sessions side by side, and cloud scheduled tasks run while your computer is off.',
    ],
  },
  {
    row: 'Scripts and CI',
    cells: [
      'codex exec for non-interactive runs, a GitHub Action, and API-key sign-in, which the pricing page recommends for shared environments like CI.',
      'claude -p for scripts and pipes, and GitHub Actions or GitLab CI/CD for code review and issue triage.',
    ],
  },
  {
    row: 'Price',
    cells: [
      'Comes with ChatGPT plans: Free ($0, desktop app, subject to rollout), Go $8, Plus $20 and Pro from $100 a month; Business $20 a user a month billed yearly ($25 monthly). Or pay API prices with an API key (no cloud features).',
      'A paid Claude plan or pay-as-you-go API usage. Pro is $20 a month ($17 a month billed yearly), Max $100 and Ultra $200 a month. The Free plan doesn’t include Claude Code.',
    ],
  },
]

export const CODEX_FAQ: { q: string; a: string }[] = [
  {
    q: 'Is Codex better than Claude Code?',
    a: 'Neither is better for everyone. They do the same kind of work: both read your code, edit files, run commands and run in the terminal, in editors, in a desktop app and in the cloud. The bigger differences are the models (OpenAI’s or Anthropic’s), the plan you already pay for, and how each keeps memory. Many developers keep both installed and pick per task.',
  },
  {
    q: 'Is Codex free?',
    a: 'Partly. OpenAI’s pricing page lists the ChatGPT Free plan as including Codex on quick coding tasks in the desktop app, subject to rollout. Plus ($20 a month) adds Codex on the web, in the CLI, in the IDE extension and on iOS. You can also sign in with an API key and pay API prices instead. Claude Code is not in Claude’s Free plan; it starts with Pro.',
  },
  {
    q: 'Can Codex and Claude Code use the same AGENTS.md?',
    a: 'Yes. Codex reads AGENTS.md before doing any work. Claude Code reads a repository’s AGENTS.md when there is no CLAUDE.md in your working folder or above it; if you also keep a CLAUDE.md, import AGENTS.md from it so both tools follow the same instructions.',
  },
  {
    q: 'Can I use Codex and Claude Code in the same editor?',
    a: 'Yes. Codex has an extension for VS Code, Cursor and Windsurf, and Claude Code’s extension installs in VS Code and editors built on it, Cursor included. Both also have JetBrains integrations.',
  },
  {
    q: 'Do Codex and Claude Code share memory?',
    a: 'No. Codex memories are local files under ~/.codex, and Claude Code’s auto memory is local files under ~/.claude/projects; each tool reads only its own. They can share instructions through AGENTS.md and the same MCP servers. To share what each agent learned, connect both to one MCP memory server. Nexus connects Claude Code, Codex, Cursor, OpenCode, Gemini and Kimi to one project memory.',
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

export function CodexPage() {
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
            <h1>{CODEX_PAGE_H1}</h1>
            <p className="nx-article-lede">{CODEX_PAGE_LEDE}</p>
            <p className="nx-legal-date">
              Updated {CODEX_PAGE_CHECKED} · by Neural Nexus, the makers of Nexus
            </p>
          </header>

          <article className="nx-legal-body">
            <Sec id="compare" title="Codex and Claude Code side by side">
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
                Sources, checked {CODEX_PAGE_CHECKED}: OpenAI’s <a href={SOURCES.codexDocs}>Codex docs</a> on the{' '}
                <a href={SOURCES.codexCli}>CLI</a>, the <a href={SOURCES.codexIde}>IDE extension</a>, <a href={SOURCES.codexCloud}>cloud</a>,{' '}
                <a href={SOURCES.codexAgentsMd}>AGENTS.md</a>, <a href={SOURCES.codexMemories}>memories</a>, <a href={SOURCES.codexMcp}>MCP</a>{' '}
                and <a href={SOURCES.codexPricing}>pricing</a>; Anthropic’s <a href={SOURCES.claudeOverview}>Claude Code overview</a>,{' '}
                <a href={SOURCES.claudeMemory}>memory docs</a>, <a href={SOURCES.claudeMcp}>MCP docs</a> and{' '}
                <a href={SOURCES.claudePricing}>Claude pricing</a>. Prices are in US dollars, before tax. Codex’s docs moved from
                developers.openai.com to learn.chatgpt.com.
              </p>
            </Sec>

            <Sec id="choose" title="Which one to pick">
              <h3>Choose Codex when</h3>
              <ul>
                <li>You already pay for ChatGPT: Codex comes with Plus, Pro and Business plans.</li>
                <li>You want OpenAI’s models, or to try it on the Free plan in the desktop app.</li>
                <li>You want to hand tasks to the cloud from the web or your phone and review the result later.</li>
              </ul>
              <h3>Choose Claude Code when</h3>
              <ul>
                <li>You want Claude models, on a Claude plan you may already pay for.</li>
                <li>You want the same agent in the terminal, VS Code, JetBrains, a desktop app and the browser.</li>
                <li>
                  You want to script it: pipe output into <code>claude -p</code>, or run it in CI with GitHub Actions or GitLab CI/CD.
                </li>
              </ul>
              <p>
                It doesn’t have to be one or the other. Both install in the same editor, both read AGENTS.md, and both use MCP servers, so
                they can work on the same project.
              </p>
            </Sec>

            <Sec id="both" title="How to use both on one project">
              <ol>
                <li>
                  <strong>Put shared instructions in AGENTS.md.</strong> <a href={SOURCES.codexAgentsMd}>Codex reads it</a> before any work.{' '}
                  <a href={SOURCES.claudeMemory}>Claude Code reads it</a> when there’s no <code>CLAUDE.md</code>; if you keep one, import{' '}
                  <code>AGENTS.md</code> from it. Keep tool-specific notes in <code>AGENTS.override.md</code> or <code>CLAUDE.md</code>.
                </li>
                <li>
                  <strong>Register the same MCP servers in both.</strong> Use <code>codex mcp add</code> (or <code>.codex/config.toml</code>) and{' '}
                  <code>claude mcp add</code> (or <code>.mcp.json</code>), pointing at the same servers.
                </li>
                <li>
                  <strong>Give them one memory.</strong> Codex memories stay under <code>~/.codex</code> and Claude Code’s auto memory under{' '}
                  <code>~/.claude/projects</code>, so neither sees what the other learned. Connect both to one MCP memory server so a decision
                  made in a Claude Code session can be found from Codex, and the other way round.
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
                Nexus is the wrong pick if you work alone in one of the two tools and its own instructions and memory files are enough, or if
                your memory must stay on your computer. For the memory side in more depth, read the{' '}
                <a href={MEMORY_PAGE_PATH}>Claude Code memory guide</a>; for the editor side, read{' '}
                <a href={CURSOR_PAGE_PATH}>Cursor vs Claude Code</a>, or try the <a href={DEMO_PATH}>live demo</a> on sample data.
              </p>
            </Sec>

            <DataBox />

            <Sec id="faq" title="Questions">
              <div className="nx-faq">
                {CODEX_FAQ.map((f) => (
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
            <h2 id="cta-h">One memory for Codex, Claude Code and the rest</h2>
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
