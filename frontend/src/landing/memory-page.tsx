import { ArrowLeft, ArrowRight, ChevronDown, Download } from 'lucide-react'
import type { ReactNode } from 'react'
import { CURSOR_PAGE_PATH, DEMO_PATH, DOWNLOAD_URL, MAC_DOWNLOAD_URL, MEMORY_PAGE_PATH, SIGN_UP_PATH } from './content'
import { DataBox } from './LandingPage'
import { StaticHeader } from './legal'
import { SiteFooter } from './SiteFooter'

/*
 * /claude-code-memory: how Claude Code's built-in memory works, its limits,
 * and when an MCP memory server such as Nexus adds something. Rendered to
 * static HTML by scripts/prerender.tsx (no React in the browser), like the
 * legal pages.
 *
 * Every claim about another tool comes from that tool's own page, read on
 * MEMORY_PAGE_CHECKED (links in SOURCES). Where a page says nothing, the
 * table says "Not stated". Claims about Nexus come from the homepage,
 * /privacy and llms.txt only: no user numbers (pre-release), no encryption
 * or training claims (the privacy policy makes none).
 */

export { MEMORY_PAGE_PATH }
// ≤60 and ≤160 characters (tests/landing.test.tsx checks both).
export const MEMORY_PAGE_TITLE = 'Claude Code memory: built-in vs MCP memory servers'
export const MEMORY_PAGE_DESCRIPTION =
  'How Claude Code memory works (CLAUDE.md and auto memory), its limits, and when an MCP memory server like Nexus helps several agents and teammates share it.'
export const MEMORY_PAGE_H1 = 'Claude Code memory: what’s built in, and when an MCP memory server helps'
// The day the facts below were last checked against their sources.
export const MEMORY_PAGE_CHECKED = '19 December 2026'
export const MEMORY_PAGE_MODIFIED_ISO = '2026-12-19'

export const SOURCES = {
  claude: 'https://code.claude.com/docs/en/memory',
  claudeMem: 'https://github.com/thedotmack/claude-mem',
  contextMemory: 'https://context-memory.slova.app',
}

// The opening answer: plain text, first on the page, also the Article description.
export const MEMORY_PAGE_LEDE =
  'Claude Code memory is built in: CLAUDE.md files hold instructions you write, and auto memory holds notes Claude writes for itself, and Claude Code reads both when a session starts. For one developer who only uses Claude Code, that is often enough. An MCP memory server such as Nexus adds something when several agents (Codex, Cursor and others) need the same memory, when teammates should share it, or when you want to ask why a line of code changed.'

export const COMPARE_COLUMNS = ['Built-in CLAUDE.md / auto memory', 'claude-mem', 'context-memory', 'Nexus'] as const

export const COMPARE_ROWS: { row: string; cells: [string, string, string, string] }[] = [
  {
    row: 'Where it’s stored',
    cells: [
      'CLAUDE.md: files in your project and home folder. Auto memory: ~/.claude/projects/<project>/memory/ on your computer.',
      '~/.claude-mem on your machine (a SQLite file). Cloud Sync is opt-in.',
      'On your Mac. “Nothing leaves your machine.”',
      'Your account on the Nexus server, on AWS in ap-south-1 (Mumbai).',
    ],
  },
  {
    row: 'Which agents can read it',
    cells: [
      'Claude Code. Claude Code can also read AGENTS.md, the instructions file other coding agents use.',
      'Claude Code, Codex, Cursor, OpenCode and 11 more agents. Some can search memory but their sessions aren’t recorded.',
      'Claude Code. Other MCP-capable tools, such as Claude Desktop, can read the same store.',
      'Claude Code, Codex, Cursor, OpenCode, Gemini and Kimi, over MCP.',
    ],
  },
  {
    row: 'Team sharing',
    cells: [
      'Project CLAUDE.md is shared through version control. Auto memory: not stated.',
      'Yes, with TeamBrain, an optional shared workspace.',
      'Not yet. Team features are “shipping soon”.',
      'Yes. Share chats and projects, create an organisation, and take access back.',
    ],
  },
  {
    row: 'Line history (why a line changed)',
    cells: ['Not stated', 'Not stated', 'Not stated', 'Yes. Shows which agent and chat changed a line, and why.'],
  },
  {
    row: 'Price',
    cells: [
      'Part of Claude Code. No separate price stated.',
      'Free and open source (Apache 2.0) locally. Cloud Sync is $12/month after a 30-day trial.',
      'Free during the beta. The site also mentions a 30-day free trial.',
      'Free plan. Paid plans are not open yet.',
    ],
  },
  {
    row: 'Install',
    cells: [
      'Nothing to install. Auto memory is on by default in local sessions.',
      'npx claude-mem install, or the /plugin commands in Claude Code.',
      'A Claude Code plugin. The Mac App Store download is “coming”.',
      'Desktop app for Windows (macOS beta for Apple silicon). Connect each agent in one click from the app.',
    ],
  },
]

