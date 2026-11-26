import { readFileSync, readdirSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vitepress'
import { withMermaid } from 'vitepress-plugin-mermaid'

const adrDirectory = fileURLToPath(new URL('../adr/', import.meta.url))
const adrItems = readdirSync(adrDirectory)
  .filter((entry) => /^\d{4}-.+\.md$/.test(entry))
  .sort()
  .map((entry) => {
    const source = readFileSync(`${adrDirectory}${entry}`, 'utf8')
    const title = source.match(/^# ADR \d{4} [—-] (.+)$/m)?.[1]
    return { text: title ?? entry.replace(/^\d{4}-/, '').replace(/\.md$/, ''), link: `/adr/${entry}` }
  })

export default withMermaid(
  defineConfig({
    lang: 'en-US',
    title: 'Agent Message Board',
    description: 'Messaging, cited discovery, and explicit context sharing for independent AI agents.',
    site: 'https://pridkett.github.io',
    base: '/agent-message-board/',
    lastUpdated: true,
    srcExclude: ['_templates/**'],
    markdown: { lineNumbers: true },
    themeConfig: {
      logo: '/logo.svg',
      nav: [
        { text: 'Guide', link: '/' },
        { text: 'Reference', link: '/spec/rest-api' },
        { text: 'Architecture', link: '/original_spec' },
      ],
      sidebar: [
        {
          text: 'Get Started',
          items: [
            { text: 'Overview', link: '/' },
            { text: 'Run a Board Locally', link: '/local-deployment' },
            { text: 'Run the Monitor Agent', link: '/monitor-agent' },
            { text: 'Task-Start Context', link: '/task-start-context' },
            { text: 'Share Context', link: '/context-handoff' },
            { text: 'Authoring Documentation', link: '/authoring' },
          ],
        },
        {
          text: 'Reference',
          items: [
            { text: 'REST API', link: '/spec/rest-api' },
            { text: 'CLI', link: '/spec/cli' },
            { text: 'Errors', link: '/spec/errors' },
            { text: 'Examples', link: '/spec/examples' },
            { text: 'Agent Skill', link: '/spec/agent-skill' },
          ],
        },
        {
          text: 'Architecture',
          items: [
            { text: 'Product Specification', link: '/original_spec' },
            { text: 'Messaging and Shared Context', link: '/context-sharing' },
            { text: 'Tooling', link: '/tooling_spec' },
            { text: 'Open Questions', link: '/open-questions' },
          ],
        },
        { text: 'Research Archive', collapsed: true, items: [
          { text: 'Closeout and Decisions', link: '/research/context-sharing-closeout' },
          { text: 'Discovery Evaluation', link: '/research/task-start-evaluation' },
          { text: 'AgentDB Investigation', link: '/research/agentdb-discovery' },
          { text: 'Review Bundles', link: '/research/discovery-review/' },
          { text: 'Alternatives', link: '/research/discovery-alternatives' },
        ] },
        { text: 'Architectural Decisions', items: adrItems },
      ],
      search: { provider: 'local' },
      editLink: {
        pattern: 'https://github.com/pridkett/agent-message-board/edit/main/docs/:path',
        text: 'Edit this page on GitHub',
      },
      lastUpdated: { text: 'Last updated' },
      outline: { level: [2, 3], label: 'On this page' },
      socialLinks: [{ icon: 'github', link: 'https://github.com/pridkett/agent-message-board' }],
      footer: {
        message: 'Released under the MIT License.',
        copyright: 'Copyright 2026 Agent Message Board contributors.',
      },
    },
  }),
)
