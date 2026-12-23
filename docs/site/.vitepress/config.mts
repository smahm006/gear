import { defineConfig } from 'vitepress'

const base = '/gear/'
const siteUrl = `https://smahm006.github.io${base}`

const sections = [
  { text: 'Getting started', link: '/getting-started/' },
  { text: 'User guide', link: '/guide/' },
  { text: 'Modules', link: '/modules/' },
  { text: 'Reference', link: '/reference/' },
]

export default defineConfig({
  title: 'Gear',
  description: 'Agentless configuration management in a single static binary.',
  lang: 'en-US',
  base,
  srcExclude: ['MAINTENANCE.md'],
  sitemap: { hostname: siteUrl },
  // Vue interpolates braces in inline code, which would eat Go templates.
  markdown: {
    config(md) {
      const inline = md.renderer.rules.code_inline!
      md.renderer.rules.code_inline = (tokens, idx, options, env, self) => {
        tokens[idx].attrSet('v-pre', '')
        return inline(tokens, idx, options, env, self)
      }
    },
  },
  // An empty icon stops browsers requesting a missing /favicon.ico.
  head: [['link', { rel: 'icon', href: 'data:,' }]],

  transformPageData(pageData) {
    const path = pageData.relativePath
      .replace(/index\.md$/, '')
      .replace(/\.md$/, '.html')
    pageData.frontmatter.head ??= []
    pageData.frontmatter.head.push(['link', { rel: 'canonical', href: siteUrl + path }])
  },

  themeConfig: {
    nav: sections,
    // One list across all sections, so previous and next links cross them.
    sidebar: sections.map((section) =>
      section.link === '/getting-started/'
        ? {
            ...section,
            items: [
              { text: 'Your first playbook', link: '/getting-started/local' },
              { text: 'Your first SSH run', link: '/getting-started/ssh' },
            ],
          }
        : section.link === '/guide/'
          ? {
              ...section,
              items: [
                { text: 'Inventory', link: '/guide/inventory' },
                { text: 'Playbooks', link: '/guide/playbook' },
                { text: 'Tasks', link: '/guide/task' },
                { text: 'Roles', link: '/guide/role' },
                { text: 'Variables', link: '/guide/variable' },
                { text: 'Templates', link: '/guide/template' },
                { text: 'Conditions', link: '/guide/condition' },
                { text: 'Facts', link: '/guide/fact' },
                { text: 'Execution', link: '/guide/execution' },
                { text: 'Handlers', link: '/guide/handlers' },
                { text: 'Failures', link: '/guide/failure' },
                { text: 'Previewing changes', link: '/guide/preview' },
              ],
            }
          : section.link === '/modules/'
            ? {
                ...section,
                items: [
                  { text: 'Shell', link: '/modules/shell' },
                  { text: 'Set', link: '/modules/set' },
                  { text: 'Facts', link: '/modules/facts' },
                  { text: 'Echo', link: '/modules/echo' },
                  { text: 'Debug', link: '/modules/debug' },
                  { text: 'Fail', link: '/modules/fail' },
                  { text: 'Assert', link: '/modules/assert' },
                ],
              }
            : section.link === '/reference/'
              ? {
                  ...section,
                  items: [
                    { text: 'Command line', link: '/reference/cli' },
                    { text: 'File schema', link: '/reference/schema' },
                    { text: 'Modifiers', link: '/reference/modifiers' },
                    { text: 'Variables', link: '/reference/variables' },
                    { text: 'Functions', link: '/reference/functions' },
                    { text: 'Results', link: '/reference/results' },
                  ],
                }
              : section,
    ),
    socialLinks: [{ icon: 'github', link: 'https://github.com/smahm006/gear' }],
    search: { provider: 'local' },
  },
})