export const MEMORY_FAQ: { q: string; a: string }[] = [
  {
    q: 'Does Claude Code remember previous sessions?',
    a: 'Each new Claude Code session starts with a fresh context window. What carries over is your CLAUDE.md files and auto memory: Claude Code loads them when the session starts, including the first 200 lines or 25KB of the auto memory index, MEMORY.md. To search what earlier sessions decided, in Claude Code or other agents, connect an MCP memory server such as Nexus.',
  },
  {
    q: 'What is an MCP memory server?',
    a: 'MCP (Model Context Protocol) is the standard way AI agents get extra tools. An MCP memory server offers memory as tools, so an agent can search it and read from it during a session. Because it uses MCP, every agent that supports MCP can use the same memory, not just one tool. Nexus is one: agents can search project memory, see a file’s history, ask why a line changed and read a short project brief.',
  },
  {
    q: 'Can Cursor and Claude Code share memory?',
    a: 'Not through Claude Code’s built-in memory, which only Claude Code reads. Claude Code can read an AGENTS.md file, so the same instructions can serve several agents. To share what was learned and decided, connect both agents to the same MCP memory server. Nexus connects Claude Code, Codex, Cursor, OpenCode, Gemini and Kimi to one project memory.',
  },
  {
    q: 'Is my code uploaded?',
    a: 'With Nexus, yes, in part. From the folders you add, your chats, the files the agent read, its edits and diffs, and the commands it ran with their output upload to your account on the Nexus server, on AWS in ap-south-1 (Mumbai). Secrets are replaced with [REDACTED] on your computer first, by pattern matching that can miss a secret in an unusual format. You can pause capture at any time and edit or delete memories in the app. Claude Code’s built-in memory files stay on your computer.',
  },
  {
    q: 'Does Nexus replace CLAUDE.md?',
    a: 'No. Nexus works with your CLAUDE.md and AGENTS.md rules files, which you can edit in the Nexus app. Keep your instructions there, and let Nexus hold the shared memory of what your agents learned.',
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

function Src({ href, children }: { href: string; children: ReactNode }) {
  return <a href={href}>{children}</a>
}

export function MemoryPage() {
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
            <p className="nx-label">guide</p>
            <h1>{MEMORY_PAGE_H1}</h1>
            <p className="nx-article-lede">{MEMORY_PAGE_LEDE}</p>
            <p className="nx-legal-date">
              Updated {MEMORY_PAGE_CHECKED} · by Neural Nexus, the makers of Nexus
            </p>
          </header>

          <article className="nx-legal-body">
            <Sec id="built-in" title="How Claude Code’s built-in memory works">
              <p>
                Claude Code has two kinds of memory, both described in <Src href={SOURCES.claude}>Anthropic’s Claude Code memory docs</Src>:
              </p>
              <ul>
                <li>
                  <strong>CLAUDE.md files</strong> are instructions you write: build and test commands, coding standards, naming conventions.
                  They can sit in the project (<code>./CLAUDE.md</code> or <code>./.claude/CLAUDE.md</code>, shared with your team through
                  version control), in your home folder (<code>~/.claude/CLAUDE.md</code>, for all your projects), in a personal{' '}
                  <code>CLAUDE.local.md</code>, or in an organisation-wide managed file. Claude Code can also read a repository’s{' '}
                  <code>AGENTS.md</code> in place of CLAUDE.md.
                </li>
                <li>
                  <strong>Auto memory</strong> is notes Claude writes for itself from your corrections and preferences: your role, feedback you
                  gave, project decisions and where to find things. It is on by default in local sessions, and you can switch it off from{' '}
                  <code>/memory</code>. Each project gets a folder at <code>~/.claude/projects/&lt;project&gt;/memory/</code> with a{' '}
                  <code>MEMORY.md</code> index and one file per memory. All worktrees of the same git repository share it.
                </li>
              </ul>
              <p>
                When a session starts, Claude Code loads your CLAUDE.md files and the first 200 lines or 25KB of <code>MEMORY.md</code>,
                whichever comes first. Memory files are plain markdown you can edit or delete at any time.
              </p>
            </Sec>

            <Sec id="limits" title="Its limits">
              <ul>
                <li>
                  <strong>Only Claude Code reads it.</strong> CLAUDE.md and auto memory are Claude Code’s files. If you also use Codex, Cursor or
                  another agent, they don’t see what Claude Code learned. (See <a href={CURSOR_PAGE_PATH}>Cursor vs Claude Code</a> for using two
                  agents on one project.)
                </li>
                <li>
                  <strong>It lives in local files.</strong> Auto memory is stored under <code>~/.claude/projects/</code> in your home folder. The
                  docs don’t describe a way to share it with teammates or other computers; a project CLAUDE.md is shared only if you commit it.
                </li>
                <li>
                  <strong>The index has a size cap.</strong> Only the first 200 lines or 25KB of <code>MEMORY.md</code> load at session start;
                  anything past the limit is dropped on the next load. The docs also suggest keeping each CLAUDE.md under 200 lines.
                </li>
                <li>
                  <strong>It doesn’t record code history.</strong> Auto memory skips anything Claude can work out from the code or git history,
                  so it won’t tell you which session changed a line, or why.
                </li>
              </ul>
            </Sec>

            <Sec id="mcp" title="What an MCP memory server is">
              <p>
                MCP (Model Context Protocol) is the standard way AI agents get extra tools. An MCP memory server is a service that offers memory
                as tools: during a session an agent can search it, look up past decisions and pull in only what it needs. Because the connection
                is MCP rather than a file one tool owns, any agent that supports MCP can use the same memory.
              </p>
              <p>
                Nexus is an MCP memory server with a desktop app. It captures your chats with each agent, from the Nexus app, a terminal or an
                editor, turns what they decide into one project memory, and connects every agent to it. Agents can search memory, see a file’s
                history, ask why a line changed, and read a short project brief at the start of a session. Memories are flagged as stale when
                the code they describe changes.
              </p>
            </Sec>

            <Sec id="compare" title="Claude Code memory options compared">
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
                Sources, checked {MEMORY_PAGE_CHECKED}: <Src href={SOURCES.claude}>Claude Code memory docs</Src>,{' '}
                <Src href={SOURCES.claudeMem}>claude-mem on GitHub</Src>, <Src href={SOURCES.contextMemory}>context-memory</Src>, and the{' '}
                <a href="/">Nexus homepage</a> and <a href="/privacy">privacy policy</a>. “Not stated” means the tool’s own page doesn’t say.
              </p>
            </Sec>

            <Sec id="wrong-pick" title="When Nexus is the wrong pick">
              <ul>
                <li>
                  <strong>You work alone and only use Claude Code.</strong> CLAUDE.md and auto memory are built in and free. Start there.
                </li>
                <li>
                  <strong>Your memory must stay on your computer.</strong> Nexus uploads captured chats, diffs and command output to its server.
                  claude-mem keeps memory in a local file by default, and context-memory runs entirely on your Mac.
                </li>
                <li>
                  <strong>You need to work offline for long stretches.</strong> Captured chats wait on your computer and upload when you’re back
                  online, but memory search runs on the Nexus server.
                </li>
                <li>
                  <strong>You’re on a Linux desktop.</strong> There is no Linux desktop app or command-line client. Agents on any operating
                  system can still connect to Nexus memory over MCP.
                </li>
              </ul>
            </Sec>

            <Sec id="setup" title="Set up Nexus memory for Claude Code">
              <ol>
                <li>
                  <a href={DOWNLOAD_URL}>Download Nexus for Windows</a>, or the <a href={MAC_DOWNLOAD_URL}>macOS beta</a> for Apple silicon.
                </li>
                <li>
                  Sign in, or <a href={SIGN_UP_PATH}>create a free account</a>.
                </li>
                <li>Choose the project folders Nexus should capture. You can add or remove folders, or pause capture, at any time.</li>
                <li>Connect Claude Code (and any other agents you use) in one click from the app.</li>
                <li>Start a session. Claude Code reads the project brief first, then searches memory when it needs more.</li>
              </ol>
              <p>
                Nexus keeps working with your CLAUDE.md and AGENTS.md files; you can edit them in the app. Want to look first? Try the{' '}
                <a href={DEMO_PATH}>live demo</a>, the real web app on sample data, no account needed.
              </p>
            </Sec>

            <DataBox />

            <Sec id="faq" title="Questions">
              <div className="nx-faq">
                {MEMORY_FAQ.map((f) => (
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
            <h2 id="cta-h">One memory for every agent</h2>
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
